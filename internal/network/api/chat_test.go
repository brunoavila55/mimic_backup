package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"mimic/internal/access"
)

func TestChatUsesTheConfiguredLLM(t *testing.T) {
	t.Setenv("SECRET_KEY", strings.Repeat("s", 32))
	c := newClient(t, newTestServer(t))
	c.user.Role = access.RoleViewer
	if r := c.do("GET", "/api/chat/settings", ""); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"configured":false`) {
		t.Errorf("off: %d %s", r.Code, r.Body)
	}
	c.user.Role = access.RoleAdministrator
	if r := c.do("PUT", "/api/llm", `{"provider":"selfhost","base_url":"http://192.0.2.10:11434/v1","account_id":"","model":"m","key":"synthetic-key"}`); r.Code >= 300 {
		t.Fatalf("save: %d %s", r.Code, r.Body)
	}
	c.user.Role = access.RoleViewer
	if r := c.do("GET", "/api/chat/settings", ""); strings.TrimSpace(r.Body.String()) != `{"configured":true}` {
		t.Errorf("on: %d %s", r.Code, r.Body)
	}
}
