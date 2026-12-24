package backup

import (
	"crypto/sha256"
	"path/filepath"
	"regexp"
	"strings"

	"mimic/internal/network/store"
)

type identity struct{ vendor, hostname, serial, model, version string }

var (
	hostLine    = regexp.MustCompile(`(?im)^\s*(?:sysname\s+|(?:device\.)?hostname[ =]+|host-name\s+|set system host-name\s+|(?:/system[ /]identity\s+(?:set\s+)?|/system[ /]identity\s*\n\s*set\s+)name\s*=)\s*("[^"\n]+"|[\pL\d._-]+)`)
	serialLine  = regexp.MustCompile(`(?im)^[# !]*(?:serial(?:[- ]?number)?|sn|esn)\s*[:= ]\s*([\w.-]+)`)
	modelLine   = regexp.MustCompile(`(?im)^[# !]*(?:model|board-name|device type)\s*[:= ]\s*([\w.+/-]+)`)
	versionLine = regexp.MustCompile(`(?im)(?:\bRouterOS\s+|\bVRP.*?Version\s+|^[!# ]*(?:software )?version\s*[:= ]\s*|^!Software Version\s+|^\[Version:\s*)([\w.-]+)`)
	oltVersion  = regexp.MustCompile(`(?im)^\[MA(?:56|58)\d{2}(V[0-9A-Za-z]+)`)
	oltModel    = regexp.MustCompile(`(?i)\b(MA(?:56|58)\d{2}(?:-X\d+)?)`)
	signatures  = []struct {
		vendor  string
		pattern *regexp.Regexp
	}{
		{"hillstone", regexp.MustCompile(`(?im)^# global configuration version:|^ip vrouter "|\bHillstone Networks\b`)},
		{"mikrotik", regexp.MustCompile(`(?im)^#.*(?:RouterOS|MikroTik)|^/(?:system[ /]identity|interface (?:bridge|ethernet|wireguard)|ip (?:address|firewall)|ppp secret)\b`)},
		{"fiberhome", regexp.MustCompile(`(?im)^\s*(?:onu (?:ipv6-)?wan-cfg \d|onu wifi (?:attribute|connection) \d|whitelist add (?:phy-id|logic-id|password) |set whitelist (?:phy|logic)_\w+ |set wancfg sl|set authorization sl\w* \d+ link )`)},
		{"huawei_olt", regexp.MustCompile(`(?im)\bMA(?:56|58)\d\d|^\s*(?:interface gpon|ont add|service-port \d+ vlan|\[global-config\]|\[gpon)\b|huawei olt`)},
		{"huawei", regexp.MustCompile(`(?im)^(?:!Software Version|!Last configuration|\s*sysname |#?\s*Huawei|.*\bVRP \(R\)|\s*aaa\s*\n\s*local-user )`)},
		{"cisco", regexp.MustCompile(`(?im)^(?:.*Cisco IOS|version \d+\.\d+|Building configuration|service password-encryption|interface GigabitEthernet\d)`)},
		{"juniper", regexp.MustCompile(`(?im)^(?:set system host-name |.*\bJUNOS\b|system \{)`)},
		{"fortinet", regexp.MustCompile(`(?im)^#config-version=FG|^config system global`)},
	}
	routerDate = regexp.MustCompile(`(?i)^#\s*(?:[a-z]{3}/\d{1,2}/\d{4}|\d{4}[-/]\d\d[-/]\d\d)\s+\d\d?:\d\d:\d\d`)
	huaweiDate = regexp.MustCompile(`(?i)^(?:!Last configuration\b|[!# ]*(?:Time\s*[:=]\s*)?\d{4}[-/]\d\d[-/]\d\d\s+\d\d:\d\d:\d\d)`)
)

func capture(re *regexp.Regexp, text string) string {
	if m := re.FindStringSubmatch(text); len(m) > 1 && !strings.Contains(m[1], "[SEGREDO:") {
		return strings.Trim(m[1], `"`)
	}
	return ""
}

// Only inspect signatures. Metadata is extracted from the masked view.
func identify(text string) identity {
	d := identity{hostname: capture(hostLine, text), serial: capture(serialLine, text), model: capture(modelLine, text), version: capture(versionLine, text)}
	for _, sig := range signatures {
		if sig.pattern.MatchString(text) {
			d.vendor = sig.vendor
			break
		}
	}
	if d.vendor == "huawei_olt" && d.model == "" {
		d.model = capture(oltModel, text)
		if d.version == "" {
			d.version = capture(oltVersion, text)
		}
	}
	return d
}

func digest(lines []string) []byte {
	h := sha256.New()
	header := true
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if header && i < 20 {
			if loc := routerDate.FindStringIndex(t); loc != nil {
				// Preserve the RouterOS version on the same line as the time.
				line = strings.TrimSpace(t[loc[1]:])
				if line == "" {
					continue
				}
			} else if huaweiDate.MatchString(t) {
				continue
			} else if t != "" && !strings.HasPrefix(t, "#") && !strings.HasPrefix(t, "!") && !strings.Contains(strings.ToLower(t), "display current-configuration") {
				header = false
			}
		}
		h.Write([]byte(line))
		h.Write([]byte{'\n'})
	}
	return h.Sum(nil)
}

var normalizeName = strings.NewReplacer("-", "", "_", "", ".", "", " ", "")

func similar(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	a, b = strings.ToLower(a), strings.ToLower(b)
	if normalizeName.Replace(a) == normalizeName.Replace(b) {
		return true
	}
	for _, sep := range []string{"-", "_", ".", " "} {
		if strings.HasPrefix(a, b+sep) || strings.HasPrefix(b, a+sep) {
			return true
		}
	}
	return false
}

// A serial uniquely identifies hardware. A conflicting serial, a partial
// match or two different names pointing to distinct rows require review.
func match(d identity, filename string, options []store.BackupDeviceOptionsRow) (id *int64, create bool, candidates []DeviceRef) {
	stem := strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))
	var serial, exact, near []DeviceRef
	conflict := false
	for _, o := range options {
		ref := DeviceRef{o.ID, o.Name, o.Role, o.Vendor}
		if d.serial != "" && strings.EqualFold(d.serial, o.Serial) {
			serial = append(serial, ref)
		}
		matches := func(s string) bool {
			return s != "" && (strings.EqualFold(s, o.Name) || strings.EqualFold(s, o.Hostname))
		}
		host, file := matches(d.hostname), matches(stem)
		switch {
		case host || file:
			exact = append(exact, ref)
			if d.serial != "" && o.Serial != "" && !strings.EqualFold(d.serial, o.Serial) || file && !host && d.hostname != "" {
				conflict = true
			}
		case similar(d.hostname, o.Name) || similar(d.hostname, o.Hostname) || similar(stem, o.Name) || similar(stem, o.Hostname):
			near = append(near, ref)
		}
	}
	switch {
	case len(serial) == 1:
		return &serial[0].ID, false, []DeviceRef{}
	case len(serial) > 1:
		return nil, false, serial
	case len(exact) == 1 && !conflict:
		return &exact[0].ID, false, []DeviceRef{}
	case len(exact)+len(near) > 0:
		return nil, false, append(exact, near...)
	default:
		return nil, d.hostname != "", []DeviceRef{}
	}
}

var nameWord = regexp.MustCompile(`[a-z]+`)

// SuggestRole starts a new device with the role its own name states, such as
// core-01 or OLT_CENTRO. The user can change it. It is never applied to an
// existing device, and an unclear name stays as "outro".
func SuggestRole(name string) string {
	role := "outro"
	for _, w := range nameWord.FindAllString(strings.ToLower(name), -1) {
		found := ""
		switch w {
		case "core", "nucleo":
			found = "core"
		case "borda", "border", "edge":
			found = "borda"
		case "bng", "bras", "pppoe":
			found = "bng"
		case "cgnat", "cgn":
			found = "cgnat"
		case "olt":
			found = "olt"
		case "sw", "switch":
			found = "switch"
		case "cpe":
			found = "cpe"
		}
		if found == "" || found == role {
			continue
		}
		if role != "outro" {
			return "outro"
		}
		role = found
	}
	return role
}
