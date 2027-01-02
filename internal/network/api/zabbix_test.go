package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mimic/internal/access"
	"mimic/internal/network/metrics"
	"mimic/internal/services/zabbix"
	"mimic/internal/services/zabbix/zabbixtest"
)

func TestZabbix(t *testing.T) {
	t.Setenv("SECRET_KEY", "0123456789abcdef0123456789abcdef")
	s := newTestServer(t)
	c := newClient(t, s)
	s.Zabbix = zabbix.New()
	reader := metrics.New(s.DB, nil, s.Zabbix, slog.New(slog.DiscardHandler))
	s.ReadMetrics = func(ids []int64) error { return reader.Start(t.Context(), ids) }
	if _, err := s.DB.Exec(t.Context(), `INSERT INTO public.nodes(id,name,ip) VALUES (71,'NE40','192.0.2.1'); INSERT INTO devices(name,node_id) VALUES ('NE40',71),('pop-sul',NULL),('sozinho',NULL)`); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	every3 := func(base float64) func(int64) [][2]float64 {
		return func(since int64) [][2]float64 {
			out := [][2]float64{}
			for at := since / 180 * 180; at <= now; at += 180 {
				if at >= since {
					out = append(out, [2]float64{float64(at), base})
				}
			}
			return out
		}
	}
	tags := map[string]string{"interface": "GE0/0/1", "description": "Saída"}
	items := []zabbixtest.Item{
		{ID: "1", Name: "x: Bits received", Key: "net.if.in[ifHCInOctets.1]", Units: "bps", Type: "3", Value: "3000000", Clock: now, Tags: tags, History: every3(3e6),
			Trends: func(int64) [][4]float64 { return [][4]float64{{float64(now/3600*3600 - 7200), 1, 2, 3}} }},
		{ID: "2", Name: "x: Bits sent", Key: "net.if.out[ifHCOutOctets.1]", Units: "bps", Type: "3", Value: "1000", Clock: now - 3600, Tags: tags},
		{ID: "3", Name: "x: Speed", Key: "net.if.speed[ifHighSpeed.1]", Units: "bps", Type: "3", Value: "10000000000", Clock: now - 3000, Tags: tags},
		{ID: "4", Name: "MPU 1: Temperature", Key: "t", Units: "°C", Type: "0", Value: "41.5", Clock: now - 1800},
		{ID: "5", Name: "System description", Key: "system.descr[sysDescr.0]", Type: "1", Value: "Huawei VRP", Clock: now - 1800},
		{ID: "6", Name: "BGP rotas", Key: "bgp", Type: "3", Value: "980000", Clock: now, History: every3(9e5)},
	}
	z := &zabbixtest.Server{Version: "6.0.30", Token: "Segr3do", Hosts: []zabbixtest.Host{
		{ID: "10", Host: "ne40", Name: "NE40 Centro", IP: "192.0.2.1", Items: items}, {ID: "11", Host: "POP-SUL", Name: "Sul", IP: "192.0.2.7"}, {ID: "12", Host: "vazio", Name: "vazio"},
	}}
	web := httptest.NewServer(z)
	defer web.Close()
	call := func(method, path, body string, want int) string {
		t.Helper()
		r := c.do(method, "/api/"+path, body)
		if r.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, r.Code, r.Body)
		}
		return r.Body.String()
	}

	for _, bad := range []string{`{"name":"x","url":"` + web.URL + `"}`, `{"name":"x","url":"ftp://a","token":"Segr3do"}`, `{"name":"","url":"` + web.URL + `","token":"Segr3do"}`} {
		call("POST", "zabbix", bad, http.StatusUnprocessableEntity)
	}
	if got := call("POST", "zabbix", `{"name":"x","url":"`+web.URL+`/zabbix/","token":"errado"}`, http.StatusBadGateway); !strings.Contains(got, "recusou o token") {
		t.Error(got)
	}
	if got := call("POST", "zabbix", `{"name":"Huawei","url":"`+web.URL+`/zabbix/index.php","token":"Segr3do"}`, http.StatusCreated); !strings.Contains(got, `"version":"6.0.30"`) {
		t.Error(got)
	}
	call("PUT", "zabbix/1", `{"name":"Zabbix Huawei","url":"`+web.URL+`/zabbix"}`, http.StatusOK)
	// The stored token never goes to another address.
	call("PUT", "zabbix/1", `{"name":"x","url":"http://192.0.2.66"}`, http.StatusUnprocessableEntity)
	if list := call("GET", "zabbix", "", http.StatusOK); strings.Contains(list, "Segr3do") || strings.Contains(list, "token") || !strings.Contains(list, "Zabbix Huawei") {
		t.Error(list)
	}
	if got := call("GET", "zabbix/1/hosts?search=centro", "", http.StatusOK); !strings.Contains(got, `"id":"10"`) || strings.Contains(got, `"id":"11"`) {
		t.Error(got)
	}
	var m struct{ Items []matchJSON }
	if err := json.Unmarshal([]byte(call("GET", "zabbix/1/matches", "", http.StatusOK)), &m); err != nil || len(m.Items) != 2 || m.Items[0].Host != "10" || m.Items[0].By != "ip" || m.Items[1].Host != "11" || m.Items[1].By != "nome" {
		t.Errorf("%+v %v", m, err)
	}

	call("POST", "zabbix/1/devices", `{"devices":[{"device_id":1,"host_id":"x"}]}`, http.StatusUnprocessableEntity)
	call("POST", "zabbix/1/devices", `{"devices":[{"device_id":1,"host_id":"10","host_name":"NE40 Centro"},{"device_id":3,"host_id":"12"}]}`, http.StatusOK)
	var got metricsJSON
	read := func(id string) metricsJSON {
		t.Helper()
		for range 100 {
			got = metricsJSON{}
			if err := json.Unmarshal([]byte(call("GET", "devices/"+id+"/metrics", "", http.StatusOK)), &got); err != nil {
				t.Fatal(err)
			}
			if got.ReadAt != nil || got.Problem != "" {
				return got
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("not read")
		return got
	}
	if read("3"); got.Problem != metrics.ErrZabbixHost.Error() {
		t.Error(got.Problem)
	}
	read("1")
	if got.Source != "zabbix" || got.Zabbix.HostAs != "NE40 Centro" || got.About != "Huawei VRP" || len(got.Ports) != 1 || len(got.Sensors) != 1 || got.Sensors[0].Value != 41.5 {
		t.Fatalf("%+v", got)
	}
	// The value of an hour ago is not what the port has now.
	if p := got.Ports[0]; p.Name != "GE0/0/1" || p.Alias != "Saída" || p.SpeedMbps != 10000 || *p.InBps != 3e6 || p.OutBps != nil || p.Errors != -1 {
		t.Errorf("%+v", p)
	}
	type chart struct {
		Step   int
		Series map[string][][4]float64
	}
	draw := func(path string) chart {
		t.Helper()
		var h chart
		if err := json.Unmarshal([]byte(call("GET", path, "", http.StatusOK)), &h); err != nil {
			t.Fatal(err)
		}
		return h
	}
	for path, points := range map[string][2]int{"devices/1/history?hours=6&series=1": {180, 120}, "devices/1/history?hours=168&series=1": {900, 1}, "devices/1/items/6/history?hours=6": {180, 120}} {
		h := draw(path)
		n := 0
		for _, l := range h.Series {
			n += len(l)
		}
		if h.Step != points[0] || n < points[1]-1 || n > points[1]+1 {
			t.Errorf("%s: step %d, %d points", path, h.Step, n)
		}
	}
	if got := call("GET", "devices/1/items?search=bgp", "", http.StatusOK); !strings.Contains(got, `"value":980000`) {
		t.Error(got)
	}
	call("GET", "devices/1/items/99/history?hours=6", "", http.StatusNotFound)
	call("GET", "devices/2/items?search=bgp", "", http.StatusNotFound)
	call("DELETE", "zabbix/1", "", http.StatusConflict)

	// It goes back to SNMP.
	call("POST", "snmp", `{"name":"Rede","community":"c"}`, http.StatusCreated)
	s.ReadMetrics = nil
	call("PUT", "devices/1/metrics", `{"access_id":1}`, http.StatusNoContent)
	call("DELETE", "devices/3/metrics", "", http.StatusNoContent)
	if out := call("GET", "devices/1/metrics", "", http.StatusOK); !strings.Contains(out, `"source":"snmp"`) || strings.Contains(out, "41.5") {
		t.Error(out)
	}
	call("DELETE", "zabbix/1", "", http.StatusNoContent)

	c.user.Role = access.RoleViewer
	for _, p := range [][2]string{{"POST", "zabbix"}, {"GET", "zabbix/1/hosts"}, {"GET", "zabbix/1/matches"}, {"POST", "zabbix/1/devices"}} {
		call(p[0], p[1], `{}`, http.StatusForbidden)
	}
}
