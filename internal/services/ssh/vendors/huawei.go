package vendors

import (
	"regexp"
	"strings"
)

type HuaweiDriver struct{}

var huaweiCmdLineRe = regexp.MustCompile(`\Adisplay current-configuration.*\r?\n?`)

func init() {
	Register("huawei", &HuaweiDriver{})
}

func (d *HuaweiDriver) GetPrepCommands() []string {
	return []string{"screen-length 0 temporary"}
}

func (d *HuaweiDriver) GetBackupCommand() string {
	return "display current-configuration"
}

func (d *HuaweiDriver) NormalizeConfig(raw string) string {
	config := stripInteractiveFraming(
		raw,
		d.GetPrepCommands(),
		d.GetBackupCommand(),
		isHuaweiConfigStart,
		isHuaweiConfigStatement,
	)
	config = strings.TrimSpace(config)
	if strings.HasPrefix(config, "display current-configuration") {
		config = huaweiCmdLineRe.ReplaceAllString(config, "")
	}
	return strings.TrimSpace(config)
}

func (d *HuaweiDriver) RequiresPTY() bool {
	return true
}

func (d *HuaweiDriver) EndMarkers() []string {
	return []string{"return"}
}

func (d *HuaweiDriver) IsErrorOutput(normalized string) bool {
	return allLinesAreErrors(normalized, isHuaweiErrorLine)
}

func isHuaweiConfigStart(trimmed string) bool {
	return strings.HasPrefix(trimmed, "!Software Version") ||
		strings.HasPrefix(trimmed, "!Last configuration was")
}

func isHuaweiConfigStatement(trimmed string) bool {
	lower := strings.ToLower(trimmed)
	for _, prefix := range []string{
		"sysname ", "interface ", "vlan ", "header ", "aaa", "ip ", "undo ", "acl ", "bgp ", "ospf ",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func isHuaweiErrorLine(trimmed string) bool {
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "error:") {
		return true
	}
	for _, needle := range []string{
		"unrecognized command",
		"incomplete command",
		"ambiguous command",
		"wrong parameter",
		"do not have permission",
		"permission denied",
		"authorization failed",
	} {
		if strings.HasPrefix(lower, needle) || strings.HasPrefix(lower, "error: "+needle) {
			return true
		}
	}
	return false
}
