package httpapi

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mimic/internal/access"
	"mimic/internal/network/assistant"
	"mimic/internal/network/auth"
	"mimic/internal/network/ipam"
	"mimic/internal/network/store"
	"mimic/internal/network/testdb"
)

// newTestServer returns a server on a fresh database.
func newTestServer(t *testing.T) *Server {
	t.Helper()
	db := testdb.New(t)
	return &Server{
		Cfg: &Config{AppBaseURL: "https://rede.example.com", MaxUploadBytes: 1 << 20,
			EncryptionKey: make([]byte, 32), RedactionHMACKey: []byte(strings.Repeat("k", 32))},
		DB: db, Q: store.New(db), Auth: auth.NewService(db, []byte("test-secret")),
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), MCP: http.NotFoundHandler(),
		Chat: assistant.New(db, []byte("test"), slog.New(slog.DiscardHandler), ipam.New(t.Context(), db).LLM),
		IPAM: ipam.New(t.Context(), db),
	}
}

// client calls the API as a user that Mimic already authenticated.
type client struct {
	t           *testing.T
	api, public http.Handler
	user        User
}

func newClient(t *testing.T, s *Server) *client {
	t.Helper()
	u := User{Username: "Ana", Role: access.RoleAdministrator}
	if err := s.DB.QueryRow(t.Context(), `INSERT INTO public.users(username, role) VALUES ($1, $2) RETURNING id`, u.Username, u.Role).Scan(&u.UserID); err != nil {
		t.Fatal(err)
	}
	return &client{t: t, api: s.API(), public: s.Public(), user: u}
}

func (c *client) serve(req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	if path, ok := strings.CutPrefix(req.URL.Path, "/api/"); ok {
		req.URL.Path = Prefix + "/" + path
		c.api.ServeHTTP(rec, req.WithContext(WithUser(req.Context(), c.user)))
	} else {
		c.public.ServeHTTP(rec, req)
	}
	return rec
}

func (c *client) do(method, path, body string) *httptest.ResponseRecorder {
	return c.serve(httptest.NewRequest(method, path, strings.NewReader(body)))
}

func TestRolesDecideWhoWrites(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	for _, role := range []string{access.RoleViewer, access.RoleAuditor} {
		c.user.Role = role
		if r := c.do("GET", "/api/devices", ""); r.Code != http.StatusOK {
			t.Errorf("%s cannot read: %d", role, r.Code)
		}
		for path, body := range map[string]string{"/api/devices": `{"name":"x"}`, "/api/sites": `{"name":"x"}`, "/api/links": `{}`, "/api/paths": `{}`, "/api/mcp-tokens": `{"name":"x","scope":"read_write"}`} {
			if r := c.do("POST", path, body); r.Code != http.StatusForbidden {
				t.Errorf("%s wrote %s: %d", role, path, r.Code)
			}
		}
		if r := c.do("POST", "/api/mcp-tokens", `{"name":"x","scope":"read"}`); r.Code != http.StatusCreated {
			t.Errorf("%s cannot connect an AI to read: %d", role, r.Code)
		}
	}
	if r := c.do("GET", "/api/audit", ""); r.Code != http.StatusOK {
		t.Errorf("auditor cannot see the history: %d", r.Code)
	}
	c.user.Role = access.RoleOperator
	if r := c.do("POST", "/api/sites", `{"name":"POP Centro"}`); r.Code >= 300 {
		t.Errorf("operator cannot write: %d %s", r.Code, r.Body)
	}
	if r := c.do("GET", "/api/audit", ""); r.Code != http.StatusForbidden {
		t.Errorf("operator sees the history: %d", r.Code)
	}
	c.user = User{}
	if r := c.do("GET", "/api/devices", ""); r.Code != http.StatusUnauthorized {
		t.Errorf("anonymous access: %d", r.Code)
	}
}

func TestOnlyOwnerOrAdminDisconnects(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	c.do("POST", "/api/mcp-tokens", `{"name":"x","scope":"read"}`)
	revoked := func() (yes bool) {
		if err := s.DB.QueryRow(t.Context(), `SELECT revoked_at IS NOT NULL FROM mcp_tokens WHERE id = 1`).Scan(&yes); err != nil {
			t.Fatal(err)
		}
		return
	}
	owner := c.user
	c.user = User{UserID: owner.UserID + 1, Username: "Bia", Role: access.RoleOperator}
	c.do("POST", "/api/mcp-tokens/1/revoke", "")
	if revoked() {
		t.Fatal("another person closed the connection")
	}
	c.user = owner
	c.do("POST", "/api/mcp-tokens/1/revoke", "")
	if !revoked() {
		t.Fatal("owner cannot disconnect")
	}
}
