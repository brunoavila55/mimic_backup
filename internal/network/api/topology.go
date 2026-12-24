package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"mimic/internal/network/audit"
	"mimic/internal/network/store"
	"mimic/internal/network/topology"
)

type linkJSON struct {
	ID           int64         `json:"id"`
	DeviceA      deviceRefJSON `json:"device_a"`
	InterfaceA   string        `json:"interface_a"`
	DeviceB      deviceRefJSON `json:"device_b"`
	InterfaceB   string        `json:"interface_b"`
	Kind         string        `json:"kind"`
	Role         string        `json:"role"`
	CapacityMbps *int64        `json:"capacity_mbps"`
	Note         string        `json:"note"`
	Origin       string        `json:"origin"`
	Status       string        `json:"status"`
	Reason       string        `json:"reason"`
	UpdatedAt    time.Time     `json:"updated_at"`
}

type pathHopJSON struct {
	Position    int32         `json:"position"`
	Device      deviceRefJSON `json:"device"`
	LinkID      *int64        `json:"link_id"`
	MissingLink bool          `json:"missing_link"`
}

type pathJSON struct {
	ID       int64         `json:"id"`
	Name     string        `json:"name"`
	Kind     string        `json:"kind"`
	Position int32         `json:"position"`
	Note     string        `json:"note"`
	Hops     []pathHopJSON `json:"hops"`
}

type siteBriefJSON struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Limit of the map in each direction, the same as in the device_positions table.
const mapLimit = 20000

type positionJSON struct {
	DeviceID int64 `json:"device_id"`
	X        int32 `json:"x"`
	Y        int32 `json:"y"`
}

type mapJSON struct {
	Devices     []deviceJSON    `json:"devices"`
	Links       []linkJSON      `json:"links"`
	Paths       []pathJSON      `json:"paths"`
	Sites       []siteBriefJSON `json:"sites"`
	Positions   []positionJSON  `json:"positions"`
	UnlinkedIDs []int64         `json:"unlinked_ids"`
}

func (s *Server) topologyService() *topology.Service {
	return topology.New(s.DB)
}

// topologyRoutes registers links, suggestions, paths and the map. See docs/api.md.
func (s *Server) topologyRoutes(r chi.Router) {
	r.Get("/links", s.listLinks)
	r.Post("/links", s.createLink)
	r.Post("/links/suggest", s.suggestLinks)
	r.Patch("/links/{id}", s.updateLink)
	r.Delete("/links/{id}", s.deleteLink)
	r.Post("/links/{id}/confirm", s.confirmLink)
	r.Post("/links/{id}/reject", s.rejectLink)

	r.Get("/paths", s.listPaths)
	r.Post("/paths", s.createPath)
	r.Post("/paths/order", s.reorderPaths)
	r.Patch("/paths/{id}", s.updatePath)
	r.Delete("/paths/{id}", s.deletePath)

	r.Get("/map", s.getMap)
	r.Put("/map/positions/{id}", s.setMapPosition)
	r.Delete("/map/positions/{id}", s.clearMapPosition)
	r.Delete("/map/positions", s.clearMapPositions)
}

func toLinkJSON(r store.ListLinksDetailedRow) linkJSON {
	return linkJSON{
		ID:           r.ID,
		DeviceA:      deviceRefJSON{ID: r.DeviceAID, Name: r.DeviceAName, Role: r.DeviceARole, Vendor: r.DeviceAVendor},
		InterfaceA:   r.InterfaceA,
		DeviceB:      deviceRefJSON{ID: r.DeviceBID, Name: r.DeviceBName, Role: r.DeviceBRole, Vendor: r.DeviceBVendor},
		InterfaceB:   r.InterfaceB,
		Kind:         r.Kind,
		Role:         r.Role,
		CapacityMbps: r.CapacityMbps,
		Note:         r.Note,
		Origin:       r.Origin,
		Status:       r.Status,
		Reason:       r.Reason,
		UpdatedAt:    r.UpdatedAt,
	}
}

func toLinkJSONFromGet(r store.GetLinkDetailedRow) linkJSON {
	return linkJSON{
		ID:           r.ID,
		DeviceA:      deviceRefJSON{ID: r.DeviceAID, Name: r.DeviceAName, Role: r.DeviceARole, Vendor: r.DeviceAVendor},
		InterfaceA:   r.InterfaceA,
		DeviceB:      deviceRefJSON{ID: r.DeviceBID, Name: r.DeviceBName, Role: r.DeviceBRole, Vendor: r.DeviceBVendor},
		InterfaceB:   r.InterfaceB,
		Kind:         r.Kind,
		Role:         r.Role,
		CapacityMbps: r.CapacityMbps,
		Note:         r.Note,
		Origin:       r.Origin,
		Status:       r.Status,
		Reason:       r.Reason,
		UpdatedAt:    r.UpdatedAt,
	}
}

func (s *Server) topologyError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, topology.ErrSameDevice):
		writeError(w, http.StatusUnprocessableEntity, "mesmo_equipamento", "Escolha dois equipamentos diferentes para criar a ligação.")
	case errors.Is(err, topology.ErrDuplicateLink):
		writeError(w, http.StatusConflict, "ligacao_repetida", "Esta ligação já existe entre esses equipamentos com essas interfaces.")
	case errors.Is(err, topology.ErrLinkConfirmed):
		writeError(w, http.StatusConflict, "ligacao_confirmada", "Esta ligação já foi confirmada e não pode ser alterada por aqui.")
	case errors.Is(err, topology.ErrDuplicatePath):
		writeError(w, http.StatusConflict, "caminho_duplicado", "Já existe um caminho com este nome. Use outro nome.")
	case errors.Is(err, topology.ErrPathTooShort):
		writeError(w, http.StatusUnprocessableEntity, "caminho_curto", "Um caminho precisa de pelo menos dois equipamentos.")
	case errors.Is(err, topology.ErrConsecutiveDevice):
		writeError(w, http.StatusUnprocessableEntity, "equipamento_repetido", "Remova o equipamento repetido em passos seguidos do caminho.")
	case errors.Is(err, topology.ErrDeviceNotFound):
		writeError(w, http.StatusUnprocessableEntity, "equipamento_nao_encontrado", "Um dos equipamentos informados não existe. Atualize a lista e tente de novo.")
	case errors.Is(err, topology.ErrLinkNotFound):
		writeError(w, http.StatusNotFound, "nao_encontrado", "Esta ligação não existe mais. Atualize a página.")
	case errors.Is(err, topology.ErrPathNotFound):
		writeError(w, http.StatusNotFound, "nao_encontrado", "Este caminho não existe mais. Atualize a página.")
	case errors.Is(err, topology.ErrMissingName):
		writeError(w, http.StatusUnprocessableEntity, "campo_obrigatorio", "Informe um nome para o caminho.")
	case errors.Is(err, topology.ErrInvalidLinkKind):
		writeError(w, http.StatusUnprocessableEntity, "tipo_invalido", "Tipo de ligação inválido. Escolha fibra, radio, cabo, transporte, vpn ou outro.")
	case errors.Is(err, topology.ErrInvalidLinkRole):
		writeError(w, http.StatusUnprocessableEntity, "papel_invalido", "Papel de ligação inválido. Escolha principal, backup ou agregado.")
	case errors.Is(err, topology.ErrInvalidLinkOrigin):
		writeError(w, http.StatusUnprocessableEntity, "origem_invalida", "Origem de ligação inválida. Escolha usuario, claude_code ou deduzida.")
	case errors.Is(err, topology.ErrInvalidLinkStatus):
		writeError(w, http.StatusUnprocessableEntity, "situacao_invalida", "Situação de ligação inválida. Escolha confirmada, sugerida ou rejeitada.")
	case errors.Is(err, topology.ErrInvalidCapacity):
		writeError(w, http.StatusUnprocessableEntity, "capacidade_invalida", "Informe uma capacidade em Mbps maior que zero ou deixe em branco.")
	case errors.Is(err, topology.ErrInvalidPathKind):
		writeError(w, http.StatusUnprocessableEntity, "tipo_invalido", "Tipo de caminho inválido. Escolha principal ou reserva.")
	case errors.Is(err, topology.ErrInvalidOrder):
		writeError(w, http.StatusUnprocessableEntity, "ordem_invalida", "Envie uma lista de identificadores de caminhos sem repetições.")
	default:
		s.fail(w, r, err)
	}
}

func (s *Server) listLinks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	statuses := []string{}
	if raw := strings.TrimSpace(q.Get("status")); raw != "" {
		for _, tok := range strings.Split(raw, ",") {
			st := strings.TrimSpace(tok)
			if st == "" {
				continue
			}
			if !topology.ValidLinkStatus(st) {
				writeError(w, http.StatusUnprocessableEntity, "situacao_invalida", "Situação de ligação inválida. Escolha confirmada, sugerida ou rejeitada.")
				return
			}
			statuses = append(statuses, st)
		}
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
	rows, err := s.Q.ListLinksDetailed(r.Context(), store.ListLinksDetailedParams{
		Statuses: statuses,
		DeviceID: deviceID,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	items := make([]linkJSON, 0, len(rows))
	for _, row := range rows {
		items = append(items, toLinkJSON(row))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) createLink(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DeviceAID    int64  `json:"device_a_id"`
		DeviceBID    int64  `json:"device_b_id"`
		InterfaceA   string `json:"interface_a"`
		InterfaceB   string `json:"interface_b"`
		Kind         string `json:"kind"`
		Role         string `json:"role"`
		CapacityMbps *int64 `json:"capacity_mbps"`
		Note         string `json:"note"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.DeviceAID <= 0 || in.DeviceBID <= 0 {
		writeError(w, http.StatusUnprocessableEntity, "campo_obrigatorio", "Escolha os dois equipamentos da ligação.")
		return
	}
	created, err := s.topologyService().CreateLink(r.Context(), actor(r), topology.LinkInput{
		DeviceA:      in.DeviceAID,
		DeviceB:      in.DeviceBID,
		InterfaceA:   in.InterfaceA,
		InterfaceB:   in.InterfaceB,
		Kind:         in.Kind,
		Role:         in.Role,
		CapacityMbps: in.CapacityMbps,
		Note:         in.Note,
		Origin:       "usuario",
		Status:       "confirmada",
	})
	if err != nil {
		s.topologyError(w, r, err)
		return
	}
	detailed, err := s.Q.GetLinkDetailed(r.Context(), created.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toLinkJSONFromGet(detailed))
}

func (s *Server) updateLink(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		DeviceAID    *int64        `json:"device_a_id"`
		DeviceBID    *int64        `json:"device_b_id"`
		InterfaceA   *string       `json:"interface_a"`
		InterfaceB   *string       `json:"interface_b"`
		Kind         *string       `json:"kind"`
		Role         *string       `json:"role"`
		CapacityMbps nullableInt64 `json:"capacity_mbps"`
		Note         *string       `json:"note"`
	}
	if !decode(w, r, &in) {
		return
	}
	updated, err := s.topologyService().UpdateLink(r.Context(), actor(r), id, topology.LinkPatch{
		DeviceA:         in.DeviceAID,
		DeviceB:         in.DeviceBID,
		InterfaceA:      in.InterfaceA,
		InterfaceB:      in.InterfaceB,
		Kind:            in.Kind,
		Role:            in.Role,
		CapacityMbpsSet: in.CapacityMbps.Set,
		CapacityMbps:    in.CapacityMbps.Value,
		Note:            in.Note,
	})
	if err != nil {
		s.topologyError(w, r, err)
		return
	}
	detailed, err := s.Q.GetLinkDetailed(r.Context(), updated.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toLinkJSONFromGet(detailed))
}

func (s *Server) deleteLink(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if err := s.topologyService().DeleteLink(r.Context(), actor(r), id); err != nil {
		s.topologyError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) confirmLink(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	updated, err := s.topologyService().ConfirmLink(r.Context(), actor(r), id)
	if err != nil {
		s.topologyError(w, r, err)
		return
	}
	detailed, err := s.Q.GetLinkDetailed(r.Context(), updated.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toLinkJSONFromGet(detailed))
}

func (s *Server) rejectLink(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	updated, err := s.topologyService().RejectLink(r.Context(), actor(r), id)
	if err != nil {
		s.topologyError(w, r, err)
		return
	}
	detailed, err := s.Q.GetLinkDetailed(r.Context(), updated.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toLinkJSONFromGet(detailed))
}

func (s *Server) suggestLinks(w http.ResponseWriter, r *http.Request) {
	ports, err := s.IPAM.Ports(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	created, err := s.topologyService().Suggest(r.Context(), actor(r), ports)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"created": created})
}

func buildPathHopsJSON(rows []store.ListPathHopsRow) []pathHopJSON {
	out := make([]pathHopJSON, 0, len(rows))
	for i, h := range rows {
		out = append(out, pathHopJSON{
			Position:    h.Position,
			Device:      deviceRefJSON{ID: h.DeviceID, Name: h.DeviceName, Role: h.DeviceRole, Vendor: h.DeviceVendor},
			LinkID:      h.LinkID,
			MissingLink: i < len(rows)-1 && h.LinkID == nil,
		})
	}
	return out
}

func (s *Server) loadAllPaths(ctx context.Context) ([]pathJSON, error) {
	paths, err := s.Q.ListPaths(ctx)
	if err != nil {
		return nil, err
	}
	hops, err := s.Q.ListAllPathHops(ctx)
	if err != nil {
		return nil, err
	}
	hopsByPath := make(map[int64][]store.ListPathHopsRow, len(paths))
	for _, h := range hops {
		hopsByPath[h.PathID] = append(hopsByPath[h.PathID], store.ListPathHopsRow(h))
	}
	items := make([]pathJSON, 0, len(paths))
	for _, p := range paths {
		items = append(items, pathJSON{
			ID:       p.ID,
			Name:     p.Name,
			Kind:     p.Kind,
			Position: p.Position,
			Note:     p.Note,
			Hops:     buildPathHopsJSON(hopsByPath[p.ID]),
		})
	}
	return items, nil
}

func (s *Server) loadPath(ctx context.Context, p store.Path) (pathJSON, error) {
	hops, err := s.Q.ListPathHops(ctx, p.ID)
	if err != nil {
		return pathJSON{}, err
	}
	return pathJSON{
		ID:       p.ID,
		Name:     p.Name,
		Kind:     p.Kind,
		Position: p.Position,
		Note:     p.Note,
		Hops:     buildPathHopsJSON(hops),
	}, nil
}

func (s *Server) listPaths(w http.ResponseWriter, r *http.Request) {
	items, err := s.loadAllPaths(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) createPath(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name               string  `json:"name"`
		Kind               string  `json:"kind"`
		Note               string  `json:"note"`
		DeviceIDs          []int64 `json:"device_ids"`
		CreateMissingLinks bool    `json:"create_missing_links"`
	}
	if !decode(w, r, &in) {
		return
	}
	created, err := s.topologyService().CreatePath(r.Context(), actor(r), topology.PathInput{
		Name:               in.Name,
		Kind:               in.Kind,
		Note:               in.Note,
		DeviceIDs:          in.DeviceIDs,
		CreateMissingLinks: in.CreateMissingLinks,
		Origin:             "usuario",
	})
	if err != nil {
		s.topologyError(w, r, err)
		return
	}
	out, err := s.loadPath(r.Context(), created)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) updatePath(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Name               *string `json:"name"`
		Kind               *string `json:"kind"`
		Note               *string `json:"note"`
		DeviceIDs          []int64 `json:"device_ids"`
		CreateMissingLinks bool    `json:"create_missing_links"`
	}
	if !decode(w, r, &in) {
		return
	}
	updated, err := s.topologyService().UpdatePath(r.Context(), actor(r), id, topology.PathPatch{
		Name:               in.Name,
		Kind:               in.Kind,
		Note:               in.Note,
		DeviceIDs:          in.DeviceIDs,
		CreateMissingLinks: in.CreateMissingLinks,
		Origin:             "usuario",
	})
	if err != nil {
		s.topologyError(w, r, err)
		return
	}
	out, err := s.loadPath(r.Context(), updated)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) deletePath(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if err := s.topologyService().DeletePath(r.Context(), actor(r), id); err != nil {
		s.topologyError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) reorderPaths(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := s.topologyService().ReorderPaths(r.Context(), actor(r), in.IDs); err != nil {
		s.topologyError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) getMap(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	devRows, err := s.Q.ListDevices(ctx, store.ListDevicesParams{})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	linkRows, err := s.Q.ListLinksDetailed(ctx, store.ListLinksDetailedParams{})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	paths, err := s.loadAllPaths(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	siteRows, err := s.Q.ListSitesBrief(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}

	posRows, err := s.Q.ListDevicePositions(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}

	positions := make([]positionJSON, 0, len(posRows))
	for _, row := range posRows {
		positions = append(positions, positionJSON{DeviceID: row.DeviceID, X: row.X, Y: row.Y})
	}
	devices := make([]deviceJSON, 0, len(devRows))
	unlinked := make([]int64, 0)
	for _, row := range devRows {
		d := toDeviceJSON(row)
		devices = append(devices, d)
		if d.LinkCount == 0 {
			unlinked = append(unlinked, d.ID)
		}
	}
	links := make([]linkJSON, 0, len(linkRows))
	for _, row := range linkRows {
		links = append(links, toLinkJSON(row))
	}
	sites := make([]siteBriefJSON, 0, len(siteRows))
	for _, row := range siteRows {
		sites = append(sites, siteBriefJSON{ID: row.ID, Name: row.Name})
	}

	writeJSON(w, http.StatusOK, mapJSON{
		Devices:     devices,
		Links:       links,
		Paths:       paths,
		Sites:       sites,
		Positions:   positions,
		UnlinkedIDs: unlinked,
	})
}

func (s *Server) setMapPosition(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		X *int32 `json:"x"`
		Y *int32 `json:"y"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.X == nil || in.Y == nil || max(*in.X, *in.Y) > mapLimit || min(*in.X, *in.Y) < -mapLimit {
		writeError(w, http.StatusUnprocessableEntity, "posicao_invalida", "Esta posição fica fora do mapa. Solte o equipamento mais perto dos outros.")
		return
	}
	err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		q := s.Q.WithTx(tx)
		dev, err := q.GetDevice(r.Context(), id)
		if err != nil {
			return err
		}
		if err := q.SetDevicePosition(r.Context(), store.SetDevicePositionParams{DeviceID: id, X: *in.X, Y: *in.Y}); err != nil {
			return err
		}
		return audit.Log(r.Context(), q, actor(r), "posicao_definida", dev.Name, map[string]any{"id": id})
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) clearMapPosition(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		q := s.Q.WithTx(tx)
		dev, err := q.GetDevice(r.Context(), id)
		if err != nil {
			return err
		}
		n, err := q.DeleteDevicePosition(r.Context(), id)
		if err != nil || n == 0 {
			return err
		}
		return audit.Log(r.Context(), q, actor(r), "posicao_removida", dev.Name, map[string]any{"id": id})
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) clearMapPositions(w http.ResponseWriter, r *http.Request) {
	err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		q := s.Q.WithTx(tx)
		n, err := q.DeleteAllDevicePositions(r.Context())
		if err != nil || n == 0 {
			return err
		}
		return audit.Log(r.Context(), q, actor(r), "mapa_reorganizado", "", map[string]any{"count": n})
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
