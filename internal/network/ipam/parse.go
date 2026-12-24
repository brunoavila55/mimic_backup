// Package ipam finds in the backups which addresses are in use and calculates what is free.
// The answer is always calculated here. The LLM only suggests names and links.
package ipam

import (
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

// Port is an interface found in a configuration.
type Port struct {
	Name, Comment string
	Line          int
	Addresses     []Address
}

// Address is an address of an interface, with the size of its subnet.
type Address struct {
	Prefix  netip.Prefix // not masked: keeps the address
	Comment string
	Line    int
}

// Mention is any other place where an address or block appears.
type Mention struct {
	Range
	Kind string // rota, agregado, pool or citado
	Line int
}

// Config is what matters of one configuration.
type Config struct {
	Ports    []Port
	Mentions []Mention
}

type logicalLine struct {
	text   string
	number int
}

// joinLines puts together the lines RouterOS breaks with a backslash.
func joinLines(text string) []logicalLine {
	var out []logicalLine
	open := false
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if open {
			last := &out[len(out)-1]
			last.text = strings.TrimSuffix(last.text, `\`) + strings.TrimLeft(line, " ")
		} else {
			out = append(out, logicalLine{line, i + 1})
		}
		open = strings.HasSuffix(line, `\`) && !strings.HasSuffix(line, `\\`)
	}
	return out
}

// Parse reads the interfaces of RouterOS exports and of configurations in "interface" blocks
// (Huawei, Hillstone, Cisco), and every address written anywhere in the file.
func Parse(text string) Config {
	lines := joinLines(text)
	p := &parser{ports: map[string]int{}}
	routerOS := false
	for _, l := range lines {
		if strings.HasPrefix(l.text, "/interface") || strings.HasPrefix(l.text, "/ip ") || strings.HasPrefix(l.text, "/system ") {
			routerOS = true
			break
		}
	}
	if routerOS {
		p.routerOS(lines)
	} else {
		p.blocks(lines)
	}
	return p.out
}

type parser struct {
	out   Config
	ports map[string]int
}

func (p *parser) port(name string, line int) *Port {
	i, ok := p.ports[name]
	if !ok {
		i = len(p.out.Ports)
		p.ports[name] = i
		p.out.Ports = append(p.out.Ports, Port{Name: name, Line: line})
	}
	return &p.out.Ports[i]
}

func (p *parser) address(port string, a Address) {
	if port == "" || !a.Prefix.IsValid() || a.Prefix.Addr().IsUnspecified() {
		return
	}
	t := p.port(port, a.Line)
	t.Addresses = append(t.Addresses, a)
}

// --- RouterOS ---

var routerOSVerb = regexp.MustCompile(` (?:add|set|remove|print|export)(?: |$)`)

func (p *parser) routerOS(lines []logicalLine) {
	section := ""
	for _, l := range lines {
		text := strings.TrimSpace(l.text)
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		if strings.HasPrefix(text, "/") {
			section = text
			if at := routerOSVerb.FindStringIndex(text); at != nil {
				section, text = text[:at[0]], text[at[0]+1:]
			} else {
				continue
			}
		}
		v := routerOSValues(text)
		words := strings.Fields(section)
		switch {
		case section == "/ip address" || section == "/ipv6 address":
			p.address(v["interface"], Address{parsePrefix(v["address"]), v["comment"], l.number})
			continue
		case len(words) == 2 && words[0] == "/interface" && words[1] != "list":
			name := v["name"]
			if name == "" {
				name = v["default-name"]
			}
			if name != "" {
				t := p.port(name, l.number)
				if t.Comment == "" {
					t.Comment = v["comment"]
				}
			}
		}
		kind := "citado"
		switch section {
		case "/ip route", "/ipv6 route":
			kind = "rota"
			if _, flag := v["blackhole"]; flag || v["type"] == "blackhole" || strings.HasPrefix(text, "add blackhole ") || strings.Contains(text, " blackhole ") {
				kind = "agregado"
			}
			text = "dst-address=" + v["dst-address"]
		case "/ip pool", "/ipv6 pool":
			kind = "pool"
		}
		p.mentions(text, kind, l.number)
	}
}

// routerOSValues reads key=value and key="value with spaces", also inside [ find ... ].
func routerOSValues(s string) map[string]string {
	out := map[string]string{}
	for i := 0; i < len(s); {
		if strings.IndexByte(" []", s[i]) >= 0 {
			i++
			continue
		}
		start := i
		for i < len(s) && s[i] != '=' && s[i] != ' ' {
			i++
		}
		if i >= len(s) || s[i] == ' ' {
			continue
		}
		key := s[start:i]
		i++
		var value strings.Builder
		if i < len(s) && s[i] == '"' {
			for i++; i < len(s) && s[i] != '"'; i++ {
				if s[i] == '\\' && i+1 < len(s) {
					i++
				}
				value.WriteByte(s[i])
			}
			i++
		} else {
			for i < len(s) && s[i] != ' ' && s[i] != ']' {
				value.WriteByte(s[i])
				i++
			}
		}
		if _, seen := out[key]; !seen {
			out[key] = value.String()
		}
	}
	return out
}

// --- configurations in blocks ---

// A route to nowhere only announces the block. It does not say that the block is in use.
var nullRoute = regexp.MustCompile(`\bnull ?0\b`)

func (p *parser) blocks(lines []logicalLine) {
	current, indent := "", 0
	for _, l := range lines {
		text := strings.TrimSpace(l.text)
		words := strings.Fields(text)
		if len(words) == 0 {
			continue
		}
		depth := len(l.text) - len(strings.TrimLeft(l.text, " \t"))
		if strings.EqualFold(words[0], "interface") && len(words) >= 2 && len(words) <= 3 {
			// "interface Eth-Trunk 1" and "interface eth 0/19" have the number apart.
			current, indent = strings.Join(words[1:], " "), depth
			p.port(current, l.number)
			continue
		}
		if current != "" {
			ended := strings.ContainsAny(text[:1], "#!") || (depth < indent) || (depth == indent && indent == 0)
			switch strings.ToLower(text) {
			case "quit", "exit", "return", "end":
				ended = true
			}
			if ended {
				current = ""
			}
		}
		if current != "" {
			switch strings.ToLower(words[0]) {
			case "description", "alias":
				if t := p.port(current, l.number); t.Comment == "" {
					t.Comment = strings.Trim(strings.TrimSpace(text[len(words[0]):]), `"'`)
				}
			case "ip", "ipv6":
				if len(words) >= 3 && strings.EqualFold(words[1], "address") {
					size := ""
					if len(words) > 3 {
						size = words[3]
					}
					if a := parseSized(words[2], size); a.IsValid() {
						p.address(current, Address{a, "", l.number})
						continue
					}
				}
			}
		}
		lower := strings.ToLower(text)
		kind := "citado"
		switch {
		case strings.HasPrefix(lower, "ip route"), strings.HasPrefix(lower, "ipv6 route"):
			// Only the destination is in use. The next hop belongs to another subnet.
			if m := findMentions(text, false); len(m) > 0 {
				kind := "rota"
				if nullRoute.MatchString(lower) {
					kind = "agregado"
				}
				p.out.Mentions = append(p.out.Mentions, Mention{m[0], kind, l.number})
			}
			continue
		case strings.HasPrefix(lower, "section "), strings.Contains(lower, "address-group"), strings.HasPrefix(lower, "ip pool"):
			kind = "pool"
		}
		p.mentions(text, kind, l.number)
	}
}

func (p *parser) mentions(text, kind string, line int) {
	for _, r := range findMentions(text, kind == "pool" || strings.Contains(strings.ToLower(text), "range")) {
		p.out.Mentions = append(p.out.Mentions, Mention{r, kind, line})
	}
}

// --- addresses ---

func parsePrefix(s string) netip.Prefix {
	if p, err := netip.ParsePrefix(s); err == nil {
		return p
	}
	if a, err := netip.ParseAddr(s); err == nil && a.Zone() == "" {
		return netip.PrefixFrom(a, a.BitLen())
	}
	return netip.Prefix{}
}

// parseSized accepts "a/24", "a 24", "a /24" and "a 255.255.255.0".
func parseSized(address, size string) netip.Prefix {
	if strings.Contains(address, "/") {
		return parsePrefix(address)
	}
	a, err := netip.ParseAddr(address)
	if err != nil {
		return netip.Prefix{}
	}
	if n, err := strconv.Atoi(strings.TrimPrefix(size, "/")); err == nil && n >= 0 && n <= a.BitLen() {
		return netip.PrefixFrom(a, n)
	}
	if n, ok := maskBits(size, false); ok && a.Is4() {
		return netip.PrefixFrom(a, n)
	}
	return netip.PrefixFrom(a, a.BitLen())
}

// maskBits reads 255.255.255.0 or, when inverted, 0.0.0.255.
func maskBits(s string, inverted bool) (int, bool) {
	a, err := netip.ParseAddr(s)
	if err != nil || !a.Is4() {
		return 0, false
	}
	b := a.As4()
	v := uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
	if inverted {
		v = ^v
	}
	n := 0
	for n < 32 && v&(1<<(31-n)) != 0 {
		n++
	}
	return n, v<<n == 0
}

var (
	v4Token = regexp.MustCompile(`(?:\d{1,3}\.){3}\d{1,3}(?:/\d{1,2})?`)
	v6Token = regexp.MustCompile(`[0-9A-Fa-f]{0,4}:[0-9A-Fa-f:]*:[0-9A-Fa-f:.]*(?:/\d{1,3})?`)
	sizeV4  = regexp.MustCompile(`^ (?:mask )?(\d{1,2})(?: |$)`)
	maskV4  = regexp.MustCompile(`^ (?:mask )?((?:\d{1,3}\.){3}\d{1,3})(?: |$)`)
	nextV4  = regexp.MustCompile(`^(?: ?- ?| )((?:\d{1,3}\.){3}\d{1,3})(?:[ ,]|$)`)
)

// findMentions returns every address, block or range of a line. With ranges, two addresses in a
// row are the ends of one.
func findMentions(text string, ranges bool) []Range {
	var out []Range
	for i := 0; i < len(text); {
		at := v4Token.FindStringIndex(text[i:])
		if at == nil {
			break
		}
		start, end := i+at[0], i+at[1]
		i = end
		// Part of something longer, such as a version or a serial number.
		if (start > 0 && (isWord(text[start-1]) || text[start-1] == '.')) || (end < len(text) && (isWord(text[end]) || (text[end] == '.' && end+1 < len(text) && isWord(text[end+1])))) {
			continue
		}
		p := parsePrefix(text[start:end])
		if !p.IsValid() {
			continue
		}
		rest := text[end:]
		if !strings.Contains(text[start:end], "/") {
			aligned := func(n int) bool { return n > 0 && netip.PrefixFrom(p.Addr(), n).Masked().Addr() == p.Addr() }
			if m := maskV4.FindStringSubmatchIndex(rest); m != nil {
				value := rest[m[2]:m[3]]
				n, ok := maskBits(value, false)
				if !ok || n == 0 {
					n, ok = maskBits(value, true)
				}
				if ok && (aligned(n) || strings.HasPrefix(value, "255.")) {
					out = append(out, prefixRange(netip.PrefixFrom(p.Addr(), n).Masked()))
					i = end + m[3]
					continue
				}
			}
			if m := nextV4.FindStringSubmatchIndex(rest); m != nil && (ranges || rest[m[2]-1] == '-') {
				if last, err := netip.ParseAddr(rest[m[2]:m[3]]); err == nil && !last.Less(p.Addr()) {
					out = append(out, Range{p.Addr(), last})
					i = end + m[3]
					continue
				}
			}
			if m := sizeV4.FindStringSubmatch(rest); m != nil {
				if n, _ := strconv.Atoi(m[1]); n <= 32 && aligned(n) {
					p = netip.PrefixFrom(p.Addr(), n)
				}
			}
		}
		out = append(out, prefixRange(p.Masked()))
	}
	for _, at := range v6Token.FindAllStringIndex(text, -1) {
		if (at[0] > 0 && isWord(text[at[0]-1])) || (at[1] < len(text) && isWord(text[at[1]])) {
			continue
		}
		p := parsePrefix(text[at[0]:at[1]])
		if !p.IsValid() || !p.Addr().Is6() || p.Addr().Is4In6() {
			continue
		}
		if !strings.Contains(text[at[0]:at[1]], "/") {
			if f := strings.Fields(text[at[1]:]); len(f) > 0 {
				if n, err := strconv.Atoi(f[0]); err == nil && n > 0 && n <= 128 && netip.PrefixFrom(p.Addr(), n).Masked().Addr() == p.Addr() {
					p = netip.PrefixFrom(p.Addr(), n)
				}
			}
		}
		out = append(out, prefixRange(p.Masked()))
	}
	return out
}

func isWord(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b == '_'
}
