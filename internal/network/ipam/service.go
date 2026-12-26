package ipam

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"mimic/internal/network/audit"
	"mimic/internal/network/llm"
	"mimic/internal/network/store"
	"mimic/internal/network/topology"
	"mimic/pkg/crypto"
)

// Invalid is a refusal with a message for the screen.
type Invalid struct{ Message string }

func (e *Invalid) Error() string { return e.Message }

// Service answers the screens and runs the organization in the background.
type Service struct {
	ctx context.Context //nolint:containedctx // ends the background job with the server
	db  *pgxpool.Pool
	q   *store.Queries

	mu    sync.Mutex
	cache map[int64]cached // by backup
	job   Job
	done  sync.WaitGroup
}

type cached struct {
	hash   string
	config Config
}

// New creates the service. The background job stops when ctx ends.
func New(ctx context.Context, db *pgxpool.Pool) *Service {
	return &Service{ctx: ctx, db: db, q: store.New(db), cache: map[int64]cached{}}
}

// Wait returns when the background job has stopped.
func (s *Service) Wait() { s.done.Wait() }

// load reads the current configuration of every device. Only new files are parsed again.
func (s *Service) load(ctx context.Context) ([]device, error) {
	rows, err := s.q.IpamBackups(ctx)
	if err != nil {
		return nil, err
	}
	fresh := make(map[int64]cached, len(rows))
	out := make([]device, 0, len(rows))
	for _, r := range rows {
		s.mu.Lock()
		c, ok := s.cache[r.BackupID]
		s.mu.Unlock()
		if !ok || c.hash != r.Hash {
			text, err := s.q.IpamText(ctx, r.BackupID)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return nil, err
			}
			c = cached{r.Hash, Parse(text)}
		}
		fresh[r.BackupID] = c
		out = append(out, device{id: r.DeviceID, name: r.Name, role: r.Role, backupID: r.BackupID, released: r.McpLiberado, config: c.config})
	}
	s.mu.Lock()
	s.cache = fresh
	s.mu.Unlock()
	return out, nil
}

// Ports are the interfaces of the released configurations, for the suggestion of links.
func (s *Service) Ports(ctx context.Context) ([]topology.Port, error) {
	devices, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	return releasedPorts(devices), nil
}

func releasedPorts(devices []device) []topology.Port {
	var out []topology.Port
	for _, d := range devices {
		if !d.released {
			continue
		}
		for _, p := range d.config.Ports {
			t := topology.Port{DeviceID: d.id, Name: p.Name, Comment: p.Comment}
			for _, a := range p.Addresses {
				t.Addresses = append(t.Addresses, a.Prefix)
				if t.Comment == "" {
					t.Comment = a.Comment
				}
			}
			out = append(out, t)
		}
	}
	return out
}

// --- what the screens read ---

// Network is a registered network with a summary.
type Network struct {
	ID          int64   `json:"id"`
	Prefix      string  `json:"prefix"`
	Name        string  `json:"name"`
	IPv4        bool    `json:"ipv4"`
	UsedPercent float64 `json:"used_percent"`
	LargestFree string  `json:"largest_free"`
	Subnets     int     `json:"subnets"`
}

// Overview is the first screen.
type Overview struct {
	Networks []Network `json:"networks"`
	Devices  int       `json:"devices"`
	LLM      bool      `json:"llm"`
	Provider string    `json:"provider"`
	Job      Job       `json:"job"`
}

// EntryView is an occupied piece as shown on the screen.
type EntryView struct {
	ID      int64    `json:"id,omitempty"` // of a reservation
	Block   string   `json:"block"`        // a prefix, or "a to b"
	Prefix  string   `json:"prefix,omitempty"`
	Kind    string   `json:"kind"`
	Name    string   `json:"name"`
	ByLLM   bool     `json:"by_llm"`
	Sources []Source `json:"sources"`
}

// View is the situation of one network, registered or not.
type View struct {
	Prefix      string      `json:"prefix"`
	Name        string      `json:"name"`
	IPv4        bool        `json:"ipv4"`
	UsedPercent float64     `json:"used_percent"`
	Entries     []EntryView `json:"entries"`
	Truncated   bool        `json:"truncated"`
	Free        []string    `json:"free"`
	Size        int         `json:"size"`
	Blocks      []string    `json:"blocks"` // free ones, of the size asked
}

const maxShown = 2000

type registered struct {
	networks []store.IpamNetworksRow
	fixed    []Entry
}

func (s *Service) registered(ctx context.Context) (registered, error) {
	var r registered
	var err error
	if r.networks, err = s.q.IpamNetworks(ctx); err != nil {
		return r, err
	}
	reservations, err := s.q.IpamReservations(ctx)
	if err != nil {
		return r, err
	}
	for _, n := range r.networks {
		r.fixed = append(r.fixed, Entry{Range: prefixRange(n.Prefix), Kind: "rede", Name: n.Name})
	}
	for _, v := range reservations {
		r.fixed = append(r.fixed, Entry{Range: prefixRange(v.Prefix), Kind: "reserva", Name: v.Name, ID: v.ID})
	}
	return r, nil
}

// Overview lists the registered networks.
func (s *Service) Overview(ctx context.Context) (Overview, error) {
	out := Overview{Networks: []Network{}, Job: s.currentJob()}
	devices, err := s.load(ctx)
	if err != nil {
		return out, err
	}
	reg, err := s.registered(ctx)
	if err != nil {
		return out, err
	}
	out.Devices = len(devices)
	for _, n := range reg.networks {
		p := plan(n.Prefix, devices, reg.fixed)
		v := Network{ID: n.ID, Prefix: n.Prefix.String(), Name: n.Name, IPv4: n.Prefix.Addr().Is4(), UsedPercent: p.UsedPercent}
		best := netip.Prefix{}
		for _, f := range p.Free {
			if !best.IsValid() || f.Bits() < best.Bits() {
				best = f
			}
		}
		if best.IsValid() {
			v.LargestFree = best.String()
		}
		for _, e := range p.Entries {
			if e.Kind == "interface" {
				v.Subnets++
			}
		}
		out.Networks = append(out.Networks, v)
	}
	settings, err := s.settings(ctx)
	if err != nil {
		return out, err
	}
	out.LLM, out.Provider = settings != nil, ""
	if settings != nil {
		out.Provider = settings.Provider
	}
	return out, nil
}

// ParseNetwork reads what a person typed, without host bits.
func ParseNetwork(text string) (netip.Prefix, error) {
	p := parsePrefix(strings.TrimSpace(text))
	if !p.IsValid() || p.Addr().Is4In6() {
		return p, &Invalid{"Escreva a rede com o tamanho, como 192.0.2.0/24."}
	}
	return p.Masked(), nil
}

// View shows what is in use and what is free in a network. size is the block looked for.
func (s *Service) View(ctx context.Context, base netip.Prefix, size int) (View, error) {
	out := View{Prefix: base.String(), IPv4: base.Addr().Is4(), Entries: []EntryView{}, Free: []string{}, Blocks: []string{}}
	devices, err := s.load(ctx)
	if err != nil {
		return out, err
	}
	reg, err := s.registered(ctx)
	if err != nil {
		return out, err
	}
	rows, err := s.q.IpamLabels(ctx)
	if err != nil {
		return out, err
	}
	labels := make(map[netip.Prefix]store.IpamLabelsRow, len(rows))
	for _, l := range rows {
		labels[l.Prefix] = l
	}
	out.Name = labels[base].Name
	for _, n := range reg.networks {
		if n.Prefix == base && n.Name != "" {
			out.Name = n.Name
		}
	}
	p := plan(base, devices, reg.fixed)
	out.UsedPercent = p.UsedPercent
	out.Truncated = len(p.Entries) > maxShown
	for _, e := range p.Entries[:min(len(p.Entries), maxShown)] {
		v := EntryView{ID: e.ID, Block: e.String(), Kind: e.Kind, Name: e.Name, Sources: e.Sources}
		if v.Sources == nil {
			v.Sources = []Source{}
		}
		if blocks := e.Prefixes(); len(blocks) == 1 {
			v.Prefix = blocks[0].String()
			if l, ok := labels[blocks[0]]; ok && v.Name == "" {
				v.Name, v.ByLLM = l.Name, l.Origin == "llm"
			}
		}
		out.Entries = append(out.Entries, v)
	}
	for _, f := range p.Free[:min(len(p.Free), maxShown)] {
		out.Free = append(out.Free, f.String())
	}
	if size < base.Bits() || size > base.Addr().BitLen() {
		size = 30 // a link between two devices
		if base.Addr().Is6() {
			size = 64
		}
		if p.Connected || size < base.Bits() {
			size = base.Addr().BitLen()
		}
	}
	out.Size = size
	for _, b := range p.FreeBlocks(size, 8) {
		out.Blocks = append(out.Blocks, b.String())
	}
	return out, nil
}

// --- what a person changes ---

func cleanName(name string, required bool) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if required && name == "" {
		return "", &Invalid{"Diga para que serve."}
	}
	if len([]rune(name)) > 80 || strings.ContainsRune(name, 0) {
		return "", &Invalid{"Use até 80 letras no nome."}
	}
	return name, nil
}

func (s *Service) logged(ctx context.Context, act audit.Actor, action string, fn func(q *store.Queries) (string, error)) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		target, err := fn(q)
		if err != nil {
			return err
		}
		return audit.Log(ctx, q, act, action, target, nil)
	})
}

// AddNetwork registers a network of the company.
func (s *Service) AddNetwork(ctx context.Context, act audit.Actor, prefix, name string) error {
	p, err := ParseNetwork(prefix)
	if err != nil {
		return err
	}
	if name, err = cleanName(name, false); err != nil {
		return err
	}
	return s.logged(ctx, act, "ipam_rede_criada", func(q *store.Queries) (string, error) {
		_, err := q.IpamAddNetwork(ctx, store.IpamAddNetworkParams{Prefix: p, Name: name, CreatedBy: act.UserID})
		return p.String(), err
	})
}

// DeleteNetwork only forgets the network. The reservations in it stay.
func (s *Service) DeleteNetwork(ctx context.Context, act audit.Actor, id int64) error {
	return s.logged(ctx, act, "ipam_rede_removida", func(q *store.Queries) (string, error) {
		p, err := q.IpamDeleteNetwork(ctx, id)
		return p.String(), err
	})
}

// Reserve sets a free block of base apart.
func (s *Service) Reserve(ctx context.Context, act audit.Actor, base, prefix, name string) error {
	b, err := ParseNetwork(base)
	if err != nil {
		return err
	}
	p, err := ParseNetwork(prefix)
	if err != nil {
		return err
	}
	if name, err = cleanName(name, true); err != nil {
		return err
	}
	devices, err := s.load(ctx)
	if err != nil {
		return err
	}
	reg, err := s.registered(ctx)
	if err != nil {
		return err
	}
	taken := &Invalid{p.String() + " não está livre em " + b.String() + ". Atualize a página e escolha outro."}
	if !plan(b, devices, reg.fixed).IsFree(p) {
		return taken
	}
	err = s.logged(ctx, act, "ipam_reserva_criada", func(q *store.Queries) (string, error) {
		_, err := q.IpamAddReservation(ctx, store.IpamAddReservationParams{Prefix: p, Name: name, CreatedBy: act.UserID})
		return p.String(), err
	})
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == "23P01" {
		return taken // someone reserved it meanwhile
	}
	return err
}

// Release undoes a reservation.
func (s *Service) Release(ctx context.Context, act audit.Actor, id int64) error {
	return s.logged(ctx, act, "ipam_reserva_removida", func(q *store.Queries) (string, error) {
		p, err := q.IpamDeleteReservation(ctx, id)
		return p.String(), err
	})
}

// SetLabel names a subnet. An empty name removes it.
func (s *Service) SetLabel(ctx context.Context, act audit.Actor, prefix, name string) error {
	p, err := ParseNetwork(prefix)
	if err != nil {
		return err
	}
	if name, err = cleanName(name, false); err != nil {
		return err
	}
	return s.logged(ctx, act, "ipam_nome_definido", func(q *store.Queries) (string, error) {
		if name == "" {
			return p.String(), q.IpamDeleteLabel(ctx, p)
		}
		return p.String(), q.IpamSetLabel(ctx, store.IpamSetLabelParams{Prefix: p, Name: name})
	})
}

// --- LLM settings ---

// SettingsView never has the key.
type SettingsView struct {
	Provider  string `json:"provider"` // empty when there is no LLM
	BaseURL   string `json:"base_url"`
	AccountID string `json:"account_id"`
	Model     string `json:"model"`
	HasKey    bool   `json:"has_key"`
}

func (s *Service) settings(ctx context.Context) (*llm.Settings, error) {
	r, err := s.q.LLMSettings(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // no LLM configured
	}
	if err != nil {
		return nil, err
	}
	out := &llm.Settings{Provider: r.Provider, BaseURL: r.BaseUrl, AccountID: r.AccountID, Model: r.Model}
	if r.KeyEncrypted != "" {
		if out.Key, err = crypto.Decrypt(r.KeyEncrypted); err != nil {
			return nil, fmt.Errorf("decrypt the LLM key: %w", err)
		}
	}
	return out, nil
}

// LLM returns the model chosen by the administrator, with its key, or nil. The chat uses it too.
func (s *Service) LLM(ctx context.Context) (*llm.Settings, error) { return s.settings(ctx) }

// Settings shows how the LLM is configured.
func (s *Service) Settings(ctx context.Context) (SettingsView, error) {
	r, err := s.settings(ctx)
	if err != nil || r == nil {
		return SettingsView{}, err
	}
	return SettingsView{r.Provider, r.BaseURL, r.AccountID, r.Model, r.Key != ""}, nil
}

// SaveSettings keeps the stored key when none is typed, as long as it still goes to the same place.
func (s *Service) SaveSettings(ctx context.Context, act audit.Actor, in llm.Settings) error {
	if in.Provider == "" {
		return s.logged(ctx, act, "llm_configurada", func(q *store.Queries) (string, error) { return "desligada", q.DeleteLLMSettings(ctx) })
	}
	in, err := in.Clean()
	if err != nil {
		return err
	}
	if in.Key == "" {
		old, err := s.settings(ctx)
		if err != nil {
			return err
		}
		if old != nil && old.SameTarget(in) {
			in.Key = old.Key
		}
	}
	if in.Provider == llm.Cloudflare && in.Key == "" {
		return &Invalid{"Informe a chave da Cloudflare."}
	}
	p := store.SaveLLMSettingsParams{Provider: in.Provider, BaseUrl: in.BaseURL, AccountID: in.AccountID, Model: in.Model}
	if in.Key != "" {
		if p.KeyEncrypted, err = crypto.Encrypt(in.Key); err != nil {
			return err
		}
	}
	return s.logged(ctx, act, "llm_configurada", func(q *store.Queries) (string, error) { return in.Provider, q.SaveLLMSettings(ctx, p) })
}

// Test asks something simple with the saved settings.
func (s *Service) Test(ctx context.Context) error {
	set, err := s.settings(ctx)
	if err != nil {
		return err
	}
	if set == nil {
		return &Invalid{"Salve a configuração antes de testar."}
	}
	var out struct {
		OK bool `json:"ok"`
	}
	ok, err := llm.JSON(ctx, *set, "Responda somente com JSON.", `Responda exatamente {"ok":true}`, &out)
	if err != nil {
		return err
	}
	if !ok || !out.OK {
		return &Invalid{"A LLM respondeu, mas não seguiu o formato pedido. Tente um modelo maior."}
	}
	return nil
}

// Job is the state of the last organization.
type Job struct {
	Running    bool       `json:"running"`
	Step       string     `json:"step"`
	Links      int        `json:"links"`
	Names      int        `json:"names"`
	Skipped    int        `json:"skipped"` // items the LLM did not answer in the format
	UsedLLM    bool       `json:"used_llm"`
	Error      string     `json:"error"`
	FinishedAt *time.Time `json:"finished_at"`
}

func (s *Service) currentJob() Job {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.job
}

func (s *Service) update(fn func(*Job)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.job)
}
