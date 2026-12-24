package vendors

import (
	"fmt"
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
