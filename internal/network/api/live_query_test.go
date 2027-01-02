package httpapi

import (
	"context"
	"net/http"
	"testing"

	"mimic/internal/access"
	"mimic/internal/network/diagnostics"
)

func TestLiveQueryTurnsOnOnlyForReadOnlyUser(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	if _, err := s.DB.Exec(t.Context(), `INSERT INTO public.nodes(id,name) VALUES (71,'a'); INSERT INTO devices(name,node_id,ai_visible) VALUES ('a',71,true),('no-ssh',NULL,true),('hidden',NULL,false)`); err != nil {
		t.Fatal(err)
	}
	var answer error
	s.Confirm = func(_ context.Context, node int64) error {
		if node != 71 {
			t.Error(node)
		}
		return answer
	}
	on := func() (v bool) {
		if err := s.DB.QueryRow(t.Context(), `SELECT live_query FROM devices WHERE id=1`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return
	}
	put := func(path, body string, want int) {
		t.Helper()
		if r := c.do("PUT", "/api/devices/"+path+"/live-query", body); r.Code != want {
			t.Errorf("%s %s: %d %s", path, body, r.Code, r.Body)
		}
	}
	answer = diagnostics.Refusal("O usuário pode alterar.")
	put("1", `{"enabled":true}`, http.StatusUnprocessableEntity)
	if on() {
		t.Fatal("on for a user that writes")
	}
	answer = nil
	c.user.Role = access.RoleViewer
	put("1", `{"enabled":true}`, http.StatusForbidden)
	c.user.Role = access.RoleAdministrator
	put("2", `{"enabled":true}`, http.StatusUnprocessableEntity)
	put("3", `{"enabled":true}`, http.StatusUnprocessableEntity)
	put("1", `{"enabled":true}`, http.StatusOK)
	if !on() {
		t.Fatal("still off")
	}
	put("1", `{"enabled":false}`, http.StatusOK)
	if on() {
		t.Fatal("still on")
	}
}
