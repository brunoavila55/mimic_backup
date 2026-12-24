package vendors

import (
	"regexp"
	"strings"
)

// HillstoneDriver reads StoneOS firewalls and CGNAT gateways.
type HillstoneDriver struct{}

var (
	// The two counters move without a configuration change.
	hillstoneVolatileRe = regexp.MustCompile(`(?m)^(?:Building configuration\.*|Running configuration:|# (?:global configuration version|configuration sequence number):.*)[ \t]*\r?(?:\n|\z)`)
	hillstoneBreakRe    = regexp.MustCompile(`\x08+(?: *\x08+)*`) // left where a long line was broken
	hillstoneConfigRe   = regexp.MustCompile(`(?m)^(?:End|(?:Version|hostname|interface|zone|ip vrouter) .*)\r?$`)
)

func init() {
	Register("hillstone", &HillstoneDriver{})
}

// GetPrepCommands also widens the terminal: StoneOS breaks long lines at its
// width, which would split a NAT rule, or a password, in two.
func (d *HillstoneDriver) GetPrepCommands() []string {
	return []string{"terminal length 0", "terminal width 512"}
}

func (d *HillstoneDriver) GetBackupCommand() string {
	return "show configuration running"
}

func (d *HillstoneDriver) NormalizeConfig(raw string) string {
	config := stripInteractiveFraming(
		hillstoneBreakRe.ReplaceAllString(raw, ""),
		d.GetPrepCommands(),
		d.GetBackupCommand(),
		isHillstoneConfigStart,
		isHillstoneConfigStatement,
	)
	return strings.TrimSpace(hillstoneVolatileRe.ReplaceAllString(config, ""))
}

func (d *HillstoneDriver) RequiresPTY() bool {
	return true
}

func (d *HillstoneDriver) EndMarkers() []string {
	return []string{"End"}
}

// IsErrorOutput does not depend on the wording of StoneOS errors: an answer
// without a single configuration line is not a configuration.
func (d *HillstoneDriver) IsErrorOutput(normalized string) bool {
	return !hillstoneConfigRe.MatchString(normalized)
}

func isHillstoneConfigStart(trimmed string) bool {
	return strings.HasPrefix(trimmed, "Building configuration") ||
		strings.HasPrefix(trimmed, "Running configuration:") ||
		strings.HasPrefix(trimmed, "# global configuration version:")
}

func isHillstoneConfigStatement(trimmed string) bool {
	return hillstoneConfigRe.MatchString(trimmed)
}
