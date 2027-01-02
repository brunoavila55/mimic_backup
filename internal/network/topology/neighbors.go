package topology

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"mimic/internal/network/audit"
	"mimic/internal/network/store"
)

// Sighting is a device heard on a port of another one.
type Sighting struct{ Port, Identity, Address, RemotePort string }

// Seen is what a reading of neighbors changed.
type Seen struct {
	Confirmed int      `json:"confirmed"` // both ends saw each other
	Suggested int      `json:"suggested"` // only this end saw, so a person decides
	Known     int      `json:"known"`     // already on the list, now with a new date
	Unknown   []string `json:"unknown"`   // not registered in Mimic
	Shared    []string `json:"shared"`    // ports with many neighbors: there is a switch on the way
}

var physicalPort = regexp.MustCompile(`(?i)ether|sfp|combo|wlan|wifi|fiber`)

// See compares the neighbors of a device with the registered ones. A link that both ends
// saw is confirmed. What a person rejected stays rejected.
func (s *Service) See(ctx context.Context, act audit.Actor, device int64, list []Sighting) (Seen, error) {
	seen := Seen{Unknown: []string{}, Shared: []string{}}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		devices, err := q.ListDevicesForNeighbors(ctx)
		if err != nil {
			return fmt.Errorf("list devices: %w", err)
		}
		own := ""
		for _, d := range devices {
			if d.ID == device {
				own = d.Name
			}
		}
		if own == "" {
			return ErrDeviceNotFound
		}
		links, err := q.LinksOfDevice(ctx, device)
		if err != nil {
			return fmt.Errorf("list links: %w", err)
		}
		for _, n := range direct(device, list, devices, &seen) {
			if err := s.seeOne(ctx, q, device, own, n, &links, &seen); err != nil {
				return err
			}
		}
		return audit.Log(ctx, q, act, "vizinhos_lidos", own, map[string]any{"confirmadas": seen.Confirmed, "sugeridas": seen.Suggested})
	})
	return seen, err
}

type direction struct {
	Sighting
	device int64
}

// direct keeps the neighbors that are registered and alone on their port.
func direct(own int64, list []Sighting, devices []store.ListDevicesForNeighborsRow, seen *Seen) []direction {
	byName, byAddress := map[string]int64{}, map[string]int64{}
	put := func(m map[string]int64, key string, id int64) {
		if key = strings.ToLower(strings.TrimSpace(key)); key == "" {
			return
		}
		if other, ok := m[key]; ok && other != id {
			id = 0 // two devices with this name: nobody knows which one it is
		}
		m[key] = id
	}
	for _, d := range devices {
		put(byName, d.Name, d.ID)
		put(byName, d.Hostname, d.ID)
		put(byName, d.NodeName, d.ID)
		put(byAddress, d.Address, d.ID)
	}

	who := func(n Sighting) string { return strings.ToLower(n.Identity + "|" + n.Address) }
	if slices.ContainsFunc(list, func(n Sighting) bool { return n.Identity != "" }) {
		who = func(n Sighting) string {
			if n.Identity != "" {
				return strings.ToLower(n.Identity) // the same one may be heard by IPv4 and by IPv6
			}
			return n.Address
		}
	}
	onPort := map[string][]string{}
	for _, n := range list {
		if !slices.Contains(onPort[n.Port], who(n)) {
			onPort[n.Port] = append(onPort[n.Port], who(n))
		}
	}

	var all []direction
	physical := map[int64]bool{}
	for _, n := range list {
		if len(onPort[n.Port]) > 1 {
			if !slices.Contains(seen.Shared, n.Port) {
				seen.Shared = append(seen.Shared, n.Port)
			}
			continue
		}
		id := byName[strings.ToLower(n.Identity)]
		if id == 0 {
			id = byAddress[strings.ToLower(n.Address)]
		}
		if id == 0 {
			if name := cmpOr(n.Identity, n.Address); !slices.Contains(seen.Unknown, name) {
				seen.Unknown = append(seen.Unknown, name)
			}
			continue
		}
		if id == own || slices.ContainsFunc(all, func(d direction) bool { return d.device == id && d.Port == n.Port }) {
			continue
		}
		all = append(all, direction{n, id})
		physical[id] = physical[id] || physicalPort.MatchString(n.Port)
	}
	// The same cable is also heard on its VLANs and bridges.
	return slices.DeleteFunc(all, func(d direction) bool { return physical[d.device] && !physicalPort.MatchString(d.Port) })
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (s *Service) seeOne(ctx context.Context, q *store.Queries, device int64, own string, n direction, links *[]store.Link, seen *Seen) error {
	a, b, portA, portB := canonicalPair(device, n.device, n.Port, n.RemotePort)
	best, score := -1, -1
	for i, l := range *links {
		if l.DeviceAID != a || l.DeviceBID != b {
			continue
		}
		points := 0
		for _, p := range [][2]string{{l.InterfaceA, portA}, {l.InterfaceB, portB}} {
			switch {
			case p[0] == p[1] && p[0] != "":
				points += 4
			case p[0] != "" && p[1] != "":
				points = -100 // another cable between the same two
			}
		}
		if l.Status == "confirmada" {
			points++
		}
		if points > score {
			best, score = i, points
		}
	}
	isNew := best < 0
	if isNew {
		l, err := q.InsertLink(ctx, store.InsertLinkParams{DeviceAID: a, InterfaceA: portA, DeviceBID: b, InterfaceB: portB,
			Kind: "outro", Role: "principal", Origin: "deduzida", Status: "sugerida",
			Reason: fmt.Sprintf("%s enxerga este vizinho na porta %s", own, n.Port)})
		if err != nil {
			return fmt.Errorf("insert link: %w", err)
		}
		*links = append(*links, l)
		best = len(*links) - 1
	}
	l := &(*links)[best]
	if l.Status == "rejeitada" {
		return nil
	}
	if l.InterfaceA == "" && portA != "" || l.InterfaceB == "" && portB != "" {
		if err := q.FillLinkPorts(ctx, store.FillLinkPortsParams{ID: l.ID, InterfaceA: portA, InterfaceB: portB}); err != nil {
			return fmt.Errorf("fill ports: %w", err)
		}
		l.InterfaceA, l.InterfaceB = cmpOr(l.InterfaceA, portA), cmpOr(l.InterfaceB, portB)
	}
	ends, err := q.SeeLink(ctx, store.SeeLinkParams{LinkID: l.ID, DeviceID: device})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("store sighting: %w", err)
	}
	switch {
	case l.Status == "sugerida" && ends == 2:
		if *l, err = q.SetLinkStatus(ctx, store.SetLinkStatusParams{ID: l.ID, Status: "confirmada"}); err != nil {
			return fmt.Errorf("confirm link: %w", err)
		}
		seen.Confirmed++
		return syncPairHops(ctx, q, a, b)
	case isNew:
		seen.Suggested++
	default:
		seen.Known++
	}
	return nil
}
