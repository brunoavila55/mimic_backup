package metrics

import (
	"context"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"mimic/internal/network/store"
	"mimic/internal/network/testdb"
)

func TestFlows(t *testing.T) {
	at := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	read := func(seconds int, up time.Duration, p Port) *Reading {
		p.Name = "a"
		return &Reading{At: at.Add(time.Duration(seconds) * time.Second), Uptime: up, Ports: []Port{p}}
	}
	for name, c := range map[string]struct {
		before, now *Reading
		want        flow
		missing     bool
	}{
		"grows":     {read(0, 1, Port{Wide: true, In: 100, Out: 50, Errors: 1}), read(60, 2, Port{Wide: true, In: 7600, Out: 50, Errors: 4}), flow{1000, 0, 3}, false},
		"reset":     {read(0, 1, Port{Wide: true, In: 100, Out: 50}), read(60, 2, Port{Wide: true, In: 10, Out: 800}), flow{-1, 100, 0}, false},
		"wraps":     {read(0, 1, Port{In: 1<<32 - 100}), read(60, 2, Port{In: 7400}), flow{1000, 0, 0}, false},
		"not a lap": {read(0, 1, Port{In: 2000, SpeedMbps: 100}), read(60, 2, Port{In: 100, SpeedMbps: 100}), flow{-1, 0, 0}, false},
		"restarted": {read(0, 100, Port{Wide: true}), read(60, 2, Port{Wide: true, In: 9}), flow{}, true},
		"first":     {nil, read(60, 2, Port{}), flow{}, true},
		"other":     {read(0, 1, Port{Index: 1}), read(60, 2, Port{Index: 2, In: 9}), flow{}, true},
	} {
		got, ok := flows(c.before, c.now)["a"]
		if got != c.want || ok == c.missing {
			t.Errorf("%s: %+v %v", name, got, ok)
		}
	}
}

type fake struct {
	identity Identity
	read     func() (*Reading, error)
	visits   int
}

func (f *fake) Identify(context.Context, Target) (*Identity, error) {
	f.visits++
	id := f.identity
	return &id, nil
}
func (f *fake) Read(context.Context, Target, *Identity, bool) (*Reading, error) { return f.read() }

func TestReadingsAndHistory(t *testing.T) {
	t.Setenv("SECRET_KEY", "0123456789abcdef0123456789abcdef")
	db := testdb.New(t)
	q := store.New(db)
	ctx := t.Context()
	sealed, err := Secrets{Community: "consulta"}.Seal()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO public.nodes(id,name,ip) VALUES (7,'a','192.0.2.1'); INSERT INTO devices(name,node_id) VALUES ('a',7),('b',NULL);`); err != nil {
		t.Fatal(err)
	}
	access, err := q.InsertSNMPAccess(ctx, store.InsertSNMPAccessParams{Name: "x", SecretsEncrypted: sealed})
	if err != nil {
		t.Fatal(err)
	}
	if err := q.SetMetrics(ctx, store.SetMetricsParams{DeviceID: 1, AccessID: &access, Port: 161}); err != nil {
		t.Fatal(err)
	}
	// Ends at the present, so the charts see it.
	end := time.Now().UTC().Truncate(time.Hour)
	clock := end.Add(-3 * time.Hour)
	n := uint64(0)
	up := time.Duration(0)
	device := &fake{identity: Identity{Brand: "mikrotik", About: "RouterOS\x00 x", Ports: []Port{{Index: 1, Name: "ether1"}}}}
	device.read = func() (*Reading, error) {
		n++
		up += time.Minute
		return &Reading{At: clock, Uptime: up,
			Ports:  []Port{{Index: 1, Name: "ether1", Alias: "Saída", Up: true, Wide: true, In: n * 7500, Out: n * 750}, {Index: 2, Name: "ether2", Wide: true}},
			Values: []Value{{CPU, "", float64(n % 10)}, {CPU, "", 99}}}, nil
	}
	s := New(db, device, nil, slog.New(slog.DiscardHandler))
	s.now = func() time.Time { return clock }
	visit := func() {
		t.Helper()
		rows, err := q.MetricTargets(ctx, 0)
		if err != nil || len(rows) != 1 || rows[0].Address != "192.0.2.1" {
			t.Fatal(rows, err)
		}
		st := s.enter(rows[0])
		if st == nil || s.enter(rows[0]) != nil {
			t.Fatal("read twice at the same time")
		}
		defer s.leave(st)
		if err := s.visit(ctx, rows[0], st); err != nil {
			t.Fatal(err)
		}
	}
	for clock.Before(end) {
		if err := s.upkeep(ctx); err != nil {
			t.Fatal(err)
		}
		visit()
		clock = clock.Add(time.Minute)
	}
	if device.visits != 18 { // every 10 minutes
		t.Errorf("identified %d times", device.visits)
	}
	ports, err := q.DevicePorts(ctx, 1)
	if err != nil || len(ports) != 2 || ports[0].Alias != "Saída" || *ports[0].InBps != 1000 || *ports[0].OutBps != 100 || ports[1].Up || ports[1].InID != nil {
		t.Fatalf("%+v %v", ports, err)
	}
	m, _ := q.GetMetrics(ctx, 1)
	if m.Brand != "mikrotik" || m.About != "RouterOS x" || m.Problem != "" || *m.UptimeS != 180*60 {
		t.Errorf("%+v", m)
	}
	id := *ports[0].InID
	for age, step := range map[time.Duration]int{2 * time.Hour: 60, 48 * time.Hour: 900, 100 * 24 * time.Hour: 3600} {
		h, _, err := (Charts{Q: q}).History(ctx, []int64{id}, time.Now().Add(-age), step)
		if err != nil || len(h[id]) == 0 || h[id][0].Mean != 1000 {
			t.Errorf("%v: %v %v", age, h, err)
		}
	}

	// A problem is told to people and does not erase what is known.
	device.read = func() (*Reading, error) { return nil, fmt.Errorf("%w: x", ErrNoAnswer) }
	visit()
	if m, _ := q.GetMetrics(ctx, 1); m.Problem != ErrNoAnswer.Error() || m.ReadAt == nil {
		t.Errorf("%+v", m)
	}

	// Old parts leave. The ones for now and next are there.
	if err := q.PrepareSamples(ctx, end.AddDate(0, 0, 30)); err != nil {
		t.Fatal(err)
	}
	var minute, five int
	if err := db.QueryRow(ctx, `SELECT (SELECT count(*) FROM pg_inherits WHERE inhparent='samples_minute'::regclass),(SELECT count(*) FROM samples_5min)`).Scan(&minute, &five); err != nil || minute != 2 || five == 0 {
		t.Error(minute, five, err)
	}
}
