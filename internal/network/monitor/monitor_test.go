package monitor

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"strings"
	"testing"
	"time"

	"mimic/internal/network/testdb"
)

func TestOneAlertForEachOutage(t *testing.T) {
	db := testdb.New(t)
	exec := func(sql string) {
		t.Helper()
		if _, err := db.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO public.nodes(id,name,ip) VALUES (7,'top','192.0.2.1');
		INSERT INTO devices(name,node_id,ping,ping_address) VALUES ('top',7,true,''),('below',NULL,true,'192.0.2.2'),('off',NULL,false,'192.0.2.3');
		INSERT INTO links(device_a_id,device_b_id,origin,status) VALUES (1,2,'usuario','confirmada');
		INSERT INTO drawn_maps(name) VALUES ('a');
		INSERT INTO map_nodes(map_id,device_id,x,y) VALUES (1,1,5,1),(1,2,5,4); INSERT INTO map_lines VALUES (1,1)`)
	alive := map[string]bool{"192.0.2.1": true, "192.0.2.2": true}
	var denied error
	var sent []string
	clock := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	m := New(db, Host{
		Ping: func(_ context.Context, addrs []netip.Addr) (map[netip.Addr]time.Duration, error) {
			got := map[netip.Addr]time.Duration{}
			for _, a := range addrs {
				if a.String() == "192.0.2.3" {
					t.Error("pinged a device that is off")
				}
				if alive[a.String()] {
					got[a] = 1500 * time.Microsecond
				}
			}
			return got, denied
		},
		Alert: func(_ context.Context, node *int64, text string) error {
			if strings.Contains(text, "top") != (node != nil && *node == 7) {
				t.Errorf("wrong node %v: %s", node, text)
			}
			sent = append(sent, text)
			return nil
		},
	}, slog.New(slog.DiscardHandler))
	m.now = func() time.Time { return clock }
	rounds := func(n int) {
		t.Helper()
		for range n {
			if err := m.Once(t.Context()); err != nil && denied == nil {
				t.Fatal(err)
			}
			clock = clock.Add(every)
		}
	}
	state := func(id int) (s string) {
		t.Helper()
		if err := db.QueryRow(t.Context(), `SELECT state FROM device_ping WHERE device_id=$1`, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return
	}

	rounds(1)
	alive["192.0.2.1"] = false
	rounds(2)
	if state(1) != Up {
		t.Fatal("down after two losses")
	}
	alive["192.0.2.1"] = true
	rounds(1)
	clear(alive)
	rounds(3)
	if state(1) != Down || state(2) != Down || len(sent) != 0 {
		t.Fatalf("%s %s %v", state(1), state(2), sent)
	}
	rounds(6)
	if len(sent) != 1 || !strings.Contains(sent[0], "*Equipamento:* top") || !strings.Contains(sent[0], "*Também fora do ar:* below") {
		t.Fatalf("want one alert about the top: %q", sent)
	}

	// The top came back and the one below did not: now the outage is its own.
	alive["192.0.2.1"] = true
	rounds(5)
	if len(sent) != 3 || !strings.Contains(sent[1], "voltou") || !strings.Contains(sent[2], "*Equipamento:* below") {
		t.Fatalf("%q", sent)
	}

	// A machine that cannot send pings does not take anyone down.
	alive["192.0.2.2"] = true
	rounds(1)
	denied = errors.New("denied")
	clear(alive)
	rounds(5)
	if state(1) != Up || len(sent) != 4 {
		t.Fatalf("%s %q", state(1), sent)
	}

	// During maintenance nobody is told.
	denied = nil
	exec(`UPDATE public.nodes SET alert_snooze_until = now() + interval '1 hour'`)
	alive["192.0.2.2"] = true
	rounds(8)
	if state(1) != Down || len(sent) != 4 {
		t.Fatalf("%s %q", state(1), sent)
	}
}
