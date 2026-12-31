package vendors

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

type MikroTikDriver struct{}

func init() {
	Register("mikrotik", &MikroTikDriver{})
	Register("mikrotik_routeros", &MikroTikDriver{})
}

func (d *MikroTikDriver) GetPrepCommands() []string {
	return nil
}

func (d *MikroTikDriver) GetBackupCommand() string {
	return "/export"
}

func (d *MikroTikDriver) NormalizeConfig(raw string) string {
	config := strings.TrimSpace(raw)
	re := regexp.MustCompile(`(?m)^#.*(?:by RouterOS|software id|model =|serial number|build-time:).*\r?\n?`)
	config = re.ReplaceAllString(config, "")
	return strings.TrimSpace(config)
}

func (d *MikroTikDriver) RequiresPTY() bool {
	return false
}

func (d *MikroTikDriver) IsErrorOutput(normalized string) bool {
	return allLinesAreErrors(normalized, isMikroTikErrorLine)
}

func isMikroTikErrorLine(trimmed string) bool {
	lower := strings.ToLower(trimmed)
	for _, prefix := range []string{
		"bad command name",
		"not enough permissions",
		"failure:",
		"script error:",
		"syntax error",
		"expected end of command",
		"expected command name",
		"no such command",
		"permission denied",
		"interrupted",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

var (
	mikrotikVersion = regexp.MustCompile(`(?m)^#.*by RouterOS ([0-9][0-9A-Za-z.]*)`)
	mikrotikModel   = regexp.MustCompile(`(?m)^# model = (.+?)\s*$`)
	mikrotikSerial  = regexp.MustCompile(`(?m)^# serial number = (\S+)`)
)

// ReadFacts reads the header that /export writes and NormalizeConfig drops.
func (d *MikroTikDriver) ReadFacts(raw string) Facts {
	first := func(re *regexp.Regexp) string {
		if m := re.FindStringSubmatch(raw); m != nil {
			return m[1]
		}
		return ""
	}
	return Facts{Model: first(mikrotikModel), OSVersion: first(mikrotikVersion), Serial: first(mikrotikSerial)}
}

// Fixed queries that need only the policies ssh and read. The whole routing table and the list
// of customer sessions stay out: they are heavy on a border router and on a BRAS.
var mikrotikDiagnostics = map[string][]string{
	"log":          {"/log print without-paging"},
	"relogio":      {"/system clock print"},
	"recursos":     {"/system resource print"},
	"processador":  {"/system resource cpu print without-paging"},
	"saude":        {"/system health print"},
	"interfaces":   {"/interface print detail without-paging where !dynamic"},
	"erros_portas": {"/interface ethernet print stats without-paging"},
	"enderecos":    {"/ip address print without-paging where !dynamic"},
	"vizinhos":     {"/ip neighbor print detail without-paging"},
	"arp":          {"/ip arp print without-paging"},
	"ospf":         {"/routing ospf neighbor print without-paging"},
	"bgp":          {"/routing bgp session print without-paging", "/routing bgp peer print status without-paging"},
	"rota_padrao":  {"/ip route print detail without-paging where dst-address=0.0.0.0/0"},
	"sessoes_ppp":  {"/ppp active print count-only"},
	"conexoes":     {"/ip firewall connection print count-only"},
}

// Diagnostic only prints, monitors once or sends five pings. ping needs the policy test.
func (d *MikroTikDriver) Diagnostic(kind string, t Target) ([]string, error) {
	switch kind {
	case "ping", "rota":
		if !t.Address.IsValid() {
			return nil, errors.New("Informe o IP desta consulta.")
		}
		if kind == "ping" {
			return []string{fmt.Sprintf("/ping address=%s count=5", t.Address)}, nil
		}
		menu := "/ip"
		if t.Address.Is6() {
			menu = "/ipv6"
		}
		return []string{fmt.Sprintf("%s route print detail without-paging where %s in dst-address", menu, t.Address)}, nil
	case "trafego", "porta":
		if t.Interface == "" {
			return nil, errors.New("Informe a interface desta consulta.")
		}
		if kind == "trafego" {
			return []string{fmt.Sprintf(`/interface monitor-traffic "%s" once`, t.Interface)}, nil
		}
		return []string{fmt.Sprintf(`/interface ethernet monitor "%s" once`, t.Interface)}, nil
	}
	if commands, ok := mikrotikDiagnostics[kind]; ok {
		return commands, nil
	}
	return nil, errors.New("Esta consulta não existe.")
}
