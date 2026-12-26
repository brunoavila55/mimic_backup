package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

// chatRoutes only tells whether the chat can answer. The answers are sent piece by piece, outside of this
// router (see handlers.NetworkHandler.Ask).
func (s *Server) chatRoutes(r chi.Router) {
	r.Get("/chat/settings", func(w http.ResponseWriter, r *http.Request) {
		configured, err := s.Chat.Configured(r.Context())
		if err != nil {
			s.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"configured": configured})
	})
}
