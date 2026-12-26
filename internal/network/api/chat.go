package httpapi

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"mimic/internal/access"
	"mimic/internal/network/assistant"
)

// chatRoutes has only the settings of the chat. The answers are sent piece by piece, outside of this router
// (see handlers.NetworkHandler.Ask).
func (s *Server) chatRoutes(r chi.Router) {
	r.Get("/chat/settings", func(w http.ResponseWriter, r *http.Request) {
		settings, err := s.Chat.Settings(r.Context())
		if err != nil {
			s.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, settings)
	})
	r.Group(func(r chi.Router) {
		r.Use(systemManagers)
		r.Put("/chat/settings", func(w http.ResponseWriter, r *http.Request) {
			var in struct {
				Key   string `json:"key"`
				Model string `json:"model"`
			}
			if !decode(w, r, &in) {
				return
			}
			s.chatSaved(w, r, s.Chat.Save(r.Context(), session(r).UserID, in.Key, in.Model))
		})
		r.Delete("/chat/settings", func(w http.ResponseWriter, r *http.Request) {
			s.chatSaved(w, r, s.Chat.Remove(r.Context(), session(r).UserID))
		})
	})
}

func (s *Server) chatSaved(w http.ResponseWriter, r *http.Request, err error) {
	var problem assistant.Problem
	switch {
	case errors.As(err, &problem):
		writeError(w, http.StatusUnprocessableEntity, "chat_recusado", problem.Error())
	case err != nil:
		s.fail(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func systemManagers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !session(r).can(access.ManageSystem) {
			writeError(w, http.StatusForbidden, "sem_permissao", "Só um administrador pode configurar o chat.")
			return
		}
		next.ServeHTTP(w, r)
	})
}
