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
