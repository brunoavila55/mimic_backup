package httpapi

import (
	"context"
	"crypto/rand"
	"io"
	"mime"
	"net/http"
	"net/netip"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"mimic/internal/access"
	"mimic/internal/network/audit"
	"mimic/internal/network/store"
	"mimic/internal/network/unm"
	"mimic/pkg/crypto"
)

// unmRoutes registers the FTP server of UNM2000 and what it received. The files have the whole network
// of the customers, so only who manages the system sees them.
func (s *Server) unmRoutes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !session(r).can(access.ManageSystem) {
					writeError(w, http.StatusForbidden, "sem_permissao", "Só um administrador acessa os arquivos do UNM2000.")
					return
				}
				next.ServeHTTP(w, r)
			})
		})
		r.Get("/unm", s.getUNM)
		r.Put("/unm", s.saveUNM)
		r.Post("/unm/password", s.newUNMPassword)
		r.Get("/unm/files", s.listUNM)
		r.Get("/unm/files/{id}/content", s.downloadUNM)
		r.Delete("/unm/files/{id}", s.deleteUNM)
	})
}

type unmJSON struct {
	Enabled  bool     `json:"enabled"`
	Allowed  []string `json:"allowed"`
	PublicIP string   `json:"public_ip"`
	KeepDays int32    `json:"keep_days"`
	MaxGB    int32    `json:"max_gb"`
}

func (s *Server) getUNM(w http.ResponseWriter, r *http.Request) {
	set, err := s.Q.GetUNMSettings(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	total, err := s.Q.UNMTotals(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"settings": unmJSON{set.Enabled, set.Allowed, set.PublicIp, set.KeepDays, set.MaxGb}, "has_password": set.PasswordHash != "",
		"user": unm.User, "port": s.UNMPort, "state": s.UNM.State(), "files": total.Files, "bytes": total.Bytes,
	})
}

func newPassword() (password, hashed string, err error) {
	// UNM2000 may have a limit for the field. 16 letters and digits still cannot be guessed.
	password = rand.Text()[:16]
	hashed, err = crypto.HashPassword(password)
	return password, hashed, err
}

// saveUNM changes the server. The first time that it is turned on, it answers with the password.
func (s *Server) saveUNM(w http.ResponseWriter, r *http.Request) {
	var in unmJSON
	if !decode(w, r, &in) {
		return
	}
	bad := ""
	allowed := []string{}
	for _, v := range in.Allowed {
		a, err := netip.ParseAddr(strings.TrimSpace(v))
		if err != nil || a.IsUnspecified() || a.IsMulticast() || a.Zone() != "" {
			bad = "Confira o IP do UNM2000. Use um endereço, como 192.0.2.10."
			break
		}
		if ip := a.Unmap().String(); !slices.Contains(allowed, ip) {
			allowed = append(allowed, ip)
		}
	}
	in.PublicIP = strings.TrimSpace(in.PublicIP)
	if in.PublicIP != "" {
		if a, err := netip.ParseAddr(in.PublicIP); err != nil || !a.Is4() || a.IsUnspecified() {
			bad = "Confira o IP do Mimic. Precisa ser um IPv4, o mesmo que você escreve no UNM2000."
		}
	}
	switch {
	case bad != "":
	case len(allowed) > 5:
		bad = "Use até 5 endereços."
	case in.Enabled && len(allowed) == 0:
		bad = "Informe o IP do UNM2000. Só ele poderá enviar."
	case in.Enabled && in.PublicIP == "":
		bad = "Informe o IP do Mimic que o UNM2000 enxerga."
	case in.KeepDays < 1 || in.KeepDays > 3650:
		bad = "Guarde os arquivos de 1 a 3650 dias."
	case in.MaxGB < 1 || in.MaxGB > 10_000:
		bad = "Use um limite de 1 a 10000 GB."
	}
	if bad != "" {
		writeError(w, http.StatusUnprocessableEntity, "unm_invalido", bad)
		return
	}
	old, err := s.Q.GetUNMSettings(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	password := ""
	if in.Enabled && old.PasswordHash == "" {
		if password, old.PasswordHash, err = newPassword(); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	action := "unm_atualizado"
	if in.Enabled != old.Enabled {
		action = map[bool]string{true: "unm_ligado", false: "unm_desligado"}[in.Enabled]
	}
	p := store.SaveUNMSettingsParams{Enabled: in.Enabled, Allowed: allowed, PublicIp: in.PublicIP, PasswordHash: old.PasswordHash, KeepDays: in.KeepDays, MaxGb: in.MaxGB}
	s.applyUNM(w, r, p, action, password)
}

func (s *Server) newUNMPassword(w http.ResponseWriter, r *http.Request) {
	old, err := s.Q.GetUNMSettings(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	password, hashed, err := newPassword()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p := store.SaveUNMSettingsParams(old)
	p.PasswordHash = hashed
	s.applyUNM(w, r, p, "unm_senha", password)
}

func (s *Server) applyUNM(w http.ResponseWriter, r *http.Request, p store.SaveUNMSettingsParams, action, password string) {
	err := s.Q.SaveUNMSettings(r.Context(), p)
	if err == nil {
		err = audit.Log(r.Context(), s.Q, actor(r), action, strings.Join(p.Allowed, ", "), nil)
	}
	if err == nil {
		err = s.UNM.Apply(context.WithoutCancel(r.Context()))
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"password": password, "state": s.UNM.State()})
}

func (s *Server) listUNM(w http.ResponseWriter, r *http.Request) {
	limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil {
		limit = 50
	}
	items, err := s.Q.ListUNMFiles(r.Context(), int32(min(max(limit, 1), 5000))) //nolint:gosec // bounded
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) downloadUNM(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	f, content, err := s.UNM.Open(r.Context(), id)
	if f.ID != 0 && err != nil {
		s.Log.Error("unm: open stored file", "id", id, "error", err)
		writeError(w, http.StatusInternalServerError, "arquivo_ilegivel", "O Mimic não conseguiu abrir este arquivo. Ele pode ter sumido do disco, ou a SECRET_KEY mudou.")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer content.Close() //nolint:errcheck // read only
	if !s.logged(w, r, "unm_baixado", f.Path) {
		return
	}
	name := path.Base(strings.ReplaceAll(f.Path, `\`, "/"))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.WriteHeader(http.StatusOK)
	if c, ok := w.(http.Flusher); ok {
		c.Flush() // from here it goes in pieces, because the file may not fit in the memory
	}
	if _, err := io.Copy(w, content); err != nil {
		s.Log.Warn("unm: download stopped", "id", id, "error", err)
	}
}

func (s *Server) deleteUNM(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	name, err := s.UNM.Delete(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if s.logged(w, r, "unm_apagado", name) {
		w.WriteHeader(http.StatusNoContent)
	}
}
