package monitor

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"mimic/internal/network/store"
)

const (
	every  = 10 * time.Second
	losses = 3                // in a row, before a device is considered down
	settle = 20 * time.Second // as the origin, before telling people: what is above may be falling too
	// Stale is when the last answer stops saying how the device is now.
	Stale = time.Minute
)

// Host is what Mimic lends: this package does not touch the network or the alert rules by itself.
type Host struct {
	// Ping returns how long each address took. Addresses that did not answer are missing.
	Ping func(ctx context.Context, addrs []netip.Addr) (map[netip.Addr]time.Duration, error)
	// Alert tells people. node is nil for a device without SSH backup.
	Alert func(ctx context.Context, node *int64, text string) error
}

// Monitor pings the chosen devices.
type Monitor struct {
	q      *store.Queries
	host   Host
	log    *slog.Logger
	now    func() time.Time
	misses map[int64]int
	first  map[int64]time.Time // first loss of a row of losses
	origin map[int64]time.Time // since when a device is the origin of an outage

	mu      sync.Mutex
	problem error
}

// New creates a Monitor.
func New(db *pgxpool.Pool, host Host, log *slog.Logger) *Monitor {
	return &Monitor{q: store.New(db), host: host, log: log, now: time.Now, misses: map[int64]int{}, first: map[int64]time.Time{}, origin: map[int64]time.Time{}}
}

// Problem is why pings cannot be sent, or nil.
func (m *Monitor) Problem() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.problem
}

// Run pings until ctx ends.
func (m *Monitor) Run(ctx context.Context) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		err := m.Once(ctx)
		m.mu.Lock()
		if err != nil && ctx.Err() == nil && (m.problem == nil || m.problem.Error() != err.Error()) { // once, not at every round
			m.log.Error("ping", "error", err)
		}
		m.problem = err
		m.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Once pings every chosen device one time and tells people about new outages.
func (m *Monitor) Once(ctx context.Context) error {
	targets, err := m.q.PingTargets(ctx)
	if err != nil {
		return fmt.Errorf("list devices: %w", err)
	}
	m.forget(targets)
	if len(targets) == 0 {
		return nil
	}
	addrs := resolve(ctx, targets)
	list := make([]netip.Addr, 0, len(addrs))
	for _, a := range addrs {
		list = append(list, a)
	}
	answers, err := m.host.Ping(ctx, list)
	if err != nil {
		return err // nobody fell: it was Mimic that could not ask
	}

	now := m.now()
	var save store.SavePingsParams
	for i := range targets {
		t := &targets[i]
		addr, known := addrs[t.ID]
		if !known {
			continue // a name that cannot be found says nothing about the device
		}
		state, since, latency := t.State, now, float32(-1)
		if took, ok := answers[addr]; ok {
			delete(m.misses, t.ID)
			delete(m.first, t.ID)
			state, latency = Up, float32(took.Seconds()*1000)
		} else {
			if m.misses[t.ID]++; m.misses[t.ID] == 1 {
				m.first[t.ID] = now
			}
			if m.misses[t.ID] >= losses {
				state, since = Down, m.first[t.ID]
			}
		}
		if state == "" {
			continue // new, and still without an answer
		}
		if state == t.State && t.Since != nil {
			since = *t.Since
		}
		t.State, t.Since = state, &since
		save.Ids, save.States = append(save.Ids, t.ID), append(save.States, state)
		save.Latencies, save.Sinces = append(save.Latencies, latency), append(save.Sinces, since)
	}
	if err := m.q.SavePings(ctx, save); err != nil {
		return fmt.Errorf("save: %w", err)
	}
	return m.alert(ctx, targets, now)
}

// forget drops what is known about devices that are no longer measured.
func (m *Monitor) forget(targets []store.PingTargetsRow) {
	on := make(map[int64]bool, len(targets))
	for _, t := range targets {
		on[t.ID] = true
	}
	for id := range m.misses {
		if !on[id] {
			delete(m.misses, id)
			delete(m.first, id)
		}
	}
	for id := range m.origin {
		if !on[id] {
			delete(m.origin, id)
		}
	}
}

func resolve(ctx context.Context, targets []store.PingTargetsRow) map[int64]netip.Addr {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, 20)
	found := make(map[int64]netip.Addr, len(targets))
	for _, t := range targets {
		if a, err := netip.ParseAddr(strings.TrimSpace(t.Address)); err == nil {
			mu.Lock()
			found[t.ID] = a.Unmap()
			mu.Unlock()
			continue
		}
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			list, err := net.DefaultResolver.LookupNetIP(ctx, "ip", strings.TrimSpace(t.Address))
			if err != nil || len(list) == 0 {
				return
			}
			best := list[0]
			if i := slices.IndexFunc(list, func(a netip.Addr) bool { return a.Unmap().Is4() }); i >= 0 {
				best = list[i]
			}
			mu.Lock()
			found[t.ID] = best.Unmap()
			mu.Unlock()
		})
	}
	wg.Wait()
	return found
}

// alert sends one message for each outage, at its origin. Devices behind it are only mentioned.
func (m *Monitor) alert(ctx context.Context, targets []store.PingTargetsRow, now time.Time) error {
	if !slices.ContainsFunc(targets, func(t store.PingTargetsRow) bool { return t.State == Down || t.Alerted }) {
		clear(m.origin)
		return nil
	}
	behind, affected, err := m.outages(ctx, targets)
	if err != nil {
		return err
	}
	for _, t := range targets {
		if t.State != Down || affected[t.ID] {
			delete(m.origin, t.ID)
		} else if _, ok := m.origin[t.ID]; !ok {
			m.origin[t.ID] = now
		}
		text, told := "", false
		switch since, origin := m.origin[t.ID]; {
		case t.State == Up && t.Alerted:
			text = fmt.Sprintf("*Equipamento voltou*\n\n*Equipamento:* %s\n*IP:* %s", t.Name, t.Address)
		case origin && !t.Alerted && !t.Snoozed && now.Sub(since) >= settle:
			text, told = fmt.Sprintf("*Equipamento caiu*\n\n*Equipamento:* %s\n*IP:* %s\n*Sem resposta desde:* %s", t.Name, t.Address, t.Since.Local().Format("02/01 15:04")), true
			if names := behind[t.ID]; len(names) > 0 {
				text += "\n*Também fora do ar:* " + strings.Join(names, ", ")
			}
		default:
			continue
		}
		if err := m.q.SetAlerted(ctx, store.SetAlertedParams{DeviceID: t.ID, Alerted: told}); err != nil {
			return fmt.Errorf("mark as told: %w", err)
		}
		if t.Snoozed {
			continue
		}
		if err := m.host.Alert(ctx, t.NodeID, text); err != nil {
			return fmt.Errorf("alert: %w", err)
		}
	}
	return nil
}

// outages looks at every map. behind has the names that each origin takes down with it. A device
// that suffers the outage of another one in any map is affected.
func (m *Monitor) outages(ctx context.Context, targets []store.PingTargetsRow) (behind map[int64][]string, affected map[int64]bool, err error) {
	rows, err := m.q.AllMapNodes(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("read maps: %w", err)
	}
	drawn, err := m.q.AllMapLines(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("read lines: %w", err)
	}
	states, names := map[int64]string{}, map[int64]string{}
	for _, t := range targets {
		states[t.ID], names[t.ID] = t.State, t.Name
	}
	nodes, lines := map[int64][]Node{}, map[int64][][2]int64{}
	for _, r := range rows {
		state := states[r.DeviceID]
		if state == "" {
			state = Unknown
		}
		nodes[r.MapID] = append(nodes[r.MapID], Node{ID: r.DeviceID, Y: r.Y, Root: r.Root, State: state})
	}
	for _, l := range drawn {
		lines[l.MapID] = append(lines[l.MapID], [2]int64{l.DeviceAID, l.DeviceBID})
	}
	behind, affected = map[int64][]string{}, map[int64]bool{}
	for id, list := range nodes {
		places := Places(list, lines[id])
		for device, place := range places {
			if place == Affected {
				affected[device] = true
			}
			if place != Down {
				continue
			}
			for _, other := range Behind(device, places, lines[id]) {
				if name := names[other]; name != "" && !slices.Contains(behind[device], name) {
					behind[device] = append(behind[device], name)
				}
			}
			slices.Sort(behind[device])
		}
	}
	return behind, affected, nil
}
