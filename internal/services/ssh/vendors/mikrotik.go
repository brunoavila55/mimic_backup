package vendors

import (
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
