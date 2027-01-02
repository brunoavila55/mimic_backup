//nolint:misspell // Portuguese domain values.
package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"mimic/internal/network/audit"
	"mimic/internal/network/backup"
	"mimic/internal/network/store"
)

const maxChangedLines = 60

type caseJSON struct {
	ID          int64           `json:"id"`
	Problem     string          `json:"problem"`
	Since       string          `json:"since"`
	Status      string          `json:"status"`
	Active      bool            `json:"active"` // an AI is working on it right now
	Cause       string          `json:"cause"`
	HasFix      bool            `json:"has_fix"`
	AskedBy     string          `json:"asked_by"`
	Provider    string          `json:"provider"`
	Devices     []deviceRefJSON `json:"devices"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
	ConcludedAt *time.Time      `json:"concluded_at"`
}

type caseCheckJSON struct {
	ID     int64     `json:"id"`
	Device string    `json:"device"`
	Kind   string    `json:"kind"`
	Target string    `json:"target"`
	Failed bool      `json:"failed"`
	Result string    `json:"result"`
	Alert  bool      `json:"alert"`
	At     time.Time `json:"at"`
}

type changedLineJSON struct {
	Op   string `json:"op"`
	Text string `json:"text"`
}

type caseEvidenceJSON struct {
	ID          int64              `json:"id"`
	Device      deviceRefJSON      `json:"device"`
	BackupID    int64              `json:"backup_id"`
	Version     int32              `json:"version"`
	BaseVersion *int32             `json:"base_version"`
	LineStart   *int32             `json:"line_start"`
	LineEnd     *int32             `json:"line_end"`
	Note        string             `json:"note"`
	Excerpt     *configExcerptJSON `json:"excerpt"`
	Changes     []changedLineJSON  `json:"changes"`
	More        int                `json:"more"` // changed lines left out
}

type caseDetailJSON struct {
	caseJSON
	Explanation    string             `json:"explanation"`
	Confidence     string             `json:"confidence"`
	FixCommands    string             `json:"fix_commands"`
	UndoCommands   string             `json:"undo_commands"`
	FixNotes       string             `json:"fix_notes"`
	AccessRisk     bool               `json:"access_risk"`
	AccessRiskNote string             `json:"access_risk_note"`
	NotVerified    string             `json:"not_verified"`
	StatusNote     string             `json:"status_note"`
	StatusByName   *string            `json:"status_by_name"`
	StatusAt       *time.Time         `json:"status_at"`
	Checks         []caseCheckJSON    `json:"checks"`
	Evidences      []caseEvidenceJSON `json:"evidences"`
}

// caseRoutes registers the problems investigated by the AI. Only a person closes them.
func (s *Server) caseRoutes(r chi.Router) {
	r.Get("/cases", s.listCases)
	r.Get("/cases/{id}", s.getCase)
	r.Post("/cases/{id}/status", s.setCaseStatus)
}

func (s *Server) caseDevices(ctx context.Context, ids []int64) (map[int64][]deviceRefJSON, error) {
	rows, err := s.Q.ListCaseDevices(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[int64][]deviceRefJSON, len(ids))
	for _, id := range ids {
		out[id] = []deviceRefJSON{}
	}
	for _, d := range rows {
		out[d.CaseID] = append(out[d.CaseID], deviceRefJSON{ID: d.ID, Name: d.Name, Role: d.Role, Vendor: d.Vendor})
	}
	return out, nil
}

func (s *Server) listCases(w http.ResponseWriter, r *http.Request) {
	var device *int64
	if raw := r.URL.Query().Get("device_id"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusUnprocessableEntity, "equipamento_invalido", "Informe um identificador numérico válido para device_id.")
			return
		}
		device = &id
	}
	rows, err := s.Q.ListCases(r.Context(), device)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	ids := make([]int64, len(rows))
	for i, c := range rows {
		ids[i] = c.ID
	}
	devices, err := s.caseDevices(r.Context(), ids)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	items := make([]caseJSON, len(rows))
	for i, c := range rows {
		items[i] = caseJSON{c.ID, c.Problem, c.Since, c.Status, c.Active, c.Cause, c.HasFix, c.AskedBy, c.Provider, devices[c.ID], c.CreatedAt, c.UpdatedAt, c.ConcludedAt}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) loadCase(ctx context.Context, id int64) (caseDetailJSON, error) {
	var out caseDetailJSON
	c, err := s.Q.GetCase(ctx, id)
	if err != nil {
		return out, err
	}
	devices, err := s.caseDevices(ctx, []int64{id})
	if err != nil {
		return out, err
	}
	checks, err := s.Q.ListCaseChecks(ctx, id)
	if err != nil {
		return out, err
	}
	evidences, err := s.Q.ListCaseEvidences(ctx, id)
	if err != nil {
		return out, err
	}
	out = caseDetailJSON{
		caseJSON:    caseJSON{c.ID, c.Problem, c.Since, c.Status, c.Active, c.Cause, c.FixCommands != "", c.AskedBy, c.Provider, devices[id], c.CreatedAt, c.UpdatedAt, c.ConcludedAt},
		Explanation: c.Explanation, Confidence: c.Confidence, FixCommands: c.FixCommands, UndoCommands: c.UndoCommands, FixNotes: c.FixNotes,
		AccessRisk: c.AccessRisk, AccessRiskNote: c.AccessRiskNote, NotVerified: c.NotVerified,
		StatusNote: c.StatusNote, StatusByName: c.StatusByName, StatusAt: c.StatusAt,
		Checks: make([]caseCheckJSON, len(checks)), Evidences: make([]caseEvidenceJSON, len(evidences)),
	}
	for i, k := range checks {
		out.Checks[i] = caseCheckJSON{k.ID, k.DeviceName, k.Kind, k.Target, k.Failed, k.Result, k.Alert, k.At}
	}
	for i, e := range evidences {
		x := caseEvidenceJSON{
			ID: e.ID, Device: deviceRefJSON{ID: e.DeviceID, Name: e.DeviceName, Role: e.DeviceRole, Vendor: e.DeviceVendor},
			BackupID: e.BackupID, Version: e.Version, BaseVersion: e.BaseVersion, LineStart: e.LineStart, LineEnd: e.LineEnd, Note: e.Note, Changes: []changedLineJSON{},
		}
		if e.BaseText != nil {
			x.Changes, x.More = changedLines(*e.BaseText, e.MaskedText)
		} else if e.LineStart != nil && e.LineEnd != nil {
			excerpt := buildExcerpt(e.MaskedText, e.LineCount, *e.LineStart, *e.LineEnd)
			x.Excerpt = &excerpt
		}
		out.Evidences[i] = x
	}
	return out, nil
}

// changedLines lists only what was removed and added, from the masked texts.
func changedLines(before, after string) ([]changedLineJSON, int) {
	lines, more := []changedLineJSON{}, 0
	for _, h := range backup.Diff(strings.Split(before, "\n"), strings.Split(after, "\n"), 0) {
		for _, l := range h.Lines {
			switch {
			case l.Op == " ":
			case len(lines) == maxChangedLines:
				more++
			default:
				lines = append(lines, changedLineJSON{l.Op, l.Text})
			}
		}
	}
	return lines, more
}

func (s *Server) getCase(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		s.sendCase(w, r, id)
	}
}

func (s *Server) sendCase(w http.ResponseWriter, r *http.Request, id int64) {
	out, err := s.loadCase(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// setCaseStatus closes a case or opens it again. "aberto" goes back to where the case was.
func (s *Server) setCaseStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	switch {
	case in.Status != "resolvido" && in.Status != "descartado" && in.Status != "aberto":
		writeError(w, http.StatusUnprocessableEntity, "status_invalido", "Situação inválida. Escolha resolvido, descartado ou aberto.")
		return
	case in.Status == "descartado" && in.Note == "":
		writeError(w, http.StatusUnprocessableEntity, "motivo_obrigatorio", "Diga em poucas palavras por que não era isso. A IA lê o motivo e não repete a conclusão.")
		return
	case utf8.RuneCountInString(in.Note) > 300:
		writeError(w, http.StatusUnprocessableEntity, "motivo_longo", "Resuma o motivo em até 300 caracteres.")
		return
	}
	user := session(r).UserID
	err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		q := s.Q.WithTx(tx)
		before, err := q.CaseLock(r.Context(), id)
		if err != nil {
			return err
		}
		status := in.Status
		if status == "aberto" {
			c, err := q.GetCase(r.Context(), id)
			if err != nil {
				return err
			}
			status = "investigando"
			if c.ConcludedAt != nil {
				status = "aguardando"
			}
		}
		if err := q.SetCaseStatus(r.Context(), store.SetCaseStatusParams{ID: id, Status: status, StatusNote: in.Note, StatusBy: &user}); err != nil {
			return err
		}
		return audit.Log(r.Context(), q, actor(r), "caso_status_alterado", strconv.FormatInt(id, 10), map[string]any{"de": before, "para": status})
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.sendCase(w, r, id)
}
