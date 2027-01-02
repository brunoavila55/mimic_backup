package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mimic/internal/access"
	"mimic/internal/network/diagnostics"
)

func TestDrawnMapAndTV(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	if _, err := s.DB.Exec(t.Context(), `INSERT INTO public.nodes(id,name,vendor,ip) VALUES (71,'CORE','mikrotik','192.0.2.1');
		INSERT INTO devices(name,node_id,ping,ping_address) VALUES ('CORE',71,true,''),('POP',NULL,true,'192.0.2.2'),('OTHER',NULL,false,'');
		INSERT INTO links(device_a_id,interface_a,device_b_id,interface_b,origin,status) VALUES (1,'ether1',2,'ether9','usuario','confirmada'),(2,'',3,'','deduzida','sugerida');
		INSERT INTO device_ping(device_id,state,latency_ms,since,checked_at) VALUES (1,'caiu',NULL,now(),now()),(2,'caiu',NULL,now(),now())`); err != nil {
		t.Fatal(err)
	}
	call := func(method, path, body string, want int, out any) {
		t.Helper()
		r := c.do(method, "/api/"+path, body)
		if r.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, r.Code, r.Body)
		}
		if out != nil {
			if err := json.Unmarshal(r.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	call("POST", "maps", `{"name":" Rede "}`, http.StatusCreated, nil)
	call("POST", "maps", `{"name":"rede"}`, http.StatusConflict, nil)
	call("POST", "maps", `{"name":""}`, http.StatusUnprocessableEntity, nil)
	call("PUT", "maps/1/nodes", `{"nodes":[{"device_id":1,"x":5,"y":1,"shape":"hexagono"}]}`, http.StatusNoContent, nil)
	call("PUT", "maps/1/nodes", `{"nodes":[{"device_id":2,"x":5,"y":4}]}`, http.StatusNoContent, nil)
	call("PUT", "maps/1/nodes", `{"nodes":[{"device_id":9,"x":5,"y":4}]}`, http.StatusUnprocessableEntity, nil)
	call("PUT", "maps/1/nodes", `{"nodes":[{"device_id":2,"x":5,"y":401}]}`, http.StatusUnprocessableEntity, nil)
	call("PUT", "maps/1/nodes", `{"nodes":[{"device_id":2,"x":5,"y":4,"shape":"bolo"}]}`, http.StatusUnprocessableEntity, nil)
	call("PUT", "maps/7/nodes", `{"nodes":[{"device_id":2,"x":5,"y":4}]}`, http.StatusNotFound, nil)

	// The known link is drawn by itself. Moving keeps the shape.
	call("PUT", "maps/1/nodes", `{"nodes":[{"device_id":1,"x":6,"y":1}]}`, http.StatusNoContent, nil)
	var m drawnMapJSON
	call("GET", "maps/1", "", http.StatusOK, &m)
	if len(m.Nodes) != 2 || len(m.Lines) != 1 || m.Nodes[0].Shape != "hexagono" || m.Nodes[0].X != 6 || m.Nodes[1].Shape != "retangulo" {
		t.Fatalf("%+v", m)
	}
	if m.Nodes[0].State != "caiu" || m.Nodes[1].State != "afetado" || !m.Nodes[0].Neighbors || m.Nodes[1].Neighbors || m.Nodes[0].Address != "192.0.2.1" {
		t.Fatalf("%+v", m.Nodes)
	}
	call("DELETE", "maps/1/lines/1", "", http.StatusNoContent, nil)
	call("GET", "maps/1", "", http.StatusOK, &m)
	if len(m.Lines) != 0 || len(m.Undrawn) != 1 || m.Nodes[1].State != "caiu" {
		t.Fatalf("%+v", m)
	}
	call("PUT", "maps/1/lines/1", "", http.StatusNoContent, nil)
	call("PUT", "maps/1/lines/1", "", http.StatusNoContent, nil)
	call("PUT", "maps/1/lines/2", "", http.StatusNotFound, nil) // only a suggestion

	// The port says the traffic of the line, seen from any end.
	if _, err := s.DB.Exec(t.Context(), `INSERT INTO device_ports(device_id,name,position,speed_mbps,up,in_bps,out_bps,read_at) VALUES (2,'ETHER9',1,1000,true,70,30,now())`); err != nil {
		t.Fatal(err)
	}
	call("GET", "maps/1", "", http.StatusOK, &m)
	if l := m.Lines[0]; l.Forth == nil || *l.Forth != 70 || *l.Back != 30 || *l.CapacityMbps != 1000 || l.Numbers {
		t.Fatalf("%+v", l)
	}
	call("PATCH", "maps/1/lines/1", `{"numbers":true}`, http.StatusNoContent, nil)
	call("GET", "maps/1", "", http.StatusOK, &m)
	if l := m.Lines[0]; l.Forth == nil || !l.Numbers {
		t.Fatalf("%+v", l)
	}
	call("PATCH", "maps/1/lines/1", `{"traffic":false}`, http.StatusNoContent, nil)
	m = drawnMapJSON{}
	call("GET", "maps/1", "", http.StatusOK, &m)
	if l := m.Lines[0]; l.Forth != nil || !l.Numbers {
		t.Fatalf("%+v", l)
	}

	// An old reading says nothing.
	if _, err := s.DB.Exec(t.Context(), `UPDATE device_ping SET checked_at = now() - interval '5 minutes'`); err != nil {
		t.Fatal(err)
	}
	call("GET", "maps/1", "", http.StatusOK, &m)
	if m.Nodes[0].State != "aguardando" || m.Nodes[0].Since != nil {
		t.Fatalf("%+v", m.Nodes[0])
	}

	var tv struct {
		ID    int64
		Token string
	}
	call("POST", "maps/1/tv", `{"name":"NOC"}`, http.StatusCreated, &tv)
	watch := func(token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/tv/data", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		return c.serve(r)
	}
	r := watch(tv.Token)
	if r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"CORE"`) {
		t.Fatal(r.Code, r.Body)
	}
	for _, secret := range []string{"192.0.2", "ether", "address", "interface"} {
		if strings.Contains(r.Body.String(), secret) {
			t.Errorf("the TV shows %q: %s", secret, r.Body)
		}
	}
	if r := c.do("GET", "/api/maps/1/tv", ""); strings.Contains(r.Body.String(), tv.Token) || !strings.Contains(r.Body.String(), "NOC") {
		t.Error(r.Body)
	}
	for _, bad := range []string{"", "x", tv.Token + "x"} {
		if r := watch(bad); r.Code != http.StatusUnauthorized {
			t.Error(bad, r.Code)
		}
	}
	c.user.Role = access.RoleViewer
	call("GET", "maps/1", "", http.StatusOK, nil)
	for _, p := range [][2]string{{"POST", "maps"}, {"PUT", "maps/1/nodes"}, {"DELETE", "maps/1/tv/1"}, {"POST", "maps/1/tv"}, {"PUT", "devices/1/ping"}, {"POST", "devices/1/neighbors"}} {
		call(p[0], p[1], `{}`, http.StatusForbidden, nil)
	}
	c.user.Role = access.RoleOperator
	call("DELETE", "maps/1/tv/1", "", http.StatusNoContent, nil)
	if r := watch(tv.Token); r.Code != http.StatusUnauthorized {
		t.Error("canceled, but", r.Code)
	}
	call("DELETE", "maps/1/nodes/2", "", http.StatusNoContent, nil)
	call("DELETE", "maps/1/nodes/2", "", http.StatusNotFound, nil)
	call("DELETE", "maps/1", "", http.StatusNoContent, nil)
	call("GET", "maps/1", "", http.StatusNotFound, nil)
}

func TestPingSettingsAndNeighbors(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	if _, err := s.DB.Exec(t.Context(), `INSERT INTO public.nodes(id,name,vendor,ip) VALUES (71,'CORE','mikrotik','192.0.2.1'); INSERT INTO devices(name,node_id) VALUES ('CORE',71),('POP',NULL)`); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		path, body string
		want       int
	}{
		{"1", `{"enabled":true}`, http.StatusNoContent},
		{"2", `{"enabled":true}`, http.StatusUnprocessableEntity},
		{"2", `{"enabled":true,"address":"a b"}`, http.StatusUnprocessableEntity},
		{"2", `{"enabled":true,"address":"0.0.0.0"}`, http.StatusUnprocessableEntity},
		{"2", `{"enabled":true,"address":"pop.example.com"}`, http.StatusNoContent},
		{"2", `{"enabled":false}`, http.StatusNoContent},
		{"9", `{"enabled":false}`, http.StatusNotFound},
	} {
		if r := c.do("PUT", "/api/devices/"+x.path+"/ping", x.body); r.Code != x.want {
			t.Errorf("%s %s: %d %s", x.path, x.body, r.Code, r.Body)
		}
	}
	s.PingProblem = func() error { return errors.New("denied") }
	if r := c.do("GET", "/api/devices/2/ping", ""); !strings.Contains(r.Body.String(), `"custom_address":"pop.example.com"`) || !strings.Contains(r.Body.String(), `"state":"sem_ping"`) || !strings.Contains(r.Body.String(), `"problem":true`) {
		t.Error(r.Body)
	}

	var answer error
	s.Neighbors = func(_ context.Context, node int64) ([]diagnostics.Neighbor, error) {
		if node != 71 {
			t.Error(node)
		}
		return []diagnostics.Neighbor{{Port: "ether1", Identity: "POP", RemotePort: "ether2"}}, answer
	}
	if r := c.do("POST", "/api/devices/1/neighbors", ""); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"suggested":1`) {
		t.Error(r.Code, r.Body)
	}
	if r := c.do("POST", "/api/devices/2/neighbors", ""); r.Code != http.StatusUnprocessableEntity {
		t.Error(r.Code, r.Body)
	}
	answer = diagnostics.ErrNoNeighbors
	if r := c.do("POST", "/api/devices/1/neighbors", ""); r.Code != http.StatusUnprocessableEntity {
		t.Error(r.Code, r.Body)
	}
}
