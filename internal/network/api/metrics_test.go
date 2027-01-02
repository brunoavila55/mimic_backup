package httpapi

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"mimic/internal/access"
)

func TestMetricSettingsAndCharts(t *testing.T) {
	t.Setenv("SECRET_KEY", "0123456789abcdef0123456789abcdef")
	s := newTestServer(t)
	c := newClient(t, s)
	var started []int64
	s.ReadMetrics = func(ids []int64) error { started = append(started, ids...); return nil }
	exec := func(sql string) {
		t.Helper()
		if _, err := s.DB.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO public.nodes(id,name,ip) VALUES (71,'CORE','192.0.2.1'); INSERT INTO devices(name,node_id) VALUES ('CORE',71),('POP',NULL)`)
	call := func(method, path, body string, want int) string {
		t.Helper()
		r := c.do(method, "/api/"+path, body)
		if r.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, r.Code, r.Body)
		}
		return r.Body.String()
	}
	for _, bad := range []string{`{"name":"x"}`, `{"name":"","community":"Segr3do"}`, `{"name":"x","v3":true,"username":"u","auth":"sha256","auth_secret":"curta"}`, `{"name":"x","v3":true,"username":"u","auth":"","auth_secret":"senha-longa"}`} {
		call("POST", "snmp", bad, http.StatusUnprocessableEntity)
	}
	call("POST", "snmp", `{"name":"Rede","community":"Segr3do"}`, http.StatusCreated)
	call("POST", "snmp", `{"name":"rede","community":"Segr3do"}`, http.StatusConflict)
	call("POST", "snmp", `{"name":"v3","v3":true,"username":"u","auth":"sha256","auth_secret":"Segr3do-1","privacy":"aes","privacy_secret":"Segr3do-2"}`, http.StatusCreated)
	call("PUT", "snmp/1", `{"name":"Rede toda"}`, http.StatusOK) // the community stays
	if list := call("GET", "snmp", "", http.StatusOK); strings.Contains(list, "Segr3do") || strings.Contains(list, "secret") || !strings.Contains(list, "Rede toda") {
		t.Error(list)
	}
	var stored int
	if err := s.DB.QueryRow(t.Context(), `SELECT count(*) FROM snmp_accesses a WHERE a::text LIKE '%Segr3do%'`).Scan(&stored); err != nil || stored != 0 {
		t.Error("stored in clear text", err)
	}

	call("PUT", "devices/2/metrics", `{"access_id":1}`, http.StatusUnprocessableEntity)
	call("PUT", "devices/1/metrics", `{"access_id":9}`, http.StatusUnprocessableEntity)
	call("PUT", "devices/2/metrics", `{"access_id":1,"address":"a b"}`, http.StatusUnprocessableEntity)
	call("PUT", "devices/2/metrics", `{"access_id":1,"address":"192.0.2.2"}`, http.StatusNoContent)
	call("POST", "snmp/3/devices", `{"device_ids":[1,2,99]}`, http.StatusOK)
	if !slices.Equal(started, []int64{2, 1, 2, 99}) {
		t.Error(started)
	}
	if got := call("GET", "devices/2/metrics", "", http.StatusOK); !strings.Contains(got, `"address":"192.0.2.2"`) || !strings.Contains(got, `"access_name":"v3"`) {
		t.Error(got)
	}
	call("DELETE", "snmp/3", "", http.StatusConflict)
	call("DELETE", "snmp/1", "", http.StatusNoContent)

	exec(`SELECT prepare_samples(now());
		INSERT INTO metric_series(device_id,kind,instance,value,read_at) VALUES (1,'entrada','ether1',5,now()),(2,'cpu','',5,now()),(1,'erros','ether1',3,now());
		INSERT INTO device_ports(device_id,name,position,up,read_at) VALUES (1,'ether1',1,true,now());
		INSERT INTO samples_minute VALUES (1,date_trunc('minute',now()),8),(3,now(),3);
		INSERT INTO backups(device_id,version,filename,sha256,original_encrypted,masked_text,line_count) VALUES (1,1,'a','','','',1),(1,2,'a','','','',1)`)
	var h struct {
		Step    int
		Series  map[string][][4]float64
		Changes []struct{ Version int }
	}
	if err := json.Unmarshal([]byte(call("GET", "devices/1/history?hours=6&series=1", "", http.StatusOK)), &h); err != nil {
		t.Fatal(err)
	}
	if p := h.Series["1"]; h.Step != 60 || len(p) != 1 || p[0][2] != 8 || len(h.Changes) != 1 || h.Changes[0].Version != 2 {
		t.Errorf("%+v", h)
	}
	if got := call("GET", "devices/1/metrics", "", http.StatusOK); !strings.Contains(got, `"errors":3`) || !strings.Contains(got, `"in_id":1`) {
		t.Error(got)
	}
	call("GET", "devices/1/history?hours=6&series=2", "", http.StatusNotFound) // of another device
	call("GET", "devices/1/history?hours=5&series=1", "", http.StatusUnprocessableEntity)
	call("GET", "devices/1/history?hours=6", "", http.StatusUnprocessableEntity)

	c.user.Role = access.RoleViewer
	for _, p := range [][2]string{{"POST", "snmp"}, {"DELETE", "snmp/2"}, {"PUT", "devices/1/metrics"}, {"DELETE", "devices/1/metrics"}, {"POST", "snmp/2/devices"}} {
		call(p[0], p[1], `{}`, http.StatusForbidden)
	}
	c.user.Role = access.RoleOperator
	call("DELETE", "devices/1/metrics", "", http.StatusNoContent)
	call("DELETE", "devices/1/metrics", "", http.StatusNotFound)
	if got := call("GET", "devices/1/metrics", "", http.StatusOK); !strings.Contains(got, `"access_id":null`) || !strings.Contains(got, `"ports":[]`) {
		t.Error(got)
	}
	c.user.Role = access.RoleAdministrator
	if got := call("GET", "audit", "", http.StatusOK); strings.Contains(got, "Segr3do") || !strings.Contains(got, "snmp_criado") {
		t.Errorf("%.300s", got)
	}
}
