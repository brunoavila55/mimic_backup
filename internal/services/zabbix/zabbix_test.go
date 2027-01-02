package zabbix

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"mimic/internal/network/metrics"
	"mimic/internal/services/zabbix/zabbixtest"
)

func start(t *testing.T, h http.Handler) metrics.ZabbixServer {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return metrics.ZabbixServer{URL: s.URL + "/zabbix/api_jsonrpc.php", Token: "certo"}
}

func TestEachVersion(t *testing.T) {
	now := time.Now().Unix()
	for _, v := range []string{"6.0.33", "6.4.20", "7.0.9", "7.4.1", "8.0.0"} {
		for _, drop := range []bool{false, true} {
			if drop && v != "7.0.9" {
				continue
			}
			z := &zabbixtest.Server{Version: v, Token: "certo", DropHeader: drop, Hosts: []zabbixtest.Host{{ID: "10", Host: "ne40", Name: "NE40 Centro", IP: "192.0.2.1", Items: []zabbixtest.Item{
				{ID: "5", Name: "Interface GE0/0/1(Saída): Bits received", Key: "net.if.in[ifHCInOctets.3]", Units: "bps", Type: "3", Value: "42", Clock: now, Tags: map[string]string{"interface": "GE0/0/1"},
					History: func(int64) [][2]float64 { return [][2]float64{{1000, 1}, {1060, 3}} },
					Trends:  func(int64) [][4]float64 { return [][4]float64{{7200, 1, 2, 3}, {3600, 4, 5, 6}} }},
				{ID: "6", Name: "SNMP walk", Key: "net.if.walk", Type: "4", Value: "long"},
			}}}}
			s := start(t, z)
			c := New()
			if got, err := c.Check(t.Context(), s); err != nil || got != v {
				t.Fatal(v, got, err)
			}
			hosts, err := c.Hosts(t.Context(), s, "centro", 10)
			if err != nil || len(hosts) != 1 || hosts[0].ID != "10" || hosts[0].IPs[0] != "192.0.2.1" {
				t.Error(v, hosts, err)
			}
			all, err := c.Items(t.Context(), s, "10", "", 10)
			if err != nil || len(all) != 1 || all[0].Tags["interface"] != "GE0/0/1" || all[0].Value != "42" || all[0].At.Unix() != now {
				t.Error(v, all, err)
			}
			if last, err := c.Last(t.Context(), s, []string{"5"}); err != nil || len(last) != 1 || last[0].Host != "10" {
				t.Error(v, last, err)
			}
			h, whole, err := c.History(t.Context(), s, []string{"5"}, 3, time.Unix(0, 0))
			if err != nil || !whole || len(h["5"]) != 2 || h["5"][1].Mean != 3 {
				t.Error(v, h, whole, err)
			}
			tr, err := c.Trends(t.Context(), s, []string{"5"}, time.Unix(0, 0))
			if err != nil || len(tr["5"]) != 2 || tr["5"][0].At.Unix() != 3600 || tr["5"][0].High != 6 {
				t.Error(v, tr, err)
			}
			for _, m := range z.Calls {
				if !slices.Contains([]string{"apiinfo.version", "host.get", "item.get", "history.get", "trend.get"}, m) {
					t.Error("called", m)
				}
			}
		}
	}
}

func TestProblems(t *testing.T) {
	good := func() *zabbixtest.Server { return &zabbixtest.Server{Version: "7.0.1", Token: "certo"} }
	old, other, role := good(), good(), good()
	old.Version, other.Token, role.NoAPI = "5.0.1", "outro", true
	moved := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://192.0.2.9/api_jsonrpc.php", http.StatusMovedPermanently)
	})
	page := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) })
	for name, c := range map[string]struct {
		h    http.Handler
		want error
	}{
		"version": {old, metrics.ErrZabbixVersion}, "token": {other, metrics.ErrZabbixToken}, "role": {role, metrics.ErrZabbixRole},
		"redirect": {moved, metrics.ErrZabbixAddress}, "page": {page, metrics.ErrZabbixAddress},
	} {
		if _, err := New().Check(t.Context(), start(t, c.h)); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := New().Check(t.Context(), metrics.ZabbixServer{URL: "http://127.0.0.1:1/api_jsonrpc.php"}); !errors.Is(err, metrics.ErrZabbixSilent) {
		t.Error(err)
	}
	s := httptest.NewTLSServer(good())
	t.Cleanup(s.Close)
	z := metrics.ZabbixServer{URL: s.URL + "/api_jsonrpc.php", Token: "certo"}
	if _, err := New().Check(t.Context(), z); !errors.Is(err, metrics.ErrZabbixCertificate) {
		t.Error(err)
	}
	z.AnyCertificate = true
	if _, err := New().Check(t.Context(), z); err != nil {
		t.Error(err)
	}
}
