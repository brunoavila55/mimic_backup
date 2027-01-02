package diagnostics

import (
	"context"
	"errors"
	"regexp"
	"strings"
)

// Neighbor is a device heard on a port. All of it was written by the other side, so it is only data.
type Neighbor struct {
	Port       string // where it was heard
	Identity   string
	Address    string
	RemotePort string
}

// ErrNoNeighbors means that this kind of device does not tell its neighbors yet.
var ErrNoNeighbors = errors.New("this device has no query for neighbors")

// Neighbors enters the device and reads who is connected to it.
func (s *Service) Neighbors(ctx context.Context, nodeID int64) ([]Neighbor, error) {
	results, err := s.device.Collect(ctx, nodeID, []string{"vizinhos"}, "", "")
	if err != nil {
		return nil, err
	}
	if len(results) != 1 {
		return nil, ErrNoNeighbors
	}
	if results[0].Error != "" {
		return nil, Refusal(results[0].Error)
	}
	return parseNeighbors(results[0].Text), nil
}

var (
	neighborStart = regexp.MustCompile(`^\s*\d+\s`)
	neighborField = regexp.MustCompile(`([a-z0-9-]+)=("(?:[^"\\]|\\.)*"|\S*)`)
)

// parseNeighbors reads "/ip neighbor print detail" of RouterOS, where a long entry takes many lines.
func parseNeighbors(text string) []Neighbor {
	var entries []string
	for line := range strings.Lines(strings.ReplaceAll(text, "\r", "")) {
		line = strings.TrimRight(line, "\n")
		switch {
		case neighborStart.MatchString(line):
			entries = append(entries, line)
		case len(entries) > 0 && strings.TrimSpace(line) != "":
			entries[len(entries)-1] += " " + strings.TrimSpace(line)
		}
	}
	found := []Neighbor{}
	for _, e := range entries {
		f := map[string]string{}
		for _, m := range neighborField.FindAllStringSubmatch(e, -1) {
			if _, again := f[m[1]]; !again {
				f[m[1]] = clean(strings.Trim(m[2], `"`))
			}
		}
		// "sfp1,bridge" is the port and the bridge it belongs to. The other side writes "bridge/sfp1".
		port, _, _ := strings.Cut(f["interface"], ",")
		remote := f["interface-name"]
		remote = remote[strings.LastIndex(remote, "/")+1:]
		if port == "" || f["identity"] == "" && f["address"] == "" {
			continue
		}
		found = append(found, Neighbor{Port: port, Identity: f["identity"], Address: f["address"], RemotePort: remote})
	}
	return found
}

func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > 100 {
		s = string(r[:100])
	}
	return strings.TrimSpace(s)
}
