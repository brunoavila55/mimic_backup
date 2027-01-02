//nolint:misspell // Portuguese fixtures.
package diagnostics

import (
	"context"
	"strings"
	"testing"
	"time"

	"mimic/internal/network/backup"
	"mimic/internal/network/testdb"
)

func TestParseLogDates(t *testing.T) {
	clock := deviceClock("   time: 00:00:05\r\n   date: 2027-01-01\r\n   time-zone-name: America/Sao_Paulo\r\n   gmt-offset: -03:00\r\n", time.Now())
	if got := clock.Format(time.RFC3339); got != "2027-01-01T00:00:05-03:00" {
		t.Fatal(got)
	}
	if got := deviceClock("time: 10:00:00\ndate: dec/31/2026\ngmt-offset: +00:00", time.Now()).UTC().Format(time.RFC3339); got != "2026-12-31T10:00:00Z" {
		t.Fatal(got)
	}
	got := parseLog("ignored header\n2026-12-29 10:00:00 system,info a\n12-30 10:00:00 system,info b\ndec/31 10:00:00 system,info c\njan/01/2027 00:00:01 system,info d\n 23:59:59 system,info e\n 00:00:02 script,info f\n   more\n", clock)
	want := []string{"2026-12-29T10:00:00 a", "2026-12-30T10:00:00 b", "2026-12-31T10:00:00 c", "2027-01-01T00:00:01 d", "2026-12-31T23:59:59 e", "2027-01-01T00:00:02 f more"}
	if len(got) != len(want) {
		t.Fatalf("%d entries: %v", len(got), got)
	}
	for i, e := range got {
		if s := e.at.Format("2006-01-02T15:04:05 ") + e.message; s != want[i] {
			t.Errorf("got %q, want %q", s, want[i])
		}
	}
}

func TestRunMasksAndFilters(t *testing.T) {
	db := testdb.New(t)
	key := []byte(strings.Repeat("k", 32))
	var asked []string
	s := New(backup.New(db, key, key, 1<<20), Device{Collect: func(_ context.Context, _ int64, kinds []string, _, _ string) ([]Result, error) {
		asked = kinds
		return []Result{
			{Kind: "log", Text: `10:00:00 ospf,error neighbor down
11:00:00 system,error,critical login failure for user Segr3do!A from 192.0.2.9 via ssh
11:00:01 script,info password=Segr3do!B
11:00:02 script,info password=Segr3
 do!C
11:00:03 interface,info ether1 link down
`},
			{Kind: "relogio", Text: "time: 12:00:00\ndate: 2026-12-31\ngmt-offset: -03:00"},
			{Kind: "interfaces", Text: " 0 R ;;; uplink senha Segr3do!D outra\r\n     name=\"ether1\" mtu=1500\r\n"},
			{Kind: "bgp", Error: "recusado"}}, nil
	}})
	run := func(in Request) []Answer {
		t.Helper()
		in.Kinds = []string{"log", "interfaces", "bgp"}
		out, err := s.Run(t.Context(), 7, in)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	out := run(Request{})
	if strings.Join(asked, " ") != "log relogio interfaces bgp" || len(out) != 3 {
		t.Fatal(asked, out)
	}
	all := strings.Join(append(out[0].Lines, out[1].Lines...), "\n")
	if len(out[0].Lines) != 5 || !strings.Contains(all, "2026-12-31T11:00:03-03:00 interface,info ether1 link down") ||
		!strings.Contains(all, "192.0.2.9") || !strings.Contains(all, "mtu=1500") || out[2].Error != "recusado" {
		t.Errorf("%v", out)
	}
	for _, leaked := range []string{"Segr3", "do!", "outra"} {
		if strings.Contains(all, leaked) {
			t.Errorf("%q leaked:\n%s", leaked, all)
		}
	}
	since := time.Date(2026, 12, 31, 14, 0, 2, 0, time.UTC)
	for name, in := range map[string]Request{"text": {Text: "LINK"}, "topic": {Topic: "ospf"}, "until": {Until: new(since.Add(-time.Hour))}} {
		if n := len(run(in)[0].Lines); n != 1 {
			t.Error(name, n)
		}
	}
	if n := len(run(Request{Since: &since})[0].Lines); n != 2 {
		t.Error("since", n)
	}
	if n := len(run(Request{Text: "Segr3do"})[0].Lines); n != 0 {
		t.Error("the search reveals a masked value")
	}
}
