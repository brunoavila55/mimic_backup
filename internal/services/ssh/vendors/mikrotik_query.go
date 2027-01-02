package vendors

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// What the AI may ask of RouterOS. Everything here is an allowlist, with exact words: RouterOS
// also accepts shortened ones, and "/interface set print" is a change of the port "print".

// Menus that show the state. Left out on purpose: menus that hold passwords, which print can show
// in columns without a name beside them (ppp secret, user, radius, ipsec, wireguard, snmp community,
// wireless security), scripts, files and the log, which has its own query.
var mikrotikPrint = words(`
interface | interface bonding | interface bridge | interface bridge host | interface bridge port | interface bridge vlan
interface bridge mdb | interface ethernet | interface ethernet poe | interface ethernet switch | interface ethernet switch port
interface list member | interface vlan | interface vrrp | interface wireless registration-table | interface wifi registration-table
interface wifiwave2 registration-table | interface eoip | interface gre | interface vxlan | interface vxlan vteps | interface vpls
ip address | ip arp | ip neighbor | ip route | ip route rule | ip route nexthop | ip vrf | ip pool | ip pool used | ip settings
ip dns cache | ip dhcp-client | ip dhcp-server lease | ip dhcp-server network | ip traffic-flow
ip firewall filter | ip firewall nat | ip firewall mangle | ip firewall raw | ip firewall connection | ip firewall connection tracking
ip firewall address-list
ipv6 address | ipv6 neighbor | ipv6 route | ipv6 pool | ipv6 pool used | ipv6 settings | ipv6 nd | ipv6 nd prefix | ipv6 dhcp-client
ipv6 dhcp-server binding | ipv6 firewall filter | ipv6 firewall connection | ipv6 firewall address-list
mpls forwarding-table | mpls interface | mpls ldp interface | mpls ldp neighbor | mpls ldp local-mapping | mpls ldp remote-mapping
mpls traffic-eng tunnel | mpls traffic-eng interface
ppp active
queue simple | queue tree | queue type | queue interface
routing route | routing table | routing rule | routing nexthop | routing id | routing stats process | routing stats pcap
routing bgp advertisements | routing bgp session | routing bgp peer | routing bgp network | routing bgp instance | routing bgp vpnv4-route
routing bgp vpls
routing ospf neighbor | routing ospf interface | routing ospf lsa | routing ospf instance | routing ospf area | routing ospf nbma-neighbor
routing ospf area-border-router | routing ospf as-border-router
routing ospf-v3 neighbor | routing ospf-v3 interface | routing ospf-v3 lsa | routing ospf-v3 instance | routing ospf-v3 area
routing bfd session | routing bfd neighbor | routing filter rule | routing filter | routing pimsm neighbor | routing igmp-proxy mfc
system clock | system resource | system resource cpu | system resource irq | system resource pci | system health | system identity
system license | system package | system routerboard | system ntp client | system ntp client servers
`)

// One reading of each. Names of ports are checked as in the fixed queries.
var mikrotikMonitor = words(`
interface monitor-traffic | interface monitor | interface ethernet monitor | interface ethernet poe monitor | interface bonding monitor
interface bonding monitor-slaves | interface bridge monitor | interface bridge port monitor | interface vrrp monitor | interface lte monitor
interface wireless monitor | interface wifi monitor | interface wifiwave2 monitor | interface pppoe-client monitor | interface vpls monitor
interface eoip monitor | interface gre monitor | system resource monitor
mpls traffic-eng tunnel monitor
`)

// On a border router or a BRAS these have thousands of lines.
var mikrotikHeavy = words(`
ip route | ipv6 route | routing route | routing bgp advertisements | routing bgp vpnv4-route | ip firewall connection | ipv6 firewall connection
ip firewall address-list | ipv6 firewall address-list | ppp active | queue simple | interface bridge host | ip dns cache
mpls forwarding-table | mpls ldp local-mapping | mpls ldp remote-mapping | routing ospf lsa | routing ospf-v3 lsa | ip dhcp-server lease
ipv6 dhcp-server binding
`)

func words(list string) []string {
	var out []string
	for line := range strings.Lines(list) {
		for menu := range strings.SplitSeq(line, "|") {
			if menu = strings.TrimSpace(menu); menu != "" {
				out = append(out, menu)
			}
		}
	}
	return out
}

var (
	mikrotikPrintFlags = []string{"detail", "terse", "brief", "value-list", "stats", "status", "bytes", "packets", "rate", "count-only", "without-paging", "show-ids", "all", "dynamic", "static", "active"}
	// Free text and passwords cannot be filtered: the filter sees the text before the mask, so
	// the answer, even empty, would tell what is there.
	mikrotikHiddenKey = regexp.MustCompile(`(?i)comment|message|pass|secret|key|community|script|psk|token|auth`)
	mikrotikWord      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	mikrotikColumns   = regexp.MustCompile(`^[a-z0-9-]+(?:\.[a-z0-9-]+)*(?:,[a-z0-9-]+(?:\.[a-z0-9-]+)*)*$`)
	mikrotikFilter    = regexp.MustCompile(`^!?([a-zA-Z][a-zA-Z0-9.-]*)(?:(?:!=|<=|>=|=|~|<|>)(.*))?$`)
	mikrotikValue     = regexp.MustCompile(`^[\p{L}\p{N}._:/@<>,+!*^|-]*$`)
	mikrotikUser      = regexp.MustCompile(`^[\p{L}\p{N}._@-]{1,64}$`)
	mikrotikGroup     = regexp.MustCompile(`(?:^|\s)group=(?:"([^"]*)"|(\S+))`)
	mikrotikPolicy    = regexp.MustCompile(`(?:^|\s)policy=(?:"([^"]*)"|(\S+))`)
	afterComma        = regexp.MustCompile(`,\s+`)
)

var errMikrotikSyntax = errors.New("O Mimic aceita um comando só, sem ponto e vírgula, colchetes, parênteses, chaves, $, \\ ou script.")

const mikrotikUseful = "O Mimic só aceita print dos menus de estado, monitor com once, /ping e /tool traceroute. A configuração está no backup: use buscar_configuracao ou ler_configuracao. Para o log, use diagnosticar_equipamento."

// token keeps the quotes of the text, so that "a b" stays one word.
type token struct{ text, plain string }

// mikrotikTokens splits by spaces outside quotes and refuses whatever could hold another command.
func mikrotikTokens(s string) ([]token, error) {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > 400 {
		return nil, errors.New("Envie um comando de até 400 caracteres.")
	}
	var out []token
	var text, plain strings.Builder
	quoted := false
	flush := func() {
		if text.Len() > 0 {
			out = append(out, token{text.String(), plain.String()})
			text.Reset()
			plain.Reset()
		}
	}
	for _, r := range s {
		switch {
		case r != ' ' && !unicode.IsPrint(r), strings.ContainsRune("[](){}$\\;?`#'", r):
			return nil, errMikrotikSyntax
		case r == '"':
			quoted = !quoted
			text.WriteRune(r)
		case r == ' ' && !quoted:
			flush()
		default:
			text.WriteRune(r)
			plain.WriteRune(r)
		}
	}
	if quoted {
		return nil, errors.New("Falta fechar as aspas.")
	}
	flush()
	return out, nil
}

// CheckQuery writes the command again from its parts, so that nothing unchecked reaches the device.
func (d *MikroTikDriver) CheckQuery(command string) (string, error) {
	tokens, err := mikrotikTokens(strings.TrimSpace(command))
	if err != nil {
		return "", err
	}
	if len(tokens) == 0 || !strings.HasPrefix(tokens[0].text, "/") {
		return "", errors.New("Comece pelo menu, como /ip address print.")
	}
	// RouterOS 7 also writes /ip/address/print.
	var path []string
	rest := tokens
	for len(rest) > 0 {
		parts := strings.Split(strings.TrimPrefix(rest[0].text, "/"), "/")
		if len(path) > 0 && strings.HasPrefix(rest[0].text, "/") || slices.ContainsFunc(parts, func(p string) bool { return !mikrotikWord.MatchString(p) }) {
			break
		}
		path, rest = append(path, parts...), rest[1:]
		switch verb := path[len(path)-1]; verb {
		case "print":
			return mikrotikPrintQuery(strings.Join(path[:len(path)-1], " "), rest)
		case "monitor", "monitor-traffic", "monitor-slaves":
			return mikrotikMonitorQuery(strings.Join(path, " "), rest)
		case "ping", "traceroute":
			switch strings.Join(path, " ") {
			case "ping", "tool ping":
				return mikrotikProbe("/ping", rest)
			case "tool traceroute":
				return mikrotikProbe("/tool traceroute", rest)
			}
			return "", errors.New(mikrotikUseful)
		case "reboot", "shutdown", "reset-configuration":
			return "", errors.New("É proibido reiniciar, desligar ou zerar equipamento.")
		}
	}
	return "", errors.New(mikrotikUseful)
}

func mikrotikPrintQuery(menu string, args []token) (string, error) {
	if !slices.Contains(mikrotikPrint, menu) {
		return "", errors.New("/" + menu + " print não está na lista do Mimic. " + mikrotikUseful)
	}
	out := "/" + menu + " print"
	light := false
	for i, a := range args {
		name, value, has := strings.Cut(a.text, "=")
		switch {
		case a.text == "where":
			filter, err := mikrotikWhere(args[i+1:])
			if err != nil {
				return "", err
			}
			return out + " where " + filter, nil
		case !has && slices.Contains(mikrotikPrintFlags, name):
			light = light || name == "count-only"
		case has && (name == "proplist" || name == ".proplist") && mikrotikColumns.MatchString(value):
			if mikrotikHiddenKey.MatchString(value) {
				return "", errors.New("Não peça colunas de comentário ou de senha no proplist.")
			}
		case name == "follow" || name == "follow-only" || name == "interval" || name == "file" || name == "append":
			return "", errors.New("O print não pode acompanhar sem fim nem gravar arquivo: tire " + name + ".")
		default:
			return "", fmt.Errorf("O Mimic não conhece %q depois de print. Use where para filtrar.", a.text)
		}
		out += " " + a.text
	}
	if !light && slices.Contains(mikrotikHeavy, menu) {
		return "", errors.New("Esta tabela pode ser enorme. Filtre com where ou conte com count-only.")
	}
	return out, nil
}

// mikrotikWhere accepts comparisons joined by and/or. Spaces around the operator are not needed.
func mikrotikWhere(args []token) (string, error) {
	if len(args) == 0 {
		return "", errors.New("Escreva o filtro depois de where.")
	}
	out := make([]string, len(args))
	expect := true // a comparison, not a joiner
	for i, a := range args {
		out[i] = a.text
		switch a.text {
		case "and", "or", "&&", "||":
			if expect {
				return "", errors.New("Filtro incompleto perto de " + a.text + ".")
			}
			expect = true
			continue
		case "in": // where 192.0.2.1 in dst-address
			if i == 0 || i+1 >= len(args) || !mikrotikWord.MatchString(args[i+1].text) {
				return "", errors.New("Use in como em: where 192.0.2.1 in dst-address.")
			}
			continue
		}
		if _, err := netip.ParseAddr(a.text); err == nil && i+1 < len(args) && args[i+1].text == "in" {
			expect = false
			continue
		}
		m := mikrotikFilter.FindStringSubmatch(a.text)
		if m == nil || !mikrotikQuotedValue(m[2]) {
			return "", fmt.Errorf("O Mimic não entendeu %q no filtro. Use campo=valor, sem espaço em volta do sinal.", a.text)
		}
		if mikrotikHiddenKey.MatchString(m[1]) {
			return "", errors.New("Não dá para filtrar por " + m[1] + ", porque pode ter senha. Filtre por nome, IP ou interface.")
		}
		if slices.Contains([]string{"file", "append", "follow", "follow-only", "interval", "do"}, m[1]) {
			return "", errors.New("Tire " + m[1] + " do filtro.")
		}
		expect = false
	}
	if expect {
		return "", errors.New("O filtro terminou antes da hora.")
	}
	return strings.Join(out, " "), nil
}

// mikrotikQuotedValue accepts a plain value or one that is quoted from start to end.
func mikrotikQuotedValue(v string) bool {
	if inner, ok := strings.CutPrefix(v, `"`); ok {
		inner, ok = strings.CutSuffix(inner, `"`)
		return ok && !strings.Contains(inner, `"`)
	}
	return mikrotikValue.MatchString(v)
}

func mikrotikMonitorQuery(path string, args []token) (string, error) {
	if !slices.Contains(mikrotikMonitor, path) {
		return "", errors.New("/" + path + " não está na lista do Mimic. " + mikrotikUseful)
	}
	once, target := false, ""
	for _, a := range args {
		name, value, has := strings.Cut(a.plain, "=")
		switch {
		case a.text == "once":
			once = true
		case target == "" && has && (name == "interface" || name == "numbers"):
			target = value
		case target == "" && !has:
			target = a.plain
		default:
			return "", fmt.Errorf("O Mimic não aceita %q aqui. Use o nome de uma interface e once.", a.text)
		}
	}
	if !once {
		return "", errors.New("Termine com once, para ler uma vez só.")
	}
	if path == "system resource monitor" {
		if target != "" {
			return "", errors.New("Use /system resource monitor once.")
		}
		return "/" + path + " once", nil
	}
	if !interfaceName.MatchString(target) {
		return "", errors.New("Informe o nome de uma interface.")
	}
	return fmt.Sprintf(`/%s "%s" once`, path, target), nil
}

// mikrotikProbe sends few packets to one address. Without a limit, both would never end.
func mikrotikProbe(command string, args []token) (string, error) {
	trace := command != "/ping"
	count, out := 5, ""
	if trace {
		count = 1
	}
	var address netip.Addr
	seen := map[string]bool{}
	for _, a := range args {
		name, value, has := strings.Cut(a.plain, "=")
		if !has && name != "do-not-fragment" {
			name, value = "address", a.plain
		}
		if seen[name] {
			return "", errors.New("Há um parâmetro repetido.")
		}
		seen[name] = true
		number := func(low, high int) (int, error) {
			n, err := strconv.Atoi(value)
			if err != nil || n < low || n > high {
				return 0, fmt.Errorf("Use %s de %d a %d.", name, low, high)
			}
			return n, nil
		}
		var err error
		switch {
		case name == "address":
			if address, err = netip.ParseAddr(value); err != nil || address.Zone() != "" {
				return "", errors.New("Informe um único endereço IP, sem máscara nem nome.")
			}
		case name == "count":
			high := 10
			if trace {
				high = 3
			}
			if count, err = number(1, high); err != nil {
				return "", err
			}
		case name == "size":
			n, err := number(28, 9000)
			if err != nil {
				return "", err
			}
			out += fmt.Sprintf(" size=%d", n)
		case name == "ttl" && !trace, name == "max-hops" && trace:
			n, err := number(1, 30)
			if err != nil {
				return "", err
			}
			out += fmt.Sprintf(" %s=%d", name, n)
		case name == "src-address":
			src, err := netip.ParseAddr(value)
			if err != nil || src.Zone() != "" {
				return "", errors.New("src-address deve ser um IP.")
			}
			out += " src-address=" + src.String()
		case name == "do-not-fragment" && !trace && (value == "" || value == "yes"):
			out += " do-not-fragment"
		case name == "interface" || name == "routing-table" || name == "vrf":
			if !interfaceName.MatchString(value) {
				return "", errors.New("O valor de " + name + " tem caracteres que o Mimic não aceita.")
			}
			out += fmt.Sprintf(` %s="%s"`, name, value)
		case name == "use-dns" && trace && (value == "yes" || value == "no"):
			out += " use-dns=" + value
		default:
			return "", fmt.Errorf("O Mimic não aceita %s aqui.", name)
		}
	}
	if !address.IsValid() {
		return "", errors.New("Informe o IP de destino.")
	}
	return fmt.Sprintf("%s address=%s count=%d%s", command, address, count, out), nil
}

// CheckReadOnly reads the group of the user. Groups of RADIUS are not in the device, so they are
// refused. The policy reboot is accepted, because the group read has it: the command itself never is.
func (d *MikroTikDriver) CheckReadOnly(user string, run func(string) (string, error)) error {
	user, _, _ = strings.Cut(user, "+") // console options, as in admin+ct80w
	if !mikrotikUser.MatchString(user) {
		return errUnknownUser
	}
	one := func(command string, re *regexp.Regexp) (string, error) {
		text, err := run(command)
		if err != nil {
			return "", err
		}
		found := re.FindAllStringSubmatch(afterComma.ReplaceAllString(text, ","), -1)
		if len(found) != 1 {
			return "", errUnknownUser
		}
		return found[0][1] + found[0][2], nil
	}
	group, err := one(fmt.Sprintf(`/user print terse where name="%s"`, user), mikrotikGroup)
	if err != nil {
		return err
	}
	if !mikrotikUser.MatchString(group) {
		return errUnknownUser
	}
	policy, err := one(fmt.Sprintf(`/user group print terse where name="%s"`, group), mikrotikPolicy)
	if err != nil {
		return err
	}
	granted := strings.Split(policy, ",")
	for _, p := range []string{"write", "policy", "ftp"} {
		if slices.Contains(granted, p) {
			return fmt.Errorf("O usuário deste equipamento está no grupo %s, que pode alterar (%s). Use um usuário do grupo read.", group, p)
		}
		if !slices.Contains(granted, "!"+p) {
			return errUnknownUser
		}
	}
	return nil
}
