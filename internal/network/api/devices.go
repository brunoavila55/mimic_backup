package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"mimic/internal/network/audit"
	"mimic/internal/network/queue"
	"mimic/internal/network/store"
)

// Shared DTOs and helpers used across devices, topology, findings, and overview handlers.

type deviceRefJSON struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Role   string `json:"role"`
	Vendor string `json:"vendor"`
}

type deviceJSON struct {
	ID              int64      `json:"id"`
	Name            string     `json:"name"`
	Vendor          string     `json:"vendor"`
	Model           string     `json:"model"`
	OsVersion       string     `json:"os_version"`
	Serial          string     `json:"serial"`
	Hostname        string     `json:"hostname"`
	Role            string     `json:"role"`
	SiteID          *int64     `json:"site_id"`
	SiteName        *string    `json:"site_name"`
	Reading         string     `json:"reading"` // oculto when no AI may see it
	Coverage        int32      `json:"coverage"`
	OpenFindings    int32      `json:"open_findings"`
	WorstSeverity   *string    `json:"worst_severity"`
	LastBackupAt    *time.Time `json:"last_backup_at"`
	CurrentBackupID *int64     `json:"current_backup_id"`
	PathKind        *string    `json:"path_kind"`
	LinkCount       int32      `json:"link_count"`
	// How Mimic collects it by SSH. Null for a device added by hand.
	Collection *collectionJSON `json:"collection"`
}

type collectionJSON struct {
	NodeID       int64      `json:"node_id"`
	IP           string     `json:"ip"`
	Port         int32      `json:"port"`
	Tags         string     `json:"tags"`
	Status       string     `json:"status"` // falhou, pausado, sem_backup, atrasado or em_dia
	Error        string     `json:"error"`
	NextBackupAt *time.Time `json:"next_backup_at"`
	SnoozedUntil *time.Time `json:"snoozed_until"`
	// The last version that changed something. Null while nothing changed.
	ChangedAt *time.Time `json:"changed_at"`
	Additions int32      `json:"additions"`
	Deletions int32      `json:"deletions"`
}

// lateAfter is the same limit the overview of backups uses.
const lateAfter = 48 * time.Hour

func toCollectionJSON(r store.ListCollectionsRow, now time.Time) *collectionJSON {
	c := &collectionJSON{NodeID: r.NodeID, IP: r.Ip, Port: r.Port, Tags: r.Tags, Error: r.LastError, NextBackupAt: r.NextBackupAt, ChangedAt: r.ChangedAt, Additions: r.Additions, Deletions: r.Deletions}
	if r.AlertSnoozeUntil != nil && r.AlertSnoozeUntil.After(now) {
		c.SnoozedUntil = r.AlertSnoozeUntil
	}
	switch {
	case !r.Enabled:
		c.Status = "pausado"
	case r.LastStatus == "error":
		c.Status = "falhou"
	case r.LastBackupAt == nil:
		c.Status = "sem_backup"
	// A weekly backup is not late while its next run is still ahead.
	case now.Sub(*r.LastBackupAt) > lateAfter && (r.NextBackupAt == nil || r.NextBackupAt.Before(now)):
		c.Status = "atrasado"
	default:
		c.Status = "em_dia"
	}
	return c
}

// withCollection adds how each device is collected. The time of the last backup becomes the time
// Mimic last read the device, because a configuration that did not change creates no version.
func (s *Server) withCollection(ctx context.Context, deviceID *int64, devices ...*deviceJSON) error {
	rows, err := s.Q.ListCollections(ctx, deviceID)
	if err != nil {
		return err
	}
	byDevice := make(map[int64]store.ListCollectionsRow, len(rows))
	for _, r := range rows {
		byDevice[r.DeviceID] = r
	}
	now := time.Now()
	for _, d := range devices {
		if r, ok := byDevice[d.ID]; ok {
			d.Collection = toCollectionJSON(r, now)
			if r.LastBackupAt != nil {
				d.LastBackupAt = r.LastBackupAt
			}
		}
	}
	return nil
}

type devicePathJSON struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type deviceDetailJSON struct {
	deviceJSON
	NodeID    *int64           `json:"node_id"` // the Mimic node that sends its backups
	Addresses []string         `json:"addresses"`
	Paths     []devicePathJSON `json:"paths"`
	LiveQuery bool             `json:"live_query"` // the AI may write read commands
}

type backupSummaryJSON struct {
	ID             int64           `json:"id"`
	Device         *deviceRefJSON  `json:"device"`
	Version        int32           `json:"version"`
	Filename       string          `json:"filename"`
	Vendor         string          `json:"vendor"`
	Hostname       string          `json:"hostname"`
	UploadedByName string          `json:"uploaded_by_name"`
	UploadedAt     time.Time       `json:"uploaded_at"`
	LineCount      int32           `json:"line_count"`
	MCPLiberado    bool            `json:"mcp_liberado"`
	ReleasedAt     *time.Time      `json:"released_at"`
	MaskCount      int32           `json:"mask_count"`
	SuspicionCount int32           `json:"suspicion_count"`
	Hold           *string         `json:"hold"`
	Candidates     []deviceRefJSON `json:"candidates"`
}

type inventoryItemJSON struct {
	ID         int64           `json:"id"`
	Kind       string          `json:"kind"`
	Name       string          `json:"name"`
	Attributes json.RawMessage `json:"attributes"`
	Presumed   json.RawMessage `json:"presumed"`
	LineStart  int32           `json:"line_start"`
	LineEnd    int32           `json:"line_end"`
}

type siteJSON struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	DeviceCount int32  `json:"device_count"`
}

// nullableInt64 distinguishes an omitted JSON field from an explicit null or integer value.
type nullableInt64 struct {
	Set   bool
	Value *int64
}

func (n *nullableInt64) UnmarshalJSON(b []byte) error {
	n.Set = true
	if strings.TrimSpace(string(b)) == "null" {
		n.Value = nil
		return nil
	}
	var v int64
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	n.Value = &v
	return nil
}

func optStringPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func likePattern(q string) string {
	return "%" + likeEscaper.Replace(q) + "%"
}

func isUniquePgError(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

func validDeviceRole(role string) bool {
	switch role {
	case "core", "borda", "bng", "cgnat", "acesso", "olt", "switch", "cpe", "outro":
		return true
	}
	return false
}

func validReadingState(state string) bool {
	switch state {
	case "sem_backup", "aguardando_liberacao", "pendente", "lendo", "parcial", "lido", "oculto":
		return true
	}
	return false
}

func validInventoryKind(kind string) bool {
	switch kind {
	case "interface", "ip", "vlan", "rota", "peer_bgp", "ospf", "servico", "firewall", "outro":
		return true
	}
	return false
}

func validSeverity(sev string) bool {
	switch sev {
	case "critica", "alta", "media", "baixa", "info":
		return true
	}
	return false
}

func severityRank(sev string) int {
	switch sev {
	case "critica":
		return 1
	case "alta":
		return 2
	case "media":
		return 3
	case "baixa":
		return 4
	case "info":
		return 5
	default:
		return 99
	}
}

func severityFromRank(rank int32) *string {
	switch rank {
	case 1:
		s := "critica"
		return &s
	case 2:
		s := "alta"
		return &s
	case 3:
		s := "media"
		return &s
	case 4:
		s := "baixa"
		return &s
	case 5:
		s := "info"
		return &s
	default:
		return nil
	}
}

func toDeviceJSON(r store.ListDevicesRow) deviceJSON {
	return deviceJSON{
		ID:              r.ID,
		Name:            r.Name,
		Vendor:          r.Vendor,
		Model:           r.Model,
		OsVersion:       r.OsVersion,
		Serial:          r.Serial,
		Hostname:        r.Hostname,
		Role:            r.Role,
		SiteID:          r.SiteID,
		SiteName:        r.SiteName,
		Reading:         r.Reading,
		Coverage:        r.Coverage,
		OpenFindings:    r.OpenFindings,
		WorstSeverity:   optStringPtr(r.WorstSeverity),
		LastBackupAt:    r.LastBackupAt,
		CurrentBackupID: r.CurrentBackupID,
		PathKind:        optStringPtr(r.PathKind),
		LinkCount:       r.LinkCount,
	}
}

func toDeviceJSONFromGet(r store.GetDeviceEnrichedRow) deviceJSON {
	return deviceJSON{
		ID:              r.ID,
		Name:            r.Name,
		Vendor:          r.Vendor,
		Model:           r.Model,
		OsVersion:       r.OsVersion,
		Serial:          r.Serial,
		Hostname:        r.Hostname,
		Role:            r.Role,
		SiteID:          r.SiteID,
		SiteName:        r.SiteName,
		Reading:         r.Reading,
		Coverage:        r.Coverage,
		OpenFindings:    r.OpenFindings,
		WorstSeverity:   optStringPtr(r.WorstSeverity),
		LastBackupAt:    r.LastBackupAt,
		CurrentBackupID: r.CurrentBackupID,
		PathKind:        optStringPtr(r.PathKind),
		LinkCount:       r.LinkCount,
	}
}

// deviceRoutes registers devices, sites, inventory and configuration text. See docs/api.md.
func (s *Server) deviceRoutes(r chi.Router) {
	r.Get("/devices", s.listDevices)
	r.Post("/devices", s.createDevice)
	r.Post("/devices/site", s.setDevicesSite)
	r.Get("/devices/{id}", s.getDevice)
	r.Patch("/devices/{id}", s.updateDevice)
	r.Delete("/devices/{id}", s.deleteDevice)
	r.Put("/devices/{id}/live-query", s.setLiveQuery)
	r.Get("/devices/{id}/backups", s.listDeviceBackups)
	r.Get("/devices/{id}/inventory", s.listDeviceInventory)
	r.Get("/devices/{id}/interfaces", s.listDeviceInterfaces)

	r.Get("/sites", s.listSites)
	r.Post("/sites", s.createSite)
	r.Patch("/sites/{id}", s.updateSite)
	r.Delete("/sites/{id}", s.deleteSite)
}

func (s *Server) listDevices(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var p store.ListDevicesParams

	if v := strings.TrimSpace(q.Get("q")); v != "" {
		pat := likePattern(v)
		p.Q = &pat
	}
	if v := strings.TrimSpace(q.Get("site_id")); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusUnprocessableEntity, "local_invalido", "Informe um identificador numérico válido para site_id.")
			return
		}
		p.SiteID = &id
	}
	if v := strings.TrimSpace(q.Get("role")); v != "" {
		if !validDeviceRole(v) {
			writeError(w, http.StatusUnprocessableEntity, "funcao_invalida", "Função inválida. Escolha core, borda, bng, cgnat, acesso, olt, switch, cpe ou outro.")
			return
		}
		p.Role = &v
	}
	if v := strings.TrimSpace(q.Get("vendor")); v != "" {
		p.Vendor = &v
	}
	if v := strings.TrimSpace(q.Get("reading")); v != "" {
		if !validReadingState(v) {
			writeError(w, http.StatusUnprocessableEntity, "leitura_invalida", "Situação de leitura inválida. Escolha sem_backup, aguardando_liberacao, pendente, lendo, parcial, lido ou oculto.")
			return
		}
		p.Reading = &v
	}

	rows, err := s.Q.ListDevices(r.Context(), p)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	items := make([]deviceJSON, 0, len(rows))
	for _, row := range rows {
		items = append(items, toDeviceJSON(row))
	}
	refs := make([]*deviceJSON, len(items))
	for i := range items {
		refs[i] = &items[i]
	}
	if err := s.withCollection(r.Context(), nil, refs...); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) createDevice(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name      string `json:"name"`
		Role      string `json:"role"`
		Vendor    string `json:"vendor"`
		Model     string `json:"model"`
		OsVersion string `json:"os_version"`
		Serial    string `json:"serial"`
		Hostname  string `json:"hostname"`
		SiteID    *int64 `json:"site_id"`
		AIVisible bool   `json:"ai_visible"`
	}
	if !decode(w, r, &in) {
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		writeError(w, http.StatusUnprocessableEntity, "campo_obrigatorio", "Informe o nome do equipamento.")
		return
	}
	role := strings.TrimSpace(in.Role)
	if role == "" {
		role = "outro"
	}
	if !validDeviceRole(role) {
		writeError(w, http.StatusUnprocessableEntity, "funcao_invalida", "Função inválida. Escolha core, borda, bng, cgnat, acesso, olt, switch, cpe ou outro.")
		return
	}
	if in.SiteID != nil && *in.SiteID <= 0 {
		writeError(w, http.StatusUnprocessableEntity, "local_invalido", "Escolha um local válido ou deixe em branco.")
		return
	}

	var created store.Device
	var errSiteNotFound = errors.New("site not found")
	err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		q := s.Q.WithTx(tx)
		if in.SiteID != nil {
			ok, err := q.SiteExists(r.Context(), *in.SiteID)
			if err != nil {
				return err
			}
			if !ok {
				return errSiteNotFound
			}
		}
		var err error
		created, err = q.CreateDevice(r.Context(), store.CreateDeviceParams{
			Name:      name,
			Role:      role,
			Vendor:    strings.TrimSpace(in.Vendor),
			Model:     strings.TrimSpace(in.Model),
			OsVersion: strings.TrimSpace(in.OsVersion),
			Serial:    strings.TrimSpace(in.Serial),
			Hostname:  strings.TrimSpace(in.Hostname),
			SiteID:    in.SiteID,
			AiVisible: in.AIVisible,
		})
		if err != nil {
			return err
		}
		return audit.Log(r.Context(), q, actor(r), "equipamento_criado", created.Name, map[string]any{
			"id": created.ID, "role": created.Role, "ai_visible": created.AiVisible,
		})
	})
	if errors.Is(err, errSiteNotFound) {
		writeError(w, http.StatusUnprocessableEntity, "local_invalido", "O local escolhido não existe. Selecione outro ou deixe em branco.")
		return
	}
	if isUniquePgError(err) {
		writeError(w, http.StatusConflict, "equipamento_duplicado", "Já existe um equipamento com este nome. Use outro nome.")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}

	enriched, err := s.Q.GetDeviceEnriched(r.Context(), created.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toDeviceJSONFromGet(enriched))
}

func (s *Server) getDevice(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	dev, err := s.Q.GetDeviceEnriched(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	addrs, err := s.Q.ListDeviceAddresses(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	paths, err := s.Q.ListDevicePaths(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}

	addrStrs := make([]string, 0, len(addrs))
	for _, a := range addrs {
		addrStrs = append(addrStrs, a.String())
	}
	pathList := make([]devicePathJSON, 0, len(paths))
	for _, p := range paths {
		pathList = append(pathList, devicePathJSON{ID: p.ID, Name: p.Name, Kind: p.Kind})
	}
	device := toDeviceJSONFromGet(dev)
	if err := s.withCollection(r.Context(), &id, &device); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, deviceDetailJSON{
		deviceJSON: device, NodeID: dev.NodeID,
		Addresses: addrStrs,
		Paths:     pathList,
		LiveQuery: dev.LiveQuery,
	})
}

func (s *Server) updateDevice(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Name      *string       `json:"name"`
		Role      *string       `json:"role"`
		Vendor    *string       `json:"vendor"`
		Model     *string       `json:"model"`
		OsVersion *string       `json:"os_version"`
		Serial    *string       `json:"serial"`
		Hostname  *string       `json:"hostname"`
		SiteID    nullableInt64 `json:"site_id"`
		AIVisible *bool         `json:"ai_visible"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Name != nil && strings.TrimSpace(*in.Name) == "" {
		writeError(w, http.StatusUnprocessableEntity, "campo_obrigatorio", "O nome do equipamento não pode ficar vazio.")
		return
	}
	if in.Role != nil && !validDeviceRole(strings.TrimSpace(*in.Role)) {
		writeError(w, http.StatusUnprocessableEntity, "funcao_invalida", "Função inválida. Escolha core, borda, bng, cgnat, acesso, olt, switch, cpe ou outro.")
		return
	}
	if in.SiteID.Set && in.SiteID.Value != nil && *in.SiteID.Value <= 0 {
		writeError(w, http.StatusUnprocessableEntity, "local_invalido", "Escolha um local válido ou envie null para remover o local.")
		return
	}

	errSiteNotFound := errors.New("site not found")
	err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		q := s.Q.WithTx(tx)
		if in.AIVisible != nil {
			// No file may be released between the check and the change.
			if err := q.LockBackupChanges(r.Context()); err != nil {
				return err
			}
		}
		cur, err := q.GetDevice(r.Context(), id)
		if err != nil {
			return err
		}
		if in.SiteID.Set && in.SiteID.Value != nil {
			ok, err := q.SiteExists(r.Context(), *in.SiteID.Value)
			if err != nil {
				return err
			}
			if !ok {
				return errSiteNotFound
			}
		}

		p := store.UpdateDeviceParams{
			ID:        cur.ID,
			Name:      cur.Name,
			Role:      cur.Role,
			Vendor:    cur.Vendor,
			Model:     cur.Model,
			OsVersion: cur.OsVersion,
			Serial:    cur.Serial,
			Hostname:  cur.Hostname,
			SiteID:    cur.SiteID,
			AiVisible: cur.AiVisible,
		}
		if in.Name != nil {
			p.Name = strings.TrimSpace(*in.Name)
		}
		if in.Role != nil {
			p.Role = strings.TrimSpace(*in.Role)
		}
		if in.Vendor != nil {
			p.Vendor = strings.TrimSpace(*in.Vendor)
		}
		if in.Model != nil {
			p.Model = strings.TrimSpace(*in.Model)
		}
		if in.OsVersion != nil {
			p.OsVersion = strings.TrimSpace(*in.OsVersion)
		}
		if in.Serial != nil {
			p.Serial = strings.TrimSpace(*in.Serial)
		}
		if in.Hostname != nil {
			p.Hostname = strings.TrimSpace(*in.Hostname)
		}
		if in.SiteID.Set {
			p.SiteID = in.SiteID.Value
		}
		if in.AIVisible != nil {
			p.AiVisible = *in.AIVisible
		}

		updated, err := q.UpdateDevice(r.Context(), p)
		if err != nil {
			return err
		}
		if !updated.AiVisible && cur.AiVisible {
			if err := q.HoldHiddenBackups(r.Context()); err != nil {
				return err
			}
		}
		if updated.Role != cur.Role {
			if err := queue.Reprioritize(r.Context(), q); err != nil {
				return err
			}
		}
		return audit.Log(r.Context(), q, actor(r), "equipamento_atualizado", updated.Name, map[string]any{
			"id": updated.ID, "role": updated.Role, "ai_visible": updated.AiVisible,
		})
	})
	if errors.Is(err, errSiteNotFound) {
		writeError(w, http.StatusUnprocessableEntity, "local_invalido", "O local escolhido não existe. Selecione outro ou deixe em branco.")
		return
	}
	if isUniquePgError(err) {
		writeError(w, http.StatusConflict, "equipamento_duplicado", "Já existe um equipamento com este nome. Use outro nome.")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}

	enriched, err := s.Q.GetDeviceEnriched(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toDeviceJSONFromGet(enriched))
}

// setDevicesSite moves several devices to one site, or out of any site with null.
func (s *Server) setDevicesSite(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DeviceIDs []int64       `json:"device_ids"`
		SiteID    nullableInt64 `json:"site_id"`
	}
	if !decode(w, r, &in) {
		return
	}
	if len(in.DeviceIDs) == 0 {
		writeError(w, http.StatusUnprocessableEntity, "campo_obrigatorio", "Escolha pelo menos um equipamento.")
		return
	}
	if !in.SiteID.Set {
		writeError(w, http.StatusUnprocessableEntity, "campo_obrigatorio", "Escolha o local dos equipamentos.")
		return
	}
	errSiteNotFound := errors.New("site not found")
	var updated int64
	err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		q := s.Q.WithTx(tx)
		name := ""
		if in.SiteID.Value != nil {
			site, err := q.GetSite(r.Context(), *in.SiteID.Value)
			if errors.Is(err, pgx.ErrNoRows) {
				return errSiteNotFound
			}
			if err != nil {
				return err
			}
			name = site.Name
		}
		var err error
		updated, err = q.SetDevicesSite(r.Context(), store.SetDevicesSiteParams{SiteID: in.SiteID.Value, DeviceIds: in.DeviceIDs})
		if err != nil {
			return err
		}
		return audit.Log(r.Context(), q, actor(r), "local_definido", name, map[string]any{"device_ids": in.DeviceIDs})
	})
	if errors.Is(err, errSiteNotFound) {
		writeError(w, http.StatusUnprocessableEntity, "local_invalido", "O local escolhido não existe mais. Escolha outro.")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"updated": updated})
}

func (s *Server) deleteDevice(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	// Otherwise the synchronization would bring it back empty, without links and history.
	if cur, err := s.Q.GetDevice(r.Context(), id); err == nil && cur.NodeID != nil {
		writeError(w, http.StatusConflict, "vem_do_mimic", "O Mimic ainda coleta este equipamento por SSH. Apague a coleta primeiro.")
		return
	}
	err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		q := s.Q.WithTx(tx)
		cur, err := q.GetDevice(r.Context(), id)
		if err != nil {
			return err
		}
		if _, err := q.DeleteDevice(r.Context(), id); err != nil {
			return err
		}
		if err := queue.Reprioritize(r.Context(), q); err != nil {
			return err
		}
		return audit.Log(r.Context(), q, actor(r), "equipamento_removido", cur.Name, map[string]any{"id": id})
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listDeviceBackups(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.Q.GetDevice(r.Context(), id); err != nil {
		s.fail(w, r, err)
		return
	}
	rows, err := s.Q.ListDeviceBackups(r.Context(), &id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	items := make([]backupSummaryJSON, 0, len(rows))
	for _, b := range rows {
		var devRef *deviceRefJSON
		if b.DeviceID != nil {
			devRef = &deviceRefJSON{
				ID:     *b.DeviceID,
				Name:   b.DeviceName,
				Role:   b.DeviceRole,
				Vendor: b.DeviceVendor,
			}
		}
		var hold *string
		if !b.McpLiberado && b.AiVisible {
			var h string
			switch {
			case b.DeviceID == nil:
				h = "escolher_equipamento"
			case b.SuspicionCount > 0:
				h = "trecho_suspeito"
			default:
				h = "marca_nova"
			}
			hold = &h
		}
		items = append(items, backupSummaryJSON{
			ID:             b.ID,
			Device:         devRef,
			Version:        b.Version,
			Filename:       b.Filename,
			Vendor:         b.Vendor,
			Hostname:       b.Hostname,
			UploadedByName: b.UploadedByName,
			UploadedAt:     b.UploadedAt,
			LineCount:      b.LineCount,
			MCPLiberado:    b.McpLiberado,
			ReleasedAt:     b.ReleasedAt,
			MaskCount:      b.MaskCount,
			SuspicionCount: b.SuspicionCount,
			Hold:           hold,
			Candidates:     []deviceRefJSON{},
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) listDeviceInventory(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var kind *string
	if v := strings.TrimSpace(r.URL.Query().Get("kind")); v != "" {
		if !validInventoryKind(v) {
			writeError(w, http.StatusUnprocessableEntity, "tipo_invalido", "Tipo de inventário inválido. Escolha interface, ip, vlan, rota, peer_bgp, ospf, servico, firewall ou outro.")
			return
		}
		kind = &v
	}
	if _, err := s.Q.GetDevice(r.Context(), id); err != nil {
		s.fail(w, r, err)
		return
	}

	backupID, err := s.Q.GetCurrentBackupID(r.Context(), &id)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusOK, map[string]any{"backup_id": nil, "items": []inventoryItemJSON{}})
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}

	rows, err := s.Q.ListBackupInventory(r.Context(), store.ListBackupInventoryParams{
		BackupID: backupID,
		Kind:     kind,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	items := make([]inventoryItemJSON, 0, len(rows))
	for _, row := range rows {
		attrs := row.Attributes
		if len(attrs) == 0 {
			attrs = json.RawMessage("{}")
		}
		presumed := row.Presumed
		if len(presumed) == 0 {
			presumed = json.RawMessage("{}")
		}
		items = append(items, inventoryItemJSON{
			ID:         row.ID,
			Kind:       row.Kind,
			Name:       row.Name,
			Attributes: attrs,
			Presumed:   presumed,
			LineStart:  row.LineStart,
			LineEnd:    row.LineEnd,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"backup_id": backupID, "items": items})
}

func (s *Server) listDeviceInterfaces(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.Q.GetDevice(r.Context(), id); err != nil {
		s.fail(w, r, err)
		return
	}
	ifaces := []string{}
	backupID, err := s.Q.GetCurrentBackupID(r.Context(), &id)
	if err == nil {
		ifaces, err = s.Q.ListBackupInterfaces(r.Context(), backupID)
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		s.fail(w, r, err)
		return
	}
	// The ones read by SNMP are the names that bring the traffic to the map.
	ports, err := s.Q.DevicePorts(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for _, p := range ports {
		if !slices.Contains(ifaces, p.Name) {
			ifaces = append(ifaces, p.Name)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": ifaces})
}

func (s *Server) listSites(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Q.ListSites(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	items := make([]siteJSON, 0, len(rows))
	for _, row := range rows {
		items = append(items, siteJSON{ID: row.ID, Name: row.Name, DeviceCount: row.DeviceCount})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) createSite(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &in) {
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		writeError(w, http.StatusUnprocessableEntity, "campo_obrigatorio", "Informe o nome do local.")
		return
	}
	var created store.CreateSiteRow
	err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		q := s.Q.WithTx(tx)
		var err error
		created, err = q.CreateSite(r.Context(), name)
		if err != nil {
			return err
		}
		return audit.Log(r.Context(), q, actor(r), "local_criado", created.Name, map[string]any{"id": created.ID})
	})
	if isUniquePgError(err) {
		writeError(w, http.StatusConflict, "local_duplicado", "Já existe um local com este nome. Use outro nome.")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, siteJSON{ID: created.ID, Name: created.Name, DeviceCount: 0})
}

func (s *Server) updateSite(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &in) {
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		writeError(w, http.StatusUnprocessableEntity, "campo_obrigatorio", "Informe o nome do local.")
		return
	}
	err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		q := s.Q.WithTx(tx)
		updated, err := q.UpdateSite(r.Context(), store.UpdateSiteParams{ID: id, Name: name})
		if err != nil {
			return err
		}
		return audit.Log(r.Context(), q, actor(r), "local_atualizado", updated.Name, map[string]any{"id": updated.ID})
	})
	if isUniquePgError(err) {
		writeError(w, http.StatusConflict, "local_duplicado", "Já existe um local com este nome. Use outro nome.")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	row, err := s.Q.GetSite(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, siteJSON{ID: row.ID, Name: row.Name, DeviceCount: row.DeviceCount})
}

func (s *Server) deleteSite(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		q := s.Q.WithTx(tx)
		cur, err := q.GetSite(r.Context(), id)
		if err != nil {
			return err
		}
		if _, err := q.DeleteSite(r.Context(), id); err != nil {
			return err
		}
		return audit.Log(r.Context(), q, actor(r), "local_removido", cur.Name, map[string]any{"id": id})
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
