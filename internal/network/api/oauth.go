package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"

	"mimic/internal/access"
	"mimic/internal/network/audit"
	"mimic/internal/network/auth"
)

// The web versions of claude.ai, ChatGPT and Gemini connect with OAuth 2.1: they register
// themselves, the user approves on /network/autorizar with their Mimic login, and their servers
// exchange the code. Only /mcp and the routes below are called from outside. The approval
// screen and /api are opened by the user's browser, inside the internal network.

func (s *Server) oauthRoutes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(noStore)
		r.Get("/.well-known/oauth-protected-resource", s.protectedResource)
		r.Get("/.well-known/oauth-protected-resource/mcp", s.protectedResource)
		r.Get("/.well-known/oauth-authorization-server", s.authorizationServer)
		// Without this, unknown addresses would answer with the frontend and confuse discovery.
		r.Handle("/.well-known/*", http.NotFoundHandler())
		r.Post("/oauth/register", s.oauthRegister)
		r.Post("/oauth/token", s.oauthToken)
		r.Post("/oauth/revoke", s.oauthRevoke)
	})
}

var oauthScopes = []string{"read", "read_write"}

func (s *Server) protectedResource(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"resource": s.Cfg.AppBaseURL + "/mcp", "resource_name": "Mimic",
		"authorization_servers":    []string{s.Cfg.AppBaseURL},
		"bearer_methods_supported": []string{"header"}, "scopes_supported": oauthScopes,
	})
}

func (s *Server) authorizationServer(w http.ResponseWriter, _ *http.Request) {
	base := s.Cfg.AppBaseURL
	methods := []string{"none", "client_secret_post", "client_secret_basic"}
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer": base, "authorization_endpoint": base + "/network/autorizar", "token_endpoint": base + "/oauth/token",
		"registration_endpoint": base + "/oauth/register", "revocation_endpoint": base + "/oauth/revoke",
		"response_types_supported": []string{"code"}, "grant_types_supported": []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported": []string{"S256"}, "scopes_supported": oauthScopes,
		"token_endpoint_auth_methods_supported": methods, "revocation_endpoint_auth_methods_supported": methods,
		"authorization_response_iss_parameter_supported": true,
	})
}

// oauthFail answers in the format AI apps expect. Unexpected errors are logged without values.
func (s *Server) oauthFail(w http.ResponseWriter, r *http.Request, err error) {
	var e *auth.OAuthError
	switch {
	case errors.As(err, &e):
		status := http.StatusBadRequest
		if e.Code == "invalid_client" {
			status = http.StatusUnauthorized
			if _, _, basic := r.BasicAuth(); basic {
				w.Header().Set("WWW-Authenticate", "Basic")
			}
		}
		writeJSON(w, status, map[string]string{"error": e.Code, "error_description": e.Description})
	case errors.Is(err, auth.ErrTooManyClients):
		w.Header().Set("Retry-After", "3600")
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "temporarily_unavailable"})
	default:
		s.Log.Error("oauth failed", "path", r.URL.Path, "error", err.Error())
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "server_error"})
	}
}

func (s *Server) oauthRegister(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RedirectURIs []string `json:"redirect_uris"`
		AuthMethod   string   `json:"token_endpoint_auth_method"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		s.oauthFail(w, r, &auth.OAuthError{Code: "invalid_client_metadata", Description: "invalid JSON"})
		return
	}
	c, err := s.Auth.RegisterClient(r.Context(), in.RedirectURIs, in.AuthMethod)
	if err != nil {
		s.oauthFail(w, r, err)
		return
	}
	out := map[string]any{
		"client_id": c.ID, "redirect_uris": in.RedirectURIs, "token_endpoint_auth_method": c.AuthMethod,
		"grant_types": []string{"authorization_code", "refresh_token"}, "response_types": []string{"code"},
	}
	if c.Secret != "" {
		out["client_secret"], out["client_secret_expires_at"] = c.Secret, 0
	}
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) oauthToken(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	id, secret := clientCredentials(r)
	c, err := s.Auth.CheckClient(r.Context(), id, secret)
	if err != nil {
		s.oauthFail(w, r, err)
		return
	}
	if !s.validResource(r.PostForm["resource"]) {
		s.oauthFail(w, r, &auth.OAuthError{Code: "invalid_target", Description: "unknown resource"})
		return
	}
	var t auth.OAuthTokens
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		t, err = s.Auth.ExchangeCode(r.Context(), c, r.PostForm.Get("code"), r.PostForm.Get("redirect_uri"), r.PostForm.Get("code_verifier"))
	case "refresh_token":
		t, err = s.Auth.Refresh(r.Context(), c, r.PostForm.Get("refresh_token"))
	default:
		err = &auth.OAuthError{Code: "unsupported_grant_type", Description: "use authorization_code or refresh_token"}
	}
	if err != nil {
		s.oauthFail(w, r, err)
		return
	}
	out := map[string]any{"access_token": t.Access, "token_type": "Bearer", "expires_in": int(auth.AccessTTL.Seconds()), "scope": t.Scope}
	if t.Refresh != "" {
		out["refresh_token"] = t.Refresh
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) oauthRevoke(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	id, secret := clientCredentials(r)
	c, err := s.Auth.CheckClient(r.Context(), id, secret)
	if err == nil {
		err = s.Auth.RevokeOAuth(r.Context(), c, r.PostForm.Get("token"))
	}
	if err != nil {
		s.oauthFail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// clientCredentials reads the header or the form. A body that fails to parse leaves the form empty.
func clientCredentials(r *http.Request) (id, secret string) {
	if err := r.ParseForm(); err != nil {
		return "", ""
	}
	if id, secret, ok := r.BasicAuth(); ok {
		return id, secret // both are base64url, so there is nothing to unescape
	}
	return r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
}

func (s *Server) validResource(values []string) bool {
	for _, v := range values {
		if v = strings.TrimSuffix(v, "/"); v != s.Cfg.AppBaseURL && v != s.Cfg.AppBaseURL+"/mcp" {
			return false
		}
	}
	return true
}

// --- approval screen ---

type oauthAsk struct {
	ClientID      string `json:"client_id"`
	RedirectURI   string `json:"redirect_uri"`
	ResponseType  string `json:"response_type"`
	Challenge     string `json:"code_challenge"`
	ChallengeMode string `json:"code_challenge_method"`
	Scope         string `json:"scope"`
	State         string `json:"state"`
	Resource      string `json:"resource"`
}

// checkAsk validates the request that brought the user here. It answers itself when it fails:
// an invalid request is never sent back to its callback.
func (s *Server) checkAsk(w http.ResponseWriter, r *http.Request, a oauthAsk) (provider string, canWrite, ok bool) {
	c, err := s.Auth.OAuthClientFor(r.Context(), a.ClientID, a.RedirectURI)
	var e *auth.OAuthError
	if err != nil && !errors.As(err, &e) {
		s.fail(w, r, err)
		return "", false, false
	}
	if err != nil || a.ResponseType != "code" || a.ChallengeMode != "S256" || !auth.ValidChallenge(a.Challenge) ||
		(a.Resource != "" && !s.validResource([]string{a.Resource})) {
		writeError(w, http.StatusUnprocessableEntity, "pedido_invalido", "Este pedido de conexão não é válido ou expirou. Comece de novo pelo Claude, ChatGPT ou Gemini.")
		return "", false, false
	}
	scopes := strings.Fields(a.Scope)
	canWrite = true
	for _, v := range scopes {
		canWrite = canWrite && v != "read"
	}
	for _, v := range scopes {
		canWrite = canWrite || v == "read_write"
	}
	return c.Provider, canWrite && session(r).can(access.ManageNodes), true
}

func (s *Server) oauthRequest(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	provider, canWrite, ok := s.checkAsk(w, r, oauthAsk{
		ClientID: q.Get("client_id"), RedirectURI: q.Get("redirect_uri"), ResponseType: q.Get("response_type"),
		Challenge: q.Get("code_challenge"), ChallengeMode: q.Get("code_challenge_method"), Scope: q.Get("scope"), Resource: q.Get("resource"),
	})
	if ok {
		writeJSON(w, http.StatusOK, map[string]any{"provider": provider, "can_write": canWrite})
	}
}

var providerNames = map[string]string{"claude": "Claude", "chatgpt": "ChatGPT", "gemini": "Gemini"}

func (s *Server) oauthDecide(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Request oauthAsk `json:"request"`
		Allow   bool     `json:"allow"`
		Scope   string   `json:"scope"`
	}
	if !decode(w, r, &in) {
		return
	}
	provider, canWrite, ok := s.checkAsk(w, r, in.Request)
	if !ok {
		return
	}
	back := url.Values{"iss": {s.Cfg.AppBaseURL}}
	if in.Request.State != "" {
		back.Set("state", in.Request.State)
	}
	if !in.Allow {
		back.Set("error", "access_denied")
	} else {
		if in.Scope != "read" && (in.Scope != "read_write" || !canWrite) {
			writeError(w, http.StatusUnprocessableEntity, "campo_obrigatorio", "Escolha o que esta conexão pode fazer.")
			return
		}
		u := session(r)
		name := providerNames[provider] + " de " + u.Name()
		code, err := s.Auth.AuthorizeClient(r.Context(), auth.Authorization{
			ClientID: in.Request.ClientID, RedirectURI: in.Request.RedirectURI, Challenge: in.Request.Challenge,
			Scope: in.Scope, Name: name, UserID: u.UserID,
		})
		if err == nil {
			err = audit.Log(r.Context(), s.Q, actor(r), "conexao_autorizada", name, map[string]any{"escopo": in.Scope})
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		back.Set("code", code)
	}
	// The registered callbacks never have a query string (see auth.callbacks).
	writeJSON(w, http.StatusOK, map[string]string{"redirect": in.Request.RedirectURI + "?" + back.Encode()})
}
