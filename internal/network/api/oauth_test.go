package httpapi

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"mimic/internal/network/mcpserver"
)

const (
	claudeCallback  = "https://claude.ai/api/mcp/auth_callback"
	chatgptCallback = "https://chatgpt.com/connector_platform_oauth_redirect"
	geminiCallback  = "https://oauth-redirect.googleusercontent.com/r/user_bound_custom-mcp-1-rede_example_com"
	testVerifier    = "verifier-verifier-verifier-verifier-verifier-1"
)

func newOAuthServer(t *testing.T) (*Server, *client) {
	s := newTestServer(t)
	s.MCP = mcpserver.New(s.DB, s.Auth, s.Cfg.AppBaseURL)
	return s, newClient(t, s)
}

func jsonOf(t *testing.T, r *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal(r.Body.Bytes(), &v); err != nil {
		t.Fatalf("not json: %s", r.Body)
	}
	return v
}

func (c *client) form(path string, v url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", path, strings.NewReader(v.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return c.serve(req)
}

func (c *client) register(callback, method string) map[string]any {
	c.t.Helper()
	r := c.do("POST", "/oauth/register", fmt.Sprintf(`{"client_name":"x","redirect_uris":[%q],"token_endpoint_auth_method":%q}`, callback, method))
	if r.Code != http.StatusCreated {
		c.t.Fatalf("register: %d %s", r.Code, r.Body)
	}
	return jsonOf(c.t, r)
}

func ask(id, callback, scope string) map[string]string {
	sum := sha256.Sum256([]byte(testVerifier))
	return map[string]string{"client_id": id, "redirect_uri": callback, "response_type": "code", "code_challenge_method": "S256",
		"code_challenge": base64.RawURLEncoding.EncodeToString(sum[:]), "scope": scope, "state": "st&1", "resource": "https://rede.example.com/mcp"}
}

func (c *client) decide(a map[string]string, allow bool, scope string) *httptest.ResponseRecorder {
	b, _ := json.Marshal(map[string]any{"request": a, "allow": allow, "scope": scope})
	return c.do("POST", "/api/oauth/request", string(b))
}

func (c *client) code(a map[string]string, scope string) string {
	c.t.Helper()
	r := c.decide(a, true, scope)
	if r.Code != http.StatusOK {
		c.t.Fatalf("decide: %d %s", r.Code, r.Body)
	}
	u, _ := url.Parse(jsonOf(c.t, r)["redirect"].(string))
	q := u.Query()
	if !strings.HasPrefix(u.String(), a["redirect_uri"]+"?") || q.Get("state") != "st&1" || q.Get("iss") != "https://rede.example.com" {
		c.t.Fatalf("bad redirect %s", u)
	}
	return q.Get("code")
}

func exchange(reg map[string]any, callback, code string) url.Values {
	v := url.Values{"grant_type": {"authorization_code"}, "client_id": {reg["client_id"].(string)}, "code": {code}, "redirect_uri": {callback}, "code_verifier": {testVerifier}}
	if s, ok := reg["client_secret"].(string); ok {
		v.Set("client_secret", s)
	}
	return v
}

func refresh(reg map[string]any, token string) url.Values {
	v := exchange(reg, "", "")
	v.Set("grant_type", "refresh_token")
	v.Set("refresh_token", token)
	return v
}

// mcp calls a tool and returns the status and body.
func (c *client) mcp(token, tool, args string) (int, string) {
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, tool, args)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+token)
	rec := c.serve(req)
	return rec.Code, rec.Body.String()
}

func TestOAuthDiscovery(t *testing.T) {
	_, c := newOAuthServer(t)
	r := c.do("POST", "/mcp", `{}`)
	if h := r.Header().Get("WWW-Authenticate"); r.Code != 401 || h != `Bearer resource_metadata="https://rede.example.com/.well-known/oauth-protected-resource/mcp"` {
		t.Fatalf("challenge: %d %q", r.Code, h)
	}
	if v := jsonOf(t, c.do("GET", "/.well-known/oauth-protected-resource/mcp", "")); v["resource"] != "https://rede.example.com/mcp" {
		t.Fatalf("resource: %v", v)
	}
	if v := jsonOf(t, c.do("GET", "/.well-known/oauth-authorization-server", "")); v["issuer"] != "https://rede.example.com" || v["authorization_endpoint"] != "https://rede.example.com/network/autorizar" {
		t.Fatalf("server: %v", v)
	}
	if r := c.do("GET", "/.well-known/openid-configuration", ""); r.Code != 404 {
		t.Fatalf("unknown well-known answered %d", r.Code)
	}
}

func TestOAuthConnectsEachProvider(t *testing.T) {
	for callback, method := range map[string]string{claudeCallback: "none", chatgptCallback: "client_secret_post", geminiCallback: "client_secret_basic"} {
		t.Run(callback, func(t *testing.T) {
			_, c := newOAuthServer(t)
			reg := c.register(callback, method)
			a := ask(reg["client_id"].(string), callback, "read read_write")
			code := c.code(a, "read")
			r := c.form("/oauth/token", exchange(reg, callback, code))
			if r.Code != 200 {
				t.Fatalf("token: %d %s", r.Code, r.Body)
			}
			tok := jsonOf(t, r)
			access := tok["access_token"].(string)
			if st, body := c.mcp(access, "situacao_da_fila", `{}`); st != 200 || strings.Contains(body, `"isError":true`) {
				t.Fatalf("read refused: %d %s", st, body)
			}
			if _, body := c.mcp(access, "proximo_da_fila", `{}`); !strings.Contains(body, `"isError":true`) && !strings.Contains(body, `"error"`) {
				t.Fatalf("read connection could write: %s", body)
			}
			if r := c.form("/oauth/token", exchange(reg, callback, code)); r.Code != 400 {
				t.Fatalf("code used twice: %d", r.Code)
			}
			list := c.do("GET", "/api/mcp-tokens", "").Body.String()
			if !strings.Contains(list, `"provider":"`) || strings.Contains(list, access) || strings.Contains(list, "hash") {
				t.Fatalf("list: %s", list)
			}
			// Authorizing again replaces the previous connection.
			r = c.form("/oauth/token", exchange(reg, callback, c.code(a, "read_write")))
			if st, _ := c.mcp(access, "situacao_da_fila", `{}`); st != 401 {
				t.Fatalf("replaced connection still works: %d", st)
			}
			access = jsonOf(t, r)["access_token"].(string)
			if r := c.form("/oauth/revoke", func() url.Values { v := refresh(reg, ""); v.Set("token", access); return v }()); r.Code != 200 {
				t.Fatalf("revoke: %d", r.Code)
			}
			if st, _ := c.mcp(access, "situacao_da_fila", `{}`); st != 401 {
				t.Fatalf("revoked connection works: %d", st)
			}
		})
	}
}

func TestOAuthRefresh(t *testing.T) {
	s, c := newOAuthServer(t)
	connect := func(callback, method string) (map[string]any, string) {
		reg := c.register(callback, method)
		return reg, jsonOf(t, c.form("/oauth/token", exchange(reg, callback, c.code(ask(reg["client_id"].(string), callback, ""), "read"))))["refresh_token"].(string)
	}
	reg, first := connect(claudeCallback, "none")
	r := c.form("/oauth/token", refresh(reg, first))
	second, _ := jsonOf(t, r)["refresh_token"].(string)
	if r.Code != 200 || second == "" || second == first {
		t.Fatalf("public client must rotate: %d", r.Code)
	}
	if r := c.form("/oauth/token", refresh(reg, first)); r.Code != 200 {
		t.Fatalf("retry of a lost answer refused: %d", r.Code)
	}
	if _, err := s.DB.Exec(t.Context(), `UPDATE oauth_tokens SET rotated_at = rotated_at - interval '1 hour' WHERE rotated_at IS NOT NULL`); err != nil {
		t.Fatal(err)
	}
	if r := c.form("/oauth/token", refresh(reg, first)); r.Code != 400 {
		t.Fatalf("replaced token accepted: %d", r.Code)
	}
	if r := c.form("/oauth/token", refresh(reg, second)); r.Code != 400 {
		t.Fatalf("connection must close after a replay: %d", r.Code)
	}

	gem, keep := connect(geminiCallback, "none")
	for range 2 {
		r := c.form("/oauth/token", refresh(gem, keep))
		if _, rotated := jsonOf(t, r)["refresh_token"]; r.Code != 200 || rotated {
			t.Fatalf("gemini must keep its refresh token: %d", r.Code)
		}
	}
	if r := c.form("/oauth/token", refresh(reg, keep)); r.Code != 400 {
		t.Fatalf("token of another client accepted: %d", r.Code)
	}
	// Losing access to the app ends the connections too.
	if _, err := s.DB.Exec(t.Context(), `UPDATE public.users SET deleted_at = now()`); err != nil {
		t.Fatal(err)
	}
	if r := c.form("/oauth/token", refresh(gem, keep)); r.Code != 400 {
		t.Fatalf("disabled user refreshed: %d", r.Code)
	}
}

func TestConnectionFollowsTheRole(t *testing.T) {
	s, c := newOAuthServer(t)
	token := jsonOf(t, c.do("POST", "/api/mcp-tokens", `{"name":"x","scope":"read_write"}`))["token"].(string)
	scope := func() string {
		tok, err := s.Auth.MCPToken(t.Context(), token)
		if err != nil {
			t.Fatal(err)
		}
		return tok.Scope
	}
	if got := scope(); got != "read_write" {
		t.Fatalf("administrator: %s", got)
	}
	if _, err := s.DB.Exec(t.Context(), `UPDATE public.users SET role = 'Viewer'`); err != nil {
		t.Fatal(err)
	}
	if got := scope(); got != "read" {
		t.Fatalf("viewer still writes: %s", got)
	}
}

func TestDisabledUserLosesMCP(t *testing.T) {
	s, c := newOAuthServer(t)
	token := jsonOf(t, c.do("POST", "/api/mcp-tokens", `{"name":"x","scope":"read"}`))["token"].(string)
	if st, _ := c.mcp(token, "situacao_da_fila", `{}`); st != 200 {
		t.Fatalf("fixed token: %d", st)
	}
	if _, err := s.DB.Exec(t.Context(), `UPDATE public.users SET deleted_at = now()`); err != nil {
		t.Fatal(err)
	}
	if st, _ := c.mcp(token, "situacao_da_fila", `{}`); st != 401 {
		t.Fatalf("disabled user still reads: %d", st)
	}
}

func TestOAuthRefusals(t *testing.T) {
	s, c := newOAuthServer(t)
	for _, u := range []string{"https://evil.example/api/mcp/auth_callback", "http://claude.ai/api/mcp/auth_callback", "https://claude.ai.evil.example/api/mcp/auth_callback",
		"https://claude.ai/api/mcp/auth_callback?x=1", "https://chatgpt.com/connector/oauth/a/../../x", "https://x@chatgpt.com/connector/oauth/a", "http://localhost:1/callback", ""} {
		if r := c.do("POST", "/oauth/register", fmt.Sprintf(`{"redirect_uris":[%q]}`, u)); r.Code != 400 {
			t.Errorf("registered %q: %d", u, r.Code)
		}
	}
	reg := c.register(claudeCallback, "client_secret_post")
	id := reg["client_id"].(string)
	for field, value := range map[string]string{"client_id": "x", "redirect_uri": chatgptCallback, "response_type": "token", "code_challenge_method": "plain", "code_challenge": "", "resource": "https://other.example/mcp"} {
		a := ask(id, claudeCallback, "")
		a[field] = value
		if r := c.decide(a, true, "read"); r.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s=%q accepted: %d", field, value, r.Code)
		}
	}
	if r := c.decide(ask(id, claudeCallback, "read"), true, "read_write"); r.Code != http.StatusUnprocessableEntity {
		t.Errorf("granted more than asked: %d", r.Code)
	}
	if r := c.decide(ask(id, claudeCallback, ""), false, ""); !strings.Contains(r.Body.String(), "error=access_denied") || strings.Contains(r.Body.String(), "code=") {
		t.Errorf("deny: %s", r.Body)
	}
	for field, value := range map[string]string{"code_verifier": "wrong", "redirect_uri": chatgptCallback, "client_secret": "wrong", "resource": "https://other.example"} {
		v := exchange(reg, claudeCallback, c.code(ask(id, claudeCallback, ""), "read"))
		v.Set(field, value)
		if r := c.form("/oauth/token", v); r.Code < 400 {
			t.Errorf("%s=%q got a token", field, value)
		}
	}
	code := c.code(ask(id, claudeCallback, ""), "read")
	if _, err := s.DB.Exec(t.Context(), `UPDATE oauth_codes SET expires_at = now() - interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	if r := c.form("/oauth/token", exchange(reg, claudeCallback, code)); r.Code != 400 {
		t.Errorf("expired code: %d", r.Code)
	}
	c.user.Role = "Viewer"
	if r := c.decide(ask(id, claudeCallback, ""), true, "read_write"); r.Code != http.StatusUnprocessableEntity {
		t.Errorf("a viewer gave write access: %d", r.Code)
	}
	if r := c.decide(ask(id, claudeCallback, ""), true, "read"); r.Code != http.StatusOK {
		t.Errorf("a viewer cannot connect to read: %d", r.Code)
	}
	c.user = User{}
	if r := c.decide(ask(id, claudeCallback, ""), true, "read"); r.Code != http.StatusUnauthorized {
		t.Errorf("approved without login: %d", r.Code)
	}
	if _, err := s.DB.Exec(t.Context(), `INSERT INTO oauth_clients(id,provider,redirect_uris,auth_method) SELECT 'n'||g,'claude','{}','none' FROM generate_series(1,60) g`); err != nil {
		t.Fatal(err)
	}
	if r := c.do("POST", "/oauth/register", fmt.Sprintf(`{"redirect_uris":[%q]}`, claudeCallback)); r.Code != http.StatusTooManyRequests {
		t.Errorf("registration limit: %d", r.Code)
	}
}
