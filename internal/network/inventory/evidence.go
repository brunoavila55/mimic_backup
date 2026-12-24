package inventory

import (
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	continuation = regexp.MustCompile(`\\[ \t]*\n[ \t]*`)
	vlanRange    = regexp.MustCompile(`(?i)\b([0-9]{1,4})\s*(?:-|to)\s*([0-9]{1,4})\b`)
	// StoneOS names a subinterface after its VLAN, which appears nowhere else.
	stoneOSVLAN = regexp.MustCompile(`(?m)^\s*interface (?:x?ethernet|aggregate|redundant)\d+(?:/\d+)*\.(\d{1,4})\s*$`)
	nameField   = regexp.MustCompile(`(nome|name|interface|porta|bridge|vrf|pool|lista|peer|perfil|profile|gateway|next_hop|vizinho|neighbor|endereco|endereço|address|hostname|port_name|route_map|routing_table|prefix_list|^ip$|^ip_|_ip$)`)
)

func attributesPresent(text string, value any, key string, vlan bool) bool {
	switch v := value.(type) {
	case map[string]any:
		for k, child := range v {
			k = strings.ToLower(k)
			if !attributesPresent(text, child, k, vlan || strings.Contains(k, "vlan")) {
				return false
			}
		}
	case []any:
		for _, child := range v {
			if !attributesPresent(text, child, key, vlan) {
				return false
			}
		}
	case string:
		if nameField.MatchString(key) || strings.Contains(key, "vlan") || vlan && key == "id" {
			return present(text, v, vlan)
		}
		for _, part := range fields(v) {
			if _, ok := parseAddress(part); ok && !present(text, part, false) {
				return false
			}
		}
	case float64, int, int64, int32, json.Number:
		if strings.Contains(key, "vlan") || vlan && key == "id" {
			return present(text, fmt.Sprint(v), true)
		}
	}
	return true
}

func fields(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune("=,;\"'[]()", r) })
}

func parseAddress(s string) (netip.Prefix, bool) {
	if p, err := netip.ParsePrefix(s); err == nil {
		return p, true
	}
	addr, err := netip.ParseAddr(s)
	return netip.PrefixFrom(addr, addr.BitLen()), err == nil
}

func present(text, value string, vlan bool) bool {
	value = strings.Trim(strings.TrimSpace(value), "\"'")
	if value == "" {
		return false
	}
	if want, ok := parseAddress(value); ok {
		parts := fields(text)
		for i, part := range parts {
			got, ok := parseAddress(part)
			if !ok || got.Addr() != want.Addr() {
				continue
			}
			if !strings.Contains(value, "/") {
				return true
			}
			if strings.Contains(part, "/") {
				if got.Bits() == want.Bits() {
					return true
				}
				continue
			}
			if got.Addr().Is4() && i+1 < len(parts) {
				mask := net.ParseIP(parts[i+1]).To4()
				if n, bits := net.IPMask(mask).Size(); bits == 32 && n == want.Bits() {
					return true
				}
			}
		}
		return false
	}
	if vlan {
		if id, err := strconv.Atoi(value); err == nil {
			if id < 1 || id > 4094 {
				return false
			}
			for _, match := range stoneOSVLAN.FindAllStringSubmatch(text, -1) {
				if match[1] == strconv.Itoa(id) {
					return true
				}
			}
			for _, match := range vlanRange.FindAllStringSubmatch(text, -1) {
				low, _ := strconv.Atoi(match[1])
				high, _ := strconv.Atoi(match[2])
				if low <= id && id <= high {
					return true
				}
			}
		}
	}
	// A quoted name may contain spaces. Compare whole identifiers, never substrings.
	for offset := 0; ; {
		i := strings.Index(text[offset:], value)
		if i < 0 {
			return false
		}
		i += offset
		before, _ := utf8.DecodeLastRuneInString(text[:i])
		after, _ := utf8.DecodeRuneInString(text[i+len(value):])
		if !identifier(before) && !identifier(after) {
			return true
		}
		offset = i + len(value)
	}
}
func identifier(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("_.-/:", r)
}
