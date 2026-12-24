package vendors

import (
	"regexp"
	"strings"
)

type CiscoDriver struct{}

var ciscoVolatileRe = regexp.MustCompile(`(?m)^!(?:!? (?:Last configuration change at|NVRAM config last updated at)|Time:|Running configuration last done at:).*\r?\n?`)

func init() {
	Register("cisco", &CiscoDriver{})
	Register("cisco_ios", &CiscoDriver{})
	Register("cisco_nxos", &CiscoDriver{})
}

func (d *CiscoDriver) GetPrepCommands() []string {
	return []string{"terminal length 0"}
}

func (d *CiscoDriver) GetBackupCommand() string {
	return "show running-config"
}

func (d *CiscoDriver) NormalizeConfig(raw string) string {
	config := stripInteractiveFraming(
		raw,
		d.GetPrepCommands(),
		d.GetBackupCommand(),
		isCiscoConfigStart,
		isCiscoConfigStatement,
	)
	config = strings.TrimSpace(config)
	config = ciscoVolatileRe.ReplaceAllString(config, "")
	return strings.TrimSpace(config)
}

func (d *CiscoDriver) RequiresPTY() bool {
	return true
}

func (d *CiscoDriver) EndMarkers() []string {
	return []string{"end"}
}

func (d *CiscoDriver) IsErrorOutput(normalized string) bool {
	return allLinesAreErrors(normalized, isCiscoErrorLine)
}

func isCiscoConfigStart(trimmed string) bool {
	return strings.HasPrefix(trimmed, "Building configuration...") ||
		strings.HasPrefix(trimmed, "Current configuration :") ||
		strings.HasPrefix(trimmed, "!Command:") ||
		strings.HasPrefix(trimmed, "!Time:") ||
		strings.HasPrefix(trimmed, "!Running configuration")
}

func isCiscoConfigStatement(trimmed string) bool {
	lower := strings.ToLower(trimmed)
	for _, prefix := range []string{
		"version ", "hostname ", "interface ", "banner ", "router ", "ip ", "vlan ", "service ", "aaa ", "line ",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func isCiscoErrorLine(trimmed string) bool {
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "%") {
		msg := strings.TrimSpace(lower[1:])
		for _, needle := range []string{
			"invalid input",
			"invalid command",
			"incomplete command",
			"ambiguous command",
			"unknown command",
			"unrecognized command",
			"authorization failed",
			"command authorization failed",
			"permission denied",
			"not authorized",
			"access denied",
			"privilege",
			"syntax error",
		} {
			if strings.Contains(msg, needle) {
				return true
			}
		}
		return false
	}
	for _, prefix := range []string{
		"command authorization failed",
		"authorization failed",
		"permission denied",
		"access denied",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}
