package vendors

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
)

type Driver interface {
	GetPrepCommands() []string
	GetBackupCommand() string
	NormalizeConfig(raw string) string
	RequiresPTY() bool
}

// Facts identify the device. Empty fields are unknown.
type Facts struct{ Model, OSVersion, Serial string }

// FactsReader is implemented by drivers whose raw output tells what the device is.
// It runs before NormalizeConfig, which removes those lines.
type FactsReader interface {
	ReadFacts(raw string) Facts
}

// EndMarkerProvider is implemented by interactive drivers whose output ends
// with a known standalone marker line (such as "end" or "return").
type EndMarkerProvider interface {
	EndMarkers() []string
}

// ErrorOutputDetector is implemented by drivers that can recognize when the
// normalized output of a backup command contains only a device CLI error.
type ErrorOutputDetector interface {
	IsErrorOutput(normalized string) bool
}

var registry = make(map[string]Driver)

func Register(vendor string, driver Driver) {
	registry[strings.ToLower(vendor)] = driver
}

func GetDriver(vendor string) (Driver, error) {
	d, ok := registry[strings.ToLower(vendor)]
	if !ok {
		return nil, fmt.Errorf("no ssh driver registered for vendor %s", vendor)
	}
	return d, nil
}

// Target completes a query about one address or one interface. Both are checked by
// ParseTarget, so neither can carry another command.
type Target struct {
	Address   netip.Addr
	Interface string
}

// DiagnosticsProvider is implemented by drivers that can also answer questions about logs
// and the current state. The list of queries is part of the code and only reads.
type DiagnosticsProvider interface {
	// Diagnostic returns alternatives for different versions of the system: the first one
	// the device accepts is used.
	Diagnostic(kind string, target Target) ([]string, error)
}

var interfaceName = regexp.MustCompile(`^[\p{L}\p{N}<][\p{L}\p{N} ._/:@<>+()-]{0,63}$`)

// ParseTarget refuses anything that is not one IP address and one plain interface name.
func ParseTarget(address, iface string) (Target, error) {
	var t Target
	if address != "" {
		a, err := netip.ParseAddr(address)
		if err != nil || a.Zone() != "" {
			return t, errors.New("Informe um único endereço IP, sem máscara nem nome.")
		}
		t.Address = a
	}
	if iface != "" && !interfaceName.MatchString(iface) {
		return t, errors.New("O nome da interface tem caracteres que o Mimic não aceita em uma consulta.")
	}
	t.Interface = iface
	return t, nil
}
