package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"mimic/internal/access"
)

func TestOnlyAdministratorsConfigureTheChat(t *testing.T) {
	c := newClient(t, newTestServer(t))
	for _, role := range []string{access.RoleViewer, access.RoleAuditor, access.RoleOperator} {
		c.user.Role = role
		if r := c.do("GET", "/api/chat/settings", ""); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"configured":false`) {
			t.Errorf("%s: %d %s", role, r.Code, r.Body)
		}
		for _, method := range []string{"PUT", "DELETE"} {
			if r := c.do(method, "/api/chat/settings", `{"key":"x","model":"claude-opus-5-6"}`); r.Code != http.StatusForbidden {
				t.Errorf("%s changed the chat: %d", role, r.Code)
			}
		}
	}
	c.user.Role = access.RoleAdministrator
	if r := c.do("PUT", "/api/chat/settings", `{"key":"","model":"claude-opus-5-6"}`); r.Code != http.StatusUnprocessableEntity {
		t.Errorf("empty key: %d", r.Code)
	}
	if r := c.do("DELETE", "/api/chat/settings", ""); r.Code != http.StatusNoContent {
		t.Errorf("turn off: %d", r.Code)
	}
}
