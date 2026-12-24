package httpapi

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"mimic/internal/network/backup"
	"mimic/internal/network/backup/importtext"
)

// backupRoutes registers uploads, review and masking rules. See docs/api.md.
func (s *Server) backupRoutes(r chi.Router) {
	svc := backup.New(s.DB, s.Cfg.EncryptionKey, s.Cfg.RedactionHMACKey, s.Cfg.MaxUploadBytes)
	// Bound peak memory when many clients upload large files simultaneously.
	slots := make(chan struct{}, 6)
	r.Post("/backups", func(w http.ResponseWriter, r *http.Request) {
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		case <-r.Context().Done():
			return
		}
		name, data, device, err := readBackup(w, r, s.Cfg.MaxUploadBytes)
		if err != nil {
			s.backupResponse(w, r, nil, err)
			return
		}
		result, err := svc.Upload(r.Context(), session(r).UserID, name, data, device)
		s.backupResponse(w, r, result, err)
	})
	r.Get("/backups/pending", func(w http.ResponseWriter, r *http.Request) {
		items, err := svc.Pending(r.Context())
		s.backupResponse(w, r, map[string]any{"items": items}, err)
	})
	r.Get("/redaction-rules", func(w http.ResponseWriter, r *http.Request) {
		items, err := s.Q.BackupRules(r.Context())
		s.backupResponse(w, r, map[string]any{"items": items}, err)
	})
	byID := func(fn func(http.ResponseWriter, *http.Request, int64)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if id, ok := pathID(w, r, "id"); ok {
				fn(w, r, id)
			}
		}
	}
	r.Delete("/redaction-rules/{id}", byID(func(w http.ResponseWriter, r *http.Request, id int64) {
		s.backupResponse(w, r, nil, svc.DeleteRule(r.Context(), session(r).UserID, id))
	}))
	r.Get("/backups/{id}", byID(func(w http.ResponseWriter, r *http.Request, id int64) {
		b, err := backup.Get(r.Context(), s.Q, id)
		s.backupResponse(w, r, b, err)
	}))
	r.Post("/backups/{id}/device", byID(func(w http.ResponseWriter, r *http.Request, id int64) {
		var body backup.Choice
		if !decode(w, r, &body) {
			return
		}
		result, err := svc.Assign(r.Context(), session(r).UserID, id, body)
		s.backupResponse(w, r, result, err)
	}))
	r.Patch("/backups/{id}", byID(func(w http.ResponseWriter, r *http.Request, id int64) {
		var body struct {
			Vendor *string `json:"vendor"`
		}
		if !decode(w, r, &body) {
			return
		}
		if body.Vendor == nil {
			writeError(w, 422, "marca_ausente", "Informe a marca ou envie uma string vazia para marca desconhecida.")
			return
		}
		s.backupResponse(w, r, nil, svc.SetVendor(r.Context(), session(r).UserID, id, *body.Vendor))
	}))
	r.Get("/backups/{id}/text", byID(func(w http.ResponseWriter, r *http.Request, id int64) {
		from, limit := 1, 2000
		q := r.URL.Query()
		if q.Has("from") {
			from, _ = strconv.Atoi(q.Get("from"))
		}
		if q.Has("limit") {
			limit, _ = strconv.Atoi(q.Get("limit"))
		}
		result, err := svc.Text(r.Context(), id, from, limit)
		s.backupResponse(w, r, result, err)
	}))
	r.Post("/backups/{id}/release", byID(func(w http.ResponseWriter, r *http.Request, id int64) {
		ids, err := svc.Release(r.Context(), session(r).UserID, id)
		s.backupResponse(w, r, map[string]any{"released_ids": ids}, err)
	}))
	r.Post("/backups/{id}/mask", byID(func(w http.ResponseWriter, r *http.Request, id int64) {
		var body backup.Selection
		if !decode(w, r, &body) {
			return
		}
		result, err := svc.Mask(r.Context(), session(r).UserID, id, body)
		s.backupResponse(w, r, result, err)
	}))
	r.Post("/backups/{id}/dismiss", byID(func(w http.ResponseWriter, r *http.Request, id int64) {
		var body backup.Selection
		if !decode(w, r, &body) {
			return
		}
		result, err := svc.Dismiss(r.Context(), session(r).UserID, id, body)
		s.backupResponse(w, r, result, err)
	}))
	r.Get("/backups/{id}/diff", byID(func(w http.ResponseWriter, r *http.Request, id int64) {
		var against int64
		if q := r.URL.Query(); q.Has("against") {
			n, err := strconv.ParseInt(q.Get("against"), 10, 64)
			if err != nil || n <= 0 {
				writeError(w, 422, "versao_invalida", "Escolha uma versão válida para comparar.")
				return
			}
			against = n
		}
		result, err := svc.Compare(r.Context(), id, against)
		s.backupResponse(w, r, result, err)
	}))
}

func (s *Server) backupResponse(w http.ResponseWriter, r *http.Request, result any, err error) {
	var file importtext.Rejection
	var invalid backup.Invalid
	var pg *pgconn.PgError
	var size *http.MaxBytesError
	switch {
	case errors.As(err, &size):
		writeError(w, 422, string(importtext.TooLarge), importtext.TooLarge.Error())
	case errors.As(err, &file):
		writeError(w, 422, string(file), file.Error())
	case errors.As(err, &invalid):
		writeError(w, 422, "dados_invalidos", invalid.Error())
	case errors.As(err, &pg) && pg.Code == "23503":
		writeError(w, 422, "referencia_invalida", "Confira o equipamento e o local escolhidos.")
	case err != nil:
		s.fail(w, r, err)
	case result == nil:
		w.WriteHeader(http.StatusNoContent)
	default:
		writeJSON(w, http.StatusOK, result)
	}
}

// Stream the one allowed file. Never spool an unencrypted upload to disk.
func readBackup(w http.ResponseWriter, r *http.Request, limit int64) (string, []byte, *int64, error) {
	const invalid = backup.Invalid("Envie um arquivo de texto no campo file e, se necessário, um equipamento em device_id.")
	r.Body = http.MaxBytesReader(w, r.Body, limit+(64<<10))
	reader, err := r.MultipartReader()
	if err != nil {
		return "", nil, nil, invalid
	}
	var name string
	var data []byte
	var device *int64
	for {
		part, err := reader.NextRawPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				return "", nil, nil, importtext.TooLarge
			}
			return "", nil, nil, invalid
		}
		switch part.FormName() {
		case "file":
			if name != "" || part.FileName() == "" {
				return "", nil, nil, invalid
			}
			name = part.FileName()
			data, err = io.ReadAll(io.LimitReader(part, limit+1))
			if int64(len(data)) > limit {
				return "", nil, nil, importtext.TooLarge
			}
			if err != nil {
				return "", nil, nil, invalid
			}
		case "device_id":
			buf, err := io.ReadAll(io.LimitReader(part, 32))
			if err != nil || device != nil {
				return "", nil, nil, invalid
			}
			id, err := strconv.ParseInt(string(buf), 10, 64)
			if err != nil || id <= 0 {
				return "", nil, nil, invalid
			}
			device = &id
		default:
			return "", nil, nil, invalid
		}
	}
	if name == "" {
		return "", nil, nil, invalid
	}
	return name, data, device, nil
}
