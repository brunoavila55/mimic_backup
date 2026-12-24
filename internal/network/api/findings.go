package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"mimic/internal/network/audit"
	"mimic/internal/network/store"
)

const (
	findingsPageSize = 50
	excerptContext   = 3
	excerptMaxLines  = 60
)

type severityCountsJSON struct {
	Critica int32 `json:"critica"`
	Alta    int32 `json:"alta"`
	Media   int32 `json:"media"`
	Baixa   int32 `json:"baixa"`
	Info    int32 `json:"info"`
}

type findingJSON struct {
	ID         int64           `json:"id"`
	Title      string          `json:"title"`
	Severity   string          `json:"severity"`
	Category   string          `json:"category"`
	Confidence string          `json:"confidence"`
	Status     string          `json:"status"`
	AccessRisk bool            `json:"access_risk"`
	Devices    []deviceRefJSON `json:"devices"`
	SiteNames  []string        `json:"site_names"`
	CreatedAt  time.Time       `json:"created_at"`
	UpdatedAt  time.Time       `json:"updated_at"`
}

type configExcerptJSON struct {
	From  int      `json:"from"`
	Lines []string `json:"lines"`
}

type configEvidenceJSON struct {
	ID            int64             `json:"id"`
	Kind          string            `json:"kind"`
	Device        *deviceRefJSON    `json:"device"`
	BackupID      int64             `json:"backup_id"`
	BackupVersion int32             `json:"backup_version"`
	IsCurrent     bool              `json:"is_current"`
	LineStart     int32             `json:"line_start"`
	LineEnd       int32             `json:"line_end"`
	Note          string            `json:"note"`
	Excerpt       configExcerptJSON `json:"excerpt"`
}

type logRecordJSON struct {
	At       string `json:"at"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

type logEvidenceJSON struct {
	ID      int64           `json:"id"`
	Kind    string          `json:"kind"`
	Device  *deviceRefJSON  `json:"device"`
	Note    string          `json:"note"`
	Records []logRecordJSON `json:"records"`
}

type findingDetailJSON struct {
	findingJSON
	Description    string     `json:"description"`
	Impact         string     `json:"impact"`
	FixCommands    string     `json:"fix_commands"`
	UndoCommands   string     `json:"undo_commands"`
	FixNotes       string     `json:"fix_notes"`
	AccessRiskNote string     `json:"access_risk_note"`
	StatusReason   string     `json:"status_reason"`
	StatusByName   *string    `json:"status_by_name"`
	StatusAt       *time.Time `json:"status_at"`
	PreviousStatus *string    `json:"previous_status"`
	CheckID        string     `json:"check_id"`
	Evidences      []any      `json:"evidences"`
}

type findingCursor struct {
	Rank      int32     `json:"r"`
	CreatedAt time.Time `json:"t"`
	ID        int64     `json:"i"`
}

func encodeFindingCursor(c findingCursor) string {
	raw, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeFindingCursor(token string) (findingCursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return findingCursor{}, err
	}
	var c findingCursor
	if err := json.Unmarshal(raw, &c); err != nil {
		return findingCursor{}, err
	}
	if c.Rank < 1 || c.Rank > 5 || c.ID <= 0 || c.CreatedAt.IsZero() {
		return findingCursor{}, errors.New("invalid cursor values")
	}
	return c, nil
}

func validFindingStatus(status string) bool {
	switch status {
	case "aberto", "confirmado", "falso_positivo", "risco_aceito", "resolvido":
		return true
	}
	return false
}

// findingRoutes registers findings and their status. See docs/api.md.
func (s *Server) findingRoutes(r chi.Router) {
	r.Get("/findings", s.listFindings)
	r.Get("/findings/{id}", s.getFinding)
	r.Post("/findings/{id}/status", s.setFindingStatus)
	r.Post("/findings/{id}/undo", s.undoFindingStatus)
}

func (s *Server) attachFindingDevices(ctx context.Context, ids []int64) (map[int64][]deviceRefJSON, map[int64][]string, error) {
	devMap := make(map[int64][]deviceRefJSON, len(ids))
	siteMap := make(map[int64][]string, len(ids))
	if len(ids) == 0 {
		return devMap, siteMap, nil
	}
	rows, err := s.Q.ListFindingDevices(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	siteSeen := make(map[int64]map[string]struct{}, len(ids))
	for _, r := range rows {
		devMap[r.FindingID] = append(devMap[r.FindingID], deviceRefJSON{
			ID:     r.ID,
			Name:   r.Name,
			Role:   r.Role,
			Vendor: r.Vendor,
		})
		if r.SiteName != nil && *r.SiteName != "" {
			if siteSeen[r.FindingID] == nil {
				siteSeen[r.FindingID] = map[string]struct{}{}
			}
			if _, ok := siteSeen[r.FindingID][*r.SiteName]; !ok {
				siteSeen[r.FindingID][*r.SiteName] = struct{}{}
				siteMap[r.FindingID] = append(siteMap[r.FindingID], *r.SiteName)
			}
		}
	}
	for fid := range siteMap {
		sort.Strings(siteMap[fid])
	}
	return devMap, siteMap, nil
}

func (s *Server) listFindings(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	severities := []string{}
	if raw := strings.TrimSpace(q.Get("severity")); raw != "" {
		for _, tok := range strings.Split(raw, ",") {
			sv := strings.TrimSpace(tok)
			if sv == "" {
				continue
			}
			if !validSeverity(sv) {
				writeError(w, http.StatusUnprocessableEntity, "severidade_invalida", "Severidade inválida. Escolha critica, alta, media, baixa ou info.")
				return
			}
			severities = append(severities, sv)
		}
	}
	statuses := []string{}
	if raw := strings.TrimSpace(q.Get("status")); raw != "" {
		for _, tok := range strings.Split(raw, ",") {
			st := strings.TrimSpace(tok)
			if st == "" {
				continue
			}
			if !validFindingStatus(st) {
				writeError(w, http.StatusUnprocessableEntity, "status_invalido", "Situação inválida. Escolha aberto, confirmado, falso_positivo, risco_aceito ou resolvido.")
				return
			}
			statuses = append(statuses, st)
		}
	}
	var siteID *int64
	if raw := strings.TrimSpace(q.Get("site_id")); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusUnprocessableEntity, "local_invalido", "Informe um identificador numérico válido para site_id.")
			return
		}
		siteID = &id
	}
	var deviceID *int64
	if raw := strings.TrimSpace(q.Get("device_id")); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusUnprocessableEntity, "equipamento_invalido", "Informe um identificador numérico válido para device_id.")
			return
		}
		deviceID = &id
	}
	var category *string
	if raw := strings.TrimSpace(q.Get("category")); raw != "" {
		category = &raw
	}
	var qPat *string
	if raw := strings.TrimSpace(q.Get("q")); raw != "" {
		p := likePattern(raw)
		qPat = &p
	}

	params := store.ListFindingsParams{
		Limit:      findingsPageSize + 1,
		Severities: severities,
		Statuses:   statuses,
		SiteID:     siteID,
		DeviceID:   deviceID,
		Category:   category,
		Q:          qPat,
	}
	if raw := strings.TrimSpace(q.Get("cursor")); raw != "" {
		cur, err := decodeFindingCursor(raw)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, "cursor_invalido", "O cursor de paginação é inválido. Recarregue a lista desde o início.")
			return
		}
		params.CursorRank = &cur.Rank
		params.CursorCreatedAt = &cur.CreatedAt
		params.CursorID = &cur.ID
	}

	ctx := r.Context()
	rows, err := s.Q.ListFindings(ctx, params)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	countRows, err := s.Q.CountFindingsBySeverity(ctx, store.CountFindingsBySeverityParams{
		Statuses: statuses,
		SiteID:   siteID,
		DeviceID: deviceID,
		Category: category,
		Q:        qPat,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}

	var nextCursor *string
	if len(rows) > findingsPageSize {
		rows = rows[:findingsPageSize]
		last := rows[len(rows)-1]
		tok := encodeFindingCursor(findingCursor{
			Rank:      last.SevRank,
			CreatedAt: last.CreatedAt.UTC(),
			ID:        last.ID,
		})
		nextCursor = &tok
	}

	ids := make([]int64, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	devMap, siteMap, err := s.attachFindingDevices(ctx, ids)
	if err != nil {
		s.fail(w, r, err)
		return
	}

	items := make([]findingJSON, 0, len(rows))
	for _, row := range rows {
		devs := devMap[row.ID]
		if devs == nil {
			devs = []deviceRefJSON{}
		}
		sites := siteMap[row.ID]
		if sites == nil {
			sites = []string{}
		}
		items = append(items, findingJSON{
			ID:         row.ID,
			Title:      row.Title,
			Severity:   row.Severity,
			Category:   row.Category,
			Confidence: row.Confidence,
			Status:     row.Status,
			AccessRisk: row.AccessRisk,
			Devices:    devs,
			SiteNames:  sites,
			CreatedAt:  row.CreatedAt,
			UpdatedAt:  row.UpdatedAt,
		})
	}

	var counts severityCountsJSON
	bySev := make(map[string]int32, len(countRows))
	for _, cr := range countRows {
		bySev[cr.Severity] = cr.Total
		switch cr.Severity {
		case "critica":
			counts.Critica = cr.Total
		case "alta":
			counts.Alta = cr.Total
		case "media":
			counts.Media = cr.Total
		case "baixa":
			counts.Baixa = cr.Total
		case "info":
			counts.Info = cr.Total
		}
	}

	var total int32
	if len(severities) == 0 {
		total = counts.Critica + counts.Alta + counts.Media + counts.Baixa + counts.Info
	} else {
		seen := make(map[string]struct{}, len(severities))
		for _, sv := range severities {
			if _, ok := seen[sv]; !ok {
				seen[sv] = struct{}{}
				total += bySev[sv]
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"items":       items,
		"next_cursor": nextCursor,
		"total":       total,
		"counts":      counts,
	})
}

func buildExcerpt(maskedText string, lineCount, lineStart, lineEnd int32) configExcerptJSON {
	if lineCount <= 0 || maskedText == "" {
		return configExcerptJSON{From: 1, Lines: []string{}}
	}
	all := strings.Split(maskedText, "\n")
	total := len(all)
	from := int(lineStart) - excerptContext
	if from < 1 {
		from = 1
	}
	to := int(lineEnd) + excerptContext
	if to > total {
		to = total
	}
	if to-from+1 > excerptMaxLines {
		to = from + excerptMaxLines - 1
	}
	if from > total || to < from {
		return configExcerptJSON{From: from, Lines: []string{}}
	}
	out := make([]string, to-from+1)
	copy(out, all[from-1:to])
	return configExcerptJSON{From: from, Lines: out}
}

func (s *Server) loadFindingDetail(ctx context.Context, id int64) (findingDetailJSON, error) {
	row, err := s.Q.GetFindingDetail(ctx, id)
	if err != nil {
		return findingDetailJSON{}, err
	}
	devMap, siteMap, err := s.attachFindingDevices(ctx, []int64{id})
	if err != nil {
		return findingDetailJSON{}, err
	}
	evRows, err := s.Q.ListFindingEvidences(ctx, id)
	if err != nil {
		return findingDetailJSON{}, err
	}

	devs := devMap[id]
	if devs == nil {
		devs = []deviceRefJSON{}
	}
	sites := siteMap[id]
	if sites == nil {
		sites = []string{}
	}

	evidences := make([]any, 0, len(evRows))
	for _, ev := range evRows {
		var devRef *deviceRefJSON
		if ev.RefDeviceID > 0 {
			devRef = &deviceRefJSON{
				ID:     ev.RefDeviceID,
				Name:   ev.RefDeviceName,
				Role:   ev.RefDeviceRole,
				Vendor: ev.RefDeviceVendor,
			}
		}
		if ev.Kind == "config" {
			var backupID int64
			if ev.BackupID != nil {
				backupID = *ev.BackupID
			}
			var version, lineCount, lineStart, lineEnd int32
			if ev.BackupVersion != nil {
				version = *ev.BackupVersion
			}
			if ev.BackupLineCount != nil {
				lineCount = *ev.BackupLineCount
			}
			if ev.LineStart != nil {
				lineStart = *ev.LineStart
			}
			if ev.LineEnd != nil {
				lineEnd = *ev.LineEnd
			}
			var masked string
			if ev.BackupMaskedText != nil {
				masked = *ev.BackupMaskedText
			}
			evidences = append(evidences, configEvidenceJSON{
				ID:            ev.ID,
				Kind:          "config",
				Device:        devRef,
				BackupID:      backupID,
				BackupVersion: version,
				IsCurrent:     ev.BackupIsCurrent,
				LineStart:     lineStart,
				LineEnd:       lineEnd,
				Note:          ev.Note,
				Excerpt:       buildExcerpt(masked, lineCount, lineStart, lineEnd),
			})
			continue
		}

		records := []logRecordJSON{}
		if len(ev.LogCopy) > 0 {
			_ = json.Unmarshal(ev.LogCopy, &records)
			if records == nil {
				records = []logRecordJSON{}
			}
		}
		evidences = append(evidences, logEvidenceJSON{
			ID:      ev.ID,
			Kind:    "log",
			Device:  devRef,
			Note:    ev.Note,
			Records: records,
		})
	}

	return findingDetailJSON{
		findingJSON: findingJSON{
			ID:         row.ID,
			Title:      row.Title,
			Severity:   row.Severity,
			Category:   row.Category,
			Confidence: row.Confidence,
			Status:     row.Status,
			AccessRisk: row.AccessRisk,
			Devices:    devs,
			SiteNames:  sites,
			CreatedAt:  row.CreatedAt,
			UpdatedAt:  row.UpdatedAt,
		},
		Description:    row.Description,
		Impact:         row.Impact,
		FixCommands:    row.FixCommands,
		UndoCommands:   row.UndoCommands,
		FixNotes:       row.FixNotes,
		AccessRiskNote: row.AccessRiskNote,
		StatusReason:   row.StatusReason,
		StatusByName:   row.StatusByName,
		StatusAt:       row.StatusAt,
		PreviousStatus: row.PreviousStatus,
		CheckID:        row.CheckID,
		Evidences:      evidences,
	}, nil
}

func (s *Server) getFinding(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	detail, err := s.loadFindingDetail(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) setFindingStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	}
	if !decode(w, r, &in) {
		return
	}
	status := strings.TrimSpace(in.Status)
	if !validFindingStatus(status) {
		writeError(w, http.StatusUnprocessableEntity, "status_invalido", "Situação inválida. Escolha aberto, confirmado, falso_positivo, risco_aceito ou resolvido.")
		return
	}
	reason := strings.TrimSpace(in.Reason)
	if (status == "falso_positivo" || status == "risco_aceito") && reason == "" {
		writeError(w, http.StatusUnprocessableEntity, "motivo_obrigatorio", "Informe um motivo curto para marcar como falso positivo ou risco aceito.")
		return
	}

	userID := session(r).UserID
	err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		q := s.Q.WithTx(tx)
		cur, err := q.GetFindingStatusForUpdate(r.Context(), id)
		if err != nil {
			return err
		}
		if err := q.SetFindingStatus(r.Context(), store.SetFindingStatusParams{
			ID:           id,
			Status:       status,
			StatusReason: reason,
			StatusBy:     &userID,
		}); err != nil {
			return err
		}
		return audit.Log(r.Context(), q, actor(r), "achado_status_alterado", strconv.FormatInt(id, 10), map[string]any{
			"de": cur.Status, "para": status, "motivo": reason,
		})
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	detail, err := s.loadFindingDetail(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) undoFindingStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	errNoHistory := errors.New("no previous status")
	userID := session(r).UserID
	err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		q := s.Q.WithTx(tx)
		cur, err := q.GetFindingStatusForUpdate(r.Context(), id)
		if err != nil {
			return err
		}
		if cur.PreviousStatus == nil || *cur.PreviousStatus == "" {
			return errNoHistory
		}
		if err := q.UndoFindingStatus(r.Context(), store.UndoFindingStatusParams{
			ID:       id,
			StatusBy: &userID,
		}); err != nil {
			return err
		}
		return audit.Log(r.Context(), q, actor(r), "achado_status_desfeito", strconv.FormatInt(id, 10), map[string]any{
			"de": cur.Status, "para": *cur.PreviousStatus,
		})
	})
	if errors.Is(err, errNoHistory) {
		writeError(w, http.StatusUnprocessableEntity, "sem_historico", "Este achado não tem uma situação anterior para desfazer.")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	detail, err := s.loadFindingDetail(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}
