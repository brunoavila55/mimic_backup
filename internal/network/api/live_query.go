package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"mimic/internal/network/audit"
	"mimic/internal/network/diagnostics"
	"mimic/internal/network/store"
)

// setLiveQuery lets the AI write read commands for a device. It only turns on after the device
// itself confirms that the user of Mimic cannot change anything. Mimic confirms again at each visit.
func (s *Server) setLiveQuery(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if !decode(w, r, &in) {
		return
	}
	dev, err := s.Q.GetDevice(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if in.Enabled {
		if !dev.AiVisible || dev.NodeID == nil {
			writeError(w, http.StatusUnprocessableEntity, "sem_acesso", "A consulta livre exige coleta por SSH e um equipamento que a IA possa ver.")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 75*time.Second)
		defer cancel()
		err := s.Confirm(ctx, *dev.NodeID)
		var refusal diagnostics.Refusal
		switch {
		case errors.As(err, &refusal):
			writeError(w, http.StatusUnprocessableEntity, "usuario_nao_confirmado", refusal.Error())
			return
		case errors.Is(err, context.DeadlineExceeded):
			writeError(w, http.StatusGatewayTimeout, "sem_resposta", "O equipamento não respondeu a tempo. Tente de novo.")
			return
		case err != nil:
			s.fail(w, r, err)
			return
		}
	}
	if err := s.Q.SetLiveQuery(r.Context(), store.SetLiveQueryParams{ID: id, LiveQuery: in.Enabled}); err != nil {
		s.fail(w, r, err)
		return
	}
	action := "consulta_livre_desligada"
	if in.Enabled {
		action = "consulta_livre_ligada"
	}
	if err := audit.Log(r.Context(), s.Q, actor(r), action, dev.Name, map[string]any{"id": id}); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"live_query": in.Enabled})
}
