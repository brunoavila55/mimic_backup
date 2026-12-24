package httpapi

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"mimic/internal/network/audit"
	"mimic/internal/network/queue"
	"mimic/internal/network/store"
)

func (s *Server) queueRoutes(r chi.Router) {
	r.Get("/queue", s.listQueue)
	r.Post("/queue/{id}/boost", s.boostQueue)
}

func (s *Server) listQueue(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Q.QueueList(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	counts := map[string]int{"pendente": 0, "lendo": 0, "parcial": 0, "lido": 0}
	items := make([]map[string]any, 0, len(rows))
	for i, row := range rows {
		counts[row.Status]++
		coverage, _ := queue.Coverage(row.LineCount, row.Delivered)
		var path *string
		if row.PathName != "" {
			path = &row.PathName
		}
		if row.Status != "lendo" {
			row.ReservedUntil = nil
		}
		items = append(items, map[string]any{
			"id": row.ID, "backup_id": row.BackupID, "status": row.Status, "position": i + 1, "coverage": coverage,
			"path_name": path, "reserved_until": row.ReservedUntil, "boosted": row.BoostedAt != nil,
			"device": map[string]any{"id": row.DeviceID, "name": row.Name, "vendor": row.Vendor, "role": row.Role},
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"counts": counts, "items": items})
}

func (s *Server) boostQueue(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		q := store.New(tx)
		n, err := q.QueueBoost(ctx, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return pgx.ErrNoRows
		}
		return audit.Log(ctx, q, actor(r), "fila_priorizada", strconv.FormatInt(id, 10), nil)
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
