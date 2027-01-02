package metrics

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"mimic/internal/network/store"
)

const (
	every     = time.Minute
	again     = 10 * time.Second // after the first reading, because traffic needs two
	identify  = 10 * time.Minute
	slow      = 5 // rounds between readings of sensors in devices with many boards
	together  = 30
	patience  = 50 * time.Second // for one device
	maxValues = 500
)

// Service reads the chosen devices every minute and keeps the history.
type Service struct {
	db     *pgxpool.Pool
	q      *store.Queries
	reader Reader
	zabbix Zabbix
	log    *slog.Logger
	now    func() time.Time

	mu     sync.Mutex
	states map[int64]*state
	wg     sync.WaitGroup
	slots  chan struct{}
}

type state struct {
	busy     bool
	changed  time.Time // of the settings that gave the rest
	identity *Identity
	known    time.Time // when the identity was read
	last     *Reading
	items    []chosen // the ones of Zabbix to read
	about    string
	rounds   int
}

// New creates a Service.
func New(db *pgxpool.Pool, reader Reader, zabbix Zabbix, log *slog.Logger) *Service {
	return &Service{db: db, q: store.New(db), reader: reader, zabbix: zabbix, log: log, now: time.Now, states: map[int64]*state{}, slots: make(chan struct{}, together)}
}

// Run reads until ctx ends.
func (s *Service) Run(ctx context.Context) {
	defer s.wg.Wait()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if err := errors.Join(s.upkeep(ctx), s.round(ctx)); err != nil && ctx.Err() == nil {
			s.log.Error("metrics", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// round starts the reading of every device that is not being read.
func (s *Service) round(ctx context.Context) error {
	targets, err := s.q.MetricTargets(ctx, 0)
	if err != nil {
		return fmt.Errorf("list devices: %w", err)
	}
	on := make(map[int64]bool, len(targets))
	for _, t := range targets {
		on[t.DeviceID] = true
		s.start(ctx, t)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, st := range s.states {
		if !on[id] && !st.busy {
			delete(s.states, id)
		}
	}
	return nil
}

func (s *Service) start(ctx context.Context, t store.MetricTargetsRow) {
	st := s.enter(t)
	if st == nil {
		return
	}
	s.wg.Go(func() {
		defer s.leave(st)
		select {
		case s.slots <- struct{}{}:
			defer func() { <-s.slots }()
		case <-ctx.Done():
			return
		}
		first := st.last == nil
		err := s.visit(ctx, t, st)
		if err == nil && first && t.ZabbixID == nil {
			select {
			case <-time.After(again):
				err = s.visit(ctx, t, st)
			case <-ctx.Done():
			}
		}
		if err != nil && ctx.Err() == nil {
			s.log.Error("save metrics", "device", t.DeviceID, "error", err)
		}
	})
}

// enter returns nil when the device is being read.
func (s *Service) enter(t store.MetricTargetsRow) *state {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.states[t.DeviceID]
	if st == nil {
		st = &state{}
		s.states[t.DeviceID] = st
	}
	if st.busy {
		return nil
	}
	if !st.changed.Equal(t.ChangedAt) {
		*st = state{changed: t.ChangedAt}
	}
	st.busy = true
	return st
}

func (s *Service) leave(st *state) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st.busy = false
}

// Start reads a device now, so who just turned it on does not wait for the next round.
// ctx must outlive the request of the person.
func (s *Service) Start(ctx context.Context, devices []int64) error {
	for _, id := range devices {
		rows, err := s.q.MetricTargets(ctx, id)
		if err != nil {
			return err
		}
		for _, t := range rows {
			s.start(ctx, t)
		}
	}
	return nil
}

// visit reads one device and saves the result. Only an error of Mimic comes back: what the device
// did wrong is saved for people to see.
func (s *Service) visit(ctx context.Context, t store.MetricTargetsRow, st *state) error {
	deadline, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	var reading *Reading
	var err error
	if t.ZabbixID != nil {
		err = s.visitZabbix(deadline, t, st)
	} else {
		reading, err = s.read(deadline, t, st)
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		st.identity, st.items = nil, nil // it may be another device at the same address
		problem := Explain(err)
		if problem == nil {
			problem = errOther
			if t.ZabbixID != nil {
				problem = errZabbix
			}
			if errors.Is(err, context.DeadlineExceeded) && t.ZabbixID == nil {
				problem = ErrNoAnswer
			}
			s.log.Warn("read metrics", "device", t.DeviceID, "error", err)
		}
		return s.q.SaveProblem(ctx, store.SaveProblemParams{DeviceID: t.DeviceID, Problem: problem.Error()})
	}
	if reading == nil {
		return nil
	}
	rates := flows(st.last, reading)
	st.last = reading
	return s.save(ctx, t.DeviceID, reading, rates)
}

func (s *Service) read(ctx context.Context, t store.MetricTargetsRow, st *state) (*Reading, error) {
	to, err := target(t)
	if err != nil {
		return nil, err
	}
	now := s.now()
	if st.identity == nil || now.Sub(st.known) >= identify {
		id, err := s.reader.Identify(ctx, to)
		if err != nil {
			return nil, err
		}
		st.identity, st.known = id, now
		if err := s.q.SaveIdentity(ctx, store.SaveIdentityParams{DeviceID: t.DeviceID, Brand: id.Brand, About: clean(id.About, 300), OnlyV1: id.OnlyV1}); err != nil {
			return nil, err
		}
	}
	to.OnlyV1 = st.identity.OnlyV1
	sensors := len(st.identity.Parts) == 0 || st.rounds%slow == 0
	st.rounds++
	r, err := s.reader.Read(ctx, to, st.identity, sensors)
	if err != nil {
		return nil, err
	}
	if st.last != nil && r.Uptime < st.last.Uptime {
		st.known = time.Time{} // it restarted: the ports may have other numbers
	}
	r.At = r.At.Truncate(time.Microsecond) // as the database keeps it
	return r, nil
}

func (s *Service) save(ctx context.Context, device int64, r *Reading, rates map[string]flow) error {
	ports := store.SavePortsParams{Device: device, At: r.At}
	values := store.SaveValuesParams{Device: device, At: r.At}
	seen := map[[2]string]bool{}
	add := func(kind, instance string, v float64) {
		key := [2]string{kind, instance}
		if good(v) && !seen[key] {
			seen[key] = true
			values.Kinds, values.Instances, values.Amounts = append(values.Kinds, kind), append(values.Instances, instance), append(values.Amounts, float32(v))
		}
	}
	names := map[string]bool{}
	for _, p := range r.Ports {
		name := clean(p.Name, 100)
		if name == "" || names[name] {
			continue
		}
		names[name] = true
		f, known := rates[p.Name]
		if !known {
			f = flow{in: -1, out: -1}
		}
		if p.Up && f.in >= 0 {
			add(In, name, f.in)
		}
		if p.Up && f.out >= 0 {
			add(Out, name, f.out)
		}
		if known {
			add(Errors, name, f.errors)
		}
		ports.Names, ports.Positions = append(ports.Names, name), append(ports.Positions, int32(p.Index)) //nolint:gosec // ifIndex has 31 bits
		ports.Aliases, ports.Speeds, ports.Ups = append(ports.Aliases, clean(p.Alias, 200)), append(ports.Speeds, p.SpeedMbps), append(ports.Ups, p.Up)
		ports.Inputs, ports.Outputs = append(ports.Inputs, float32(f.in)), append(ports.Outputs, float32(f.out))
	}
	for i, v := range r.Values {
		if i == maxValues {
			break
		}
		add(v.Kind, clean(v.Instance, 100), v.Value)
	}
	uptime := int64(r.Uptime.Seconds())
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		n, err := q.SaveReading(ctx, store.SaveReadingParams{Device: device, At: &r.At, UptimeS: &uptime})
		if err != nil || n == 0 {
			return err
		}
		if err := q.SavePorts(ctx, ports); err != nil {
			return fmt.Errorf("save ports: %w", err)
		}
		if err := q.DropOldPorts(ctx, store.DropOldPortsParams{DeviceID: device, ReadAt: r.At}); err != nil {
			return fmt.Errorf("drop old ports: %w", err)
		}
		if err := q.SaveValues(ctx, values); err != nil {
			return fmt.Errorf("save values: %w", err)
		}
		return nil
	})
}

// upkeep creates the next parts of the tables, drops the old ones and sums up what is complete.
func (s *Service) upkeep(ctx context.Context) error {
	now := s.now()
	if err := s.q.PrepareSamples(ctx, now); err != nil {
		return fmt.Errorf("prepare tables: %w", err)
	}
	done, err := s.q.SamplesProgress(ctx, now)
	if err != nil {
		return fmt.Errorf("read progress: %w", err)
	}
	five := now.Add(-2 * time.Minute).UTC().Truncate(5 * time.Minute) // a reading may take a while to arrive
	hour := five.Truncate(time.Hour)
	if !five.After(done.FiveMinutes) {
		return nil
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.SumFiveMinutes(ctx, store.SumFiveMinutesParams{Since: done.FiveMinutes, Until: five}); err != nil {
			return fmt.Errorf("sum minutes: %w", err)
		}
		next := done.Hour
		if hour.After(next) {
			if err := q.SumHours(ctx, store.SumHoursParams{Since: next, Until: hour}); err != nil {
				return fmt.Errorf("sum hours: %w", err)
			}
			next = hour
		}
		return q.SaveSamplesProgress(ctx, store.SaveSamplesProgressParams{FiveMinutes: five, Hour: next})
	})
}

// clean makes a text from a device safe to store.
func clean(v string, most int) string {
	v = strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(v, "?"))
	v = strings.Join(strings.Fields(v), " ")
	if r := []rune(v); len(r) > most {
		v = string(r[:most])
	}
	return v
}
