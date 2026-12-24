package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"mimic/internal/access"
	"mimic/internal/network/audit"
	"mimic/internal/network/store"
)

func (s *Server) accountRoutes(r chi.Router) {
	r.Get("/session", func(w http.ResponseWriter, r *http.Request) {
		u := session(r)
		writeJSON(w, http.StatusOK, map[string]any{"user": map[string]any{
			"id": u.UserID, "username": u.Username, "name": u.Name(), "role": u.Role,
			"can_write": u.can(access.ManageNodes), "can_audit": u.can(access.ViewAudit), "can_manage_users": u.can(access.ManageUsers),
		}})
	})
	r.Get("/mcp-tokens", s.listTokens)
	r.Post("/mcp-tokens", s.createToken)
	r.Post("/mcp-tokens/{id}/revoke", s.revokeToken)
	r.Get("/oauth/request", s.oauthRequest)
	r.Post("/oauth/request", s.oauthDecide)
	r.Get("/audit", s.listAudit)
}

func (s *Server) listTokens(w http.ResponseWriter, r *http.Request) {
	tokens, err := s.Q.ListMCPTokens(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": tokens, "mcp_url": s.Cfg.AppBaseURL + "/mcp"})
}

func (s *Server) createToken(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name  string `json:"name"`
		Scope string `json:"scope"`
	}
	if !decode(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Name) == "" || (in.Scope != "read" && in.Scope != "read_write") {
		writeError(w, http.StatusUnprocessableEntity, "campo_obrigatorio", "Dê um nome ao token e escolha o que ele pode fazer.")
		return
	}
	if in.Scope == "read_write" && !session(r).can(access.ManageNodes) {
		writeError(w, http.StatusForbidden, "sem_permissao", readOnly)
		return
	}
	t, value, err := s.Auth.CreateMCPToken(r.Context(), session(r).UserID, in.Name, in.Scope)
	if err == nil {
		err = audit.Log(r.Context(), s.Q, actor(r), "token_criado", t.Name, map[string]any{"escopo": t.Scope})
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": t.ID, "name": t.Name, "scope": t.Scope, "token": value})
}

func (s *Server) revokeToken(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	n, err := s.Q.RevokeMCPToken(r.Context(), store.RevokeMCPTokenParams{ID: id, UserID: session(r).UserID, AnyOwner: session(r).can(access.ManageUsers)})
	if err == nil && n > 0 {
		err = audit.Log(r.Context(), s.Q, actor(r), "token_revogado", strconv.FormatInt(id, 10), nil)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listAudit(w http.ResponseWriter, r *http.Request) {
	if !session(r).can(access.ViewAudit) {
		writeError(w, http.StatusForbidden, "sem_permissao", "Seu papel não permite ver o histórico.")
		return
	}
	const limit = 100
	p := store.ListAuditParams{Limit: limit}
	if v, err := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64); err == nil {
		p.BeforeID = &v
	}
	items, err := s.Q.ListAudit(r.Context(), p)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "has_more": len(items) == limit})
}
