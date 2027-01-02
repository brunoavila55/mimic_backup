package metrics

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"mimic/internal/network/store"
	"mimic/pkg/crypto"
)

// Problems with a Zabbix that a person can solve. The text goes to the screen.
//
//nolint:revive,staticcheck // shown to people
var (
	ErrZabbixSilent      = errors.New("O Zabbix não respondeu. Confira o endereço e se o servidor do Mimic chega até ele.")
	ErrZabbixAddress     = errors.New("Este endereço não respondeu como um Zabbix. Use o mesmo que você abre no navegador, como https://zabbix.exemplo.com/zabbix.")
	ErrZabbixCertificate = errors.New("O certificado HTTPS do Zabbix não é reconhecido. Se ele for próprio, marque Aceitar certificado próprio.")
	ErrZabbixToken       = errors.New("O Zabbix recusou o token. Confira se ele está ativo e não venceu.")
	ErrZabbixRole        = errors.New("O usuário deste token não pode usar a API. No Zabbix, ligue o acesso à API na função (role) dele.")
	ErrZabbixVersion     = errors.New("O Mimic lê o Zabbix 6, 7 e 8. Este servidor tem outra versão.")
	ErrZabbixHost        = errors.New("O Zabbix não mostra este host. Confira se ele está ativo e se o usuário do token pode ler o grupo dele.")
	ErrZabbixOld         = errors.New("O Zabbix não recebe dados novos deste equipamento há mais de 15 minutos.")
	errZabbix            = errors.New("A resposta do Zabbix veio com erro. O Mimic tenta de novo no próximo minuto.")
)

// ZabbixServer is how to enter a Zabbix.
type ZabbixServer struct {
	URL            string // of the API
	Token          string
	AnyCertificate bool
}

// ZabbixHost is a host as Zabbix knows it.
type ZabbixHost struct {
	ID   string   `json:"id"`
	Name string   `json:"name"`
	Host string   `json:"host"` // the technical name
	IPs  []string `json:"ips"`
}

// Item is something that Zabbix measures.
type Item struct {
	ID    string
	Host  string // its number
	Name  string
	Key   string
	Units string
	Type  int // 0 and 3 are numbers
	Value string
	At    time.Time // of the value, zero without one
	Tags  map[string]string
}

// Zabbix is the client of Mimic, which only reads. This package does not touch the network by itself.
type Zabbix interface {
	// Check returns the version, after it used the token.
	Check(ctx context.Context, s ZabbixServer) (string, error)
	Hosts(ctx context.Context, s ZabbixServer, search string, most int) ([]ZabbixHost, error)
	// Items lists the active ones of a host, without long texts.
	Items(ctx context.Context, s ZabbixServer, host, search string, most int) ([]Item, error)
	Last(ctx context.Context, s ZabbixServer, items []string) ([]Item, error)
	// History has every value. whole is false when there were too many.
	History(ctx context.Context, s ZabbixServer, items []string, kind int, since time.Time) (points map[string][]Point, whole bool, err error)
	// Trends have one point by hour.
	Trends(ctx context.Context, s ZabbixServer, items []string, since time.Time) (map[string][]Point, error)
}

// OpenZabbix gets the way into a stored server.
func OpenZabbix(ctx context.Context, q *store.Queries, id int64) (ZabbixServer, error) {
	z, err := q.GetZabbixServer(ctx, id)
	if err != nil {
		return ZabbixServer{}, err
	}
	token, err := crypto.Decrypt(z.TokenEncrypted)
	if err != nil {
		return ZabbixServer{}, fmt.Errorf("decrypt token: %w", err)
	}
	return ZabbixServer{URL: z.Url, Token: token, AnyCertificate: z.AnyCertificate}, nil
}

// What an item says about a port, besides the kinds of values.
const (
	portStatus = "status"
	portSpeed  = "speed"
	uptime     = "uptime"
	about      = "about"
)

// chosen is an item that Mimic understands.
type chosen struct {
	id       string
	kind     string
	instance string // the port, for traffic, status and speed
	alias    string
	position int
	itemType int
	factor   float64
}

var (
	portName = regexp.MustCompile(`^(?:Interface|Porta|Port|If)\s+([^\s:(]+)\s*(?:\((.*)\))?\s*:`)
	onPort   = regexp.MustCompile(`(?i)\s(?:on|em|na|da|of)\s+(?:interface\s+|porta\s+)?(\S+)$`)
	lastOID  = regexp.MustCompile(`\.(\d+)\]?$`)
	goesIn   = regexp.MustCompile(`(?i)\b(received|incoming|inbound|input|download|in|rx|entrada|recebid[oa]s?|entrando)\b`)
	goesOut  = regexp.MustCompile(`(?i)\b(sent|outgoing|outbound|output|upload|out|tx|sa[ií]da|enviad[oa]s?|transmit(?:ted)?|saindo)\b`)
	opticIn  = regexp.MustCompile(`(?i)\b(rx|receiv\w*|recebid\w*|input|in)\b|[a-z]Rx|Rx[A-Z]`)
	opticOut = regexp.MustCompile(`(?i)\b(tx|transmit\w*|launch\w*|enviad\w*|output|out)\b|[a-z]Tx|Tx[A-Z]`)
	radio    = regexp.MustCompile(`(?i)signal|sinal|rssi|rsrp`)
	floor    = regexp.MustCompile(`(?i)noise|ru[ií]do`)
)

// understand tells what an item is. Zabbix has one name for each thing in each template, so the unit
// and the key come first, and the words of the name only decide the direction.
func understand(i Item) (chosen, bool) {
	c := chosen{id: i.ID, itemType: i.Type, factor: 1}
	key := strings.ToLower(i.Key)
	head, param, _ := strings.Cut(key, "[")
	units := strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(strings.TrimSpace(i.Units), "!"), " ", ""))
	if i.Type != 0 && i.Type != 3 {
		c.kind = about
		return c, strings.HasPrefix(key, "system.descr")
	}
	if units == "uptime" {
		c.kind = uptime
		return c, true
	}
	port := func() bool {
		c.instance, c.alias = i.Tags["interface"], i.Tags["description"]
		if m := portName.FindStringSubmatch(i.Name); m != nil && c.instance == "" {
			c.instance, c.alias = m[1], cmp.Or(c.alias, m[2])
		}
		if m := onPort.FindStringSubmatch(i.Name); m != nil && c.instance == "" {
			c.instance = m[1]
		}
		if c.instance == "" && (strings.HasPrefix(head, "net.if.")) { // the agent of a server
			_, raw, _ := strings.Cut(strings.TrimSuffix(i.Key, "]"), "[")
			c.instance, _, _ = strings.Cut(raw, ",")
			c.instance = strings.Trim(c.instance, `"`)
		}
		if m := lastOID.FindStringSubmatch(param); m != nil {
			c.position, _ = strconv.Atoi(m[1])
		}
		return c.instance != "" && c.instance[0] != '<'
	}
	switch units {
	case "bps", "b/s", "bit/s", "bits/s":
		// Zabbix writes bytes with a capital B.
		if strings.HasPrefix(strings.TrimPrefix(i.Units, "!"), "B") {
			c.factor = 8
		}
		switch {
		case head == "net.if.speed" || strings.Contains(key, "highspeed") || strings.Contains(key, "ifspeed"):
			c.kind = portSpeed
		case head == "net.if.in" || strings.Contains(key, "inoctets"):
			c.kind = In
		case head == "net.if.out" || strings.Contains(key, "outoctets"):
			c.kind = Out
		case goesIn.MatchString(i.Name) && !goesOut.MatchString(i.Name):
			c.kind = In
		case goesOut.MatchString(i.Name) && !goesIn.MatchString(i.Name):
			c.kind = Out
		default:
			return c, false
		}
		return c, port()
	case "":
		if head == "net.if.status" || strings.Contains(key, "ifoperstatus") {
			c.kind = portStatus
			return c, port()
		}
		return c, false
	case "%":
		switch {
		case strings.HasPrefix(head, "system.cpu.util"):
			if strings.Contains(param, "idle") {
				return c, false
			}
			c.kind = CPU
		case strings.HasPrefix(head, "vm.memory.util") || strings.Contains(param, "pused"):
			c.kind = Memory
		case strings.Contains(key, "ccq"):
			c.kind = Quality
		default:
			return c, false
		}
	case "°c", "ºc", "c":
		c.kind = Temperature
	case "v":
		c.kind = Voltage
	case "w":
		c.kind = Power
	case "dbm":
		words := i.Name + " " + i.Key
		switch {
		case floor.MatchString(words):
			c.kind = Noise
		case radio.MatchString(words) && !strings.Contains(strings.ToLower(words), "optic"):
			c.kind = Signal
		case opticOut.MatchString(words) && !opticIn.MatchString(words):
			c.kind = OpticalTx
		case opticIn.MatchString(words) && !opticOut.MatchString(words):
			c.kind = OpticalRx
		default:
			return c, false
		}
	default:
		return c, false
	}
	c.instance = i.Tags["interface"]
	if c.instance == "" {
		if m := portName.FindStringSubmatch(i.Name); m != nil {
			c.instance = m[1]
		} else if part, _, ok := strings.Cut(i.Name, ": "); ok {
			c.instance = part
		} else if c.kind == Temperature || c.kind == Voltage || c.kind == Power || c.kind == OpticalRx || c.kind == OpticalTx {
			c.instance = i.Name
		}
	}
	return c, true
}

const (
	mostItems = 40_000
	old       = 15 * time.Minute
)

// visitZabbix reads one host. The history stays there: here only the last values are kept.
func (s *Service) visitZabbix(ctx context.Context, t store.MetricTargetsRow, st *state) error {
	server, err := OpenZabbix(ctx, s.q, *t.ZabbixID)
	if err != nil {
		return err
	}
	now := s.now().Truncate(time.Microsecond)
	var items []Item
	if st.items == nil || now.Sub(st.known) >= identify {
		all, err := s.zabbix.Items(ctx, server, t.ZabbixHost, "", mostItems)
		if err != nil {
			return err
		}
		if len(all) == 0 {
			return ErrZabbixHost
		}
		st.items, st.known, st.about = []chosen{}, now, ""
		for _, i := range all {
			if c, ok := understand(i); ok {
				st.items, items = append(st.items, c), append(items, i)
				if c.kind == about {
					st.about = clean(i.Value, 300)
				}
			}
		}
	} else if items, err = s.zabbix.Last(ctx, server, ids(st.items)); err != nil {
		return err
	}
	return s.saveZabbix(ctx, t.DeviceID, now, st, items)
}

func ids(list []chosen) []string {
	out := make([]string, len(list))
	for i, c := range list {
		out[i] = c.id
	}
	return out
}

func (s *Service) saveZabbix(ctx context.Context, device int64, now time.Time, st *state, items []Item) error {
	type port struct {
		Port
		in, out float64
	}
	last := make(map[string]Item, len(items))
	for _, i := range items {
		last[i.ID] = i
	}
	ports := map[string]*port{}
	values := store.SaveItemsParams{Device: device, At: now}
	seen := map[[2]string]bool{}
	var newest time.Time
	var up *int64
	for _, c := range st.items {
		i := last[c.id]
		v, err := strconv.ParseFloat(i.Value, 64)
		if i.At.IsZero() || err != nil || !good(v*c.factor) {
			continue
		}
		v *= c.factor
		if i.At.After(newest) {
			newest = i.At
		}
		name := clean(c.instance, 100)
		switch c.kind {
		case uptime:
			n := int64(v)
			up = &n
			continue
		case In, Out, portStatus, portSpeed:
			p := ports[name]
			if p == nil {
				p = &port{Port: Port{Name: name, Index: c.position, Alias: c.alias, Up: true}, in: -1, out: -1}
				ports[name] = p
			}
			switch fresh := now.Sub(i.At) < old; {
			case c.kind == portStatus:
				p.Up = v == 1
			case c.kind == portSpeed:
				p.SpeedMbps = int64(math.Round(v / 1e6))
			case c.kind == In && fresh:
				p.in = v
			case c.kind == Out && fresh:
				p.out = v
			}
			if c.kind == portStatus || c.kind == portSpeed {
				continue
			}
		}
		key := [2]string{c.kind, name}
		if seen[key] {
			continue
		}
		seen[key] = true
		values.Kinds, values.Instances, values.Amounts = append(values.Kinds, c.kind), append(values.Instances, name), append(values.Amounts, float32(v))
		values.Items, values.Types, values.Factors = append(values.Items, c.id), append(values.Types, int16(c.itemType)), append(values.Factors, c.factor) //nolint:gosec // 0 or 3
	}
	save := store.SavePortsParams{Device: device, At: now}
	list := make([]*port, 0, len(ports))
	for _, p := range ports {
		list = append(list, p)
	}
	slices.SortFunc(list, func(a, b *port) int { return cmp.Or(cmp.Compare(a.Index, b.Index), cmp.Compare(a.Name, b.Name)) })
	for n, p := range list {
		if !p.Up {
			p.in, p.out = -1, -1
		}
		save.Names, save.Positions, save.Aliases = append(save.Names, p.Name), append(save.Positions, int32(n)), append(save.Aliases, clean(p.Alias, 200)) //nolint:gosec // mostItems
		save.Speeds, save.Ups = append(save.Speeds, p.SpeedMbps), append(save.Ups, p.Up)
		save.Inputs, save.Outputs = append(save.Inputs, float32(p.in)), append(save.Outputs, float32(p.out))
	}
	stale := !newest.IsZero() && now.Sub(newest) > old
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.SaveIdentity(ctx, store.SaveIdentityParams{DeviceID: device, About: st.about}); err != nil {
			return err
		}
		at := &now
		if newest.IsZero() {
			at = nil
		} else if newest.Before(now) {
			at = &newest
		}
		n, err := q.SaveReading(ctx, store.SaveReadingParams{Device: device, At: at, UptimeS: up})
		if err != nil || n == 0 {
			return err
		}
		if stale {
			if err := q.SaveProblem(ctx, store.SaveProblemParams{DeviceID: device, Problem: ErrZabbixOld.Error()}); err != nil {
				return err
			}
		}
		if err := q.SavePorts(ctx, save); err != nil {
			return fmt.Errorf("save ports: %w", err)
		}
		if err := q.DropOldPorts(ctx, store.DropOldPortsParams{DeviceID: device, ReadAt: now}); err != nil {
			return fmt.Errorf("drop old ports: %w", err)
		}
		if err := q.SaveItems(ctx, values); err != nil {
			return fmt.Errorf("save values: %w", err)
		}
		return nil
	})
}
