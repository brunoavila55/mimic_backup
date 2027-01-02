package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"mimic/internal/network/audit"
	"mimic/internal/network/diagnostics"
	"mimic/internal/network/monitor"
	"mimic/internal/network/store"
	"mimic/internal/network/topology"
)

var mapShapes = []string{"retangulo", "capsula", "hexagono", "losango", "triangulo", "circulo", "seta", "nuvem", "cilindro", "escudo"}

const (
	gridLimit = 400 // the same as in the map_nodes table
	mapMost   = 300 // devices on one map
	waiting   = "aguardando"
)

// tvNodeJSON is all that an address without login shows about a device.
type tvNodeJSON struct {
	DeviceID  int64      `json:"device_id"`
	Name      string     `json:"name"`
	Role      string     `json:"role"`
	X         int32      `json:"x"`
	Y         int32      `json:"y"`
	Shape     string     `json:"shape"`
	State     string     `json:"state"`
	Since     *time.Time `json:"since"` // of this state
	LatencyMs *float32   `json:"latency_ms"`
}

type tvLineJSON struct {
	LinkID int64 `json:"link_id"`
	A      int64 `json:"a"`
	B      int64 `json:"b"`
	// Traffic in bits per second, when a person wants it on the map and there is a recent reading.
	Forth        *float32 `json:"ab_bps"`
	Back         *float32 `json:"ba_bps"`
	CapacityMbps *int64   `json:"capacity_mbps"`
	Numbers      bool     `json:"numbers"` // the map writes them beside the line
}

type mapNodeJSON struct {
	tvNodeJSON
	Root      bool   `json:"root"`
	Ping      bool   `json:"ping"`
	Address   string `json:"address"`
	Neighbors bool   `json:"neighbors"` // Mimic can ask it who is connected to it
}

type mapLineJSON struct {
	tvLineJSON
	InterfaceA string     `json:"interface_a"`
	InterfaceB string     `json:"interface_b"`
	Kind       string     `json:"kind"`
	Role       string     `json:"role"`
	Traffic    bool       `json:"traffic"`
	PortSpeed  int64      `json:"port_mbps"` // 0 without a reading
	Note       string     `json:"note"`
	SeenByA    *time.Time `json:"seen_by_a"`
	SeenByB    *time.Time `json:"seen_by_b"`
}

type drawnMapJSON struct {
	ID          int64         `json:"id"`
	Name        string        `json:"name"`
	Nodes       []mapNodeJSON `json:"nodes"`
	Lines       []mapLineJSON `json:"lines"`
	Undrawn     []mapLineJSON `json:"undrawn"` // links between these devices that are not on the map
	PingProblem bool          `json:"ping_problem"`
}

// mapRoutes registers the maps drawn by people, the pings and the addresses for a TV.
func (s *Server) mapRoutes(r chi.Router) {
	r.Get("/maps", s.listMaps)
	r.Post("/maps", s.createMap)
	r.Get("/maps/{id}", s.getDrawnMap)
	r.Patch("/maps/{id}", s.renameMap)
	r.Delete("/maps/{id}", s.deleteMap)
	r.Put("/maps/{id}/nodes", s.placeNodes)
	r.Delete("/maps/{id}/nodes/{device}", s.removeNode)
	r.Put("/maps/{id}/lines/{link}", s.drawLine)
	r.Patch("/maps/{id}/lines/{link}", s.setLineOptions)
	r.Delete("/maps/{id}/lines/{link}", s.eraseLine)
	r.Get("/maps/{id}/tv", s.listTVLinks)
	r.Post("/maps/{id}/tv", s.createTVLink)
	r.Delete("/maps/{id}/tv/{link}", s.deleteTVLink)

	r.Get("/devices/{id}/ping", s.getPing)
	r.Put("/devices/{id}/ping", s.setPing)
	r.Post("/devices/{id}/neighbors", s.readNeighbors)
}

func (s *Server) pingProblem() bool { return s.PingProblem != nil && s.PingProblem() != nil }

func (s *Server) loadMap(ctx context.Context, id int64) (drawnMapJSON, error) {
	m, err := s.Q.GetDrawnMap(ctx, id)
	if err != nil {
		return drawnMapJSON{}, err
	}
	nodes, err := s.Q.MapNodes(ctx, id)
	if err != nil {
		return drawnMapJSON{}, fmt.Errorf("read nodes: %w", err)
	}
	links, err := s.Q.MapLinks(ctx, id)
	if err != nil {
		return drawnMapJSON{}, fmt.Errorf("read links: %w", err)
	}
	out := drawnMapJSON{ID: m.ID, Name: m.Name, Nodes: make([]mapNodeJSON, 0, len(nodes)), Lines: []mapLineJSON{}, Undrawn: []mapLineJSON{}, PingProblem: s.pingProblem()}
	var pairs [][2]int64
	for _, l := range links {
		line := mapLineJSON{tvLineJSON: tvLineJSON{LinkID: l.ID, A: l.DeviceAID, B: l.DeviceBID}, InterfaceA: l.InterfaceA, InterfaceB: l.InterfaceB,
			Kind: l.Kind, Role: l.Role, Note: l.Note, SeenByA: l.SeenByA, SeenByB: l.SeenByB, Traffic: l.Traffic}
		line.flow(l)
		if !l.Drawn {
			out.Undrawn = append(out.Undrawn, line)
			continue
		}
		out.Lines = append(out.Lines, line)
		pairs = append(pairs, [2]int64{l.DeviceAID, l.DeviceBID})
	}
	graph := make([]monitor.Node, len(nodes))
	for i, n := range nodes {
		graph[i] = monitor.Node{ID: n.DeviceID, Y: n.Y, Root: n.Root, State: monitor.Unknown}
		if fresh(n.Ping, n.CheckedAt) {
			graph[i].State = n.State
		}
	}
	places := monitor.Places(graph, pairs)
	for i, n := range nodes {
		node := mapNodeJSON{tvNodeJSON: tvNodeJSON{DeviceID: n.DeviceID, Name: n.Name, Role: n.Role, X: n.X, Y: n.Y, Shape: n.Shape, State: places[n.DeviceID]},
			Root: n.Root, Ping: n.Ping, Address: n.Address, Neighbors: n.NodeID != nil && strings.HasPrefix(n.NodeVendor, "mikrotik")}
		if graph[i].State != monitor.Unknown {
			node.Since, node.LatencyMs = n.Since, n.LatencyMs
		} else if n.Ping && node.State == monitor.Unknown {
			node.State = waiting
		}
		out.Nodes = append(out.Nodes, node)
	}
	return out, nil
}

// flow fills the traffic of the line from the port of any of its ends.
func (l *mapLineJSON) flow(r store.MapLinksRow) {
	l.Numbers, l.CapacityMbps = r.Numbers, r.CapacityMbps
	l.PortSpeed = max(r.ASpeed, r.BSpeed)
	if r.ASpeed > 0 && r.BSpeed > 0 {
		l.PortSpeed = min(r.ASpeed, r.BSpeed)
	}
	if l.CapacityMbps == nil && l.PortSpeed > 0 {
		l.CapacityMbps = &l.PortSpeed
	}
	if !r.Traffic {
		return
	}
	if l.Forth, l.Back = r.AOut, r.AIn; l.Forth == nil || l.Back == nil {
		l.Forth, l.Back = r.BIn, r.BOut
	}
}

// fresh tells whether the last ping still says how the device is.
func fresh(on bool, checked *time.Time) bool {
	return on && checked != nil && time.Since(*checked) < monitor.Stale
}

func (s *Server) listMaps(w http.ResponseWriter, r *http.Request) {
	items, err := s.Q.ListDrawnMaps(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) getDrawnMap(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	m, err := s.loadMap(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

// readName reads {"name"} and answers the request itself when it is not good.
func readName(w http.ResponseWriter, r *http.Request, what string) (string, bool) {
	var in struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &in) {
		return "", false
	}
	name := strings.TrimSpace(in.Name)
	if n := len([]rune(name)); n == 0 || n > 60 {
		writeError(w, http.StatusUnprocessableEntity, "nome_invalido", "Dê um nome de até 60 letras para "+what+".")
		return "", false
	}
	return name, true
}

func (s *Server) logged(w http.ResponseWriter, r *http.Request, action, target string) bool {
	if err := audit.Log(r.Context(), s.Q, actor(r), action, target, nil); err != nil {
		s.fail(w, r, err)
		return false
	}
	return true
}

func (s *Server) createMap(w http.ResponseWriter, r *http.Request) {
	name, ok := readName(w, r, "o mapa")
	if !ok {
		return
	}
	m, err := s.Q.InsertDrawnMap(r.Context(), name)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if s.logged(w, r, "mapa_criado", m.Name) {
		writeJSON(w, http.StatusCreated, map[string]any{"id": m.ID, "name": m.Name})
	}
}

func (s *Server) renameMap(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	name, ok := readName(w, r, "o mapa")
	if !ok {
		return
	}
	n, err := s.Q.RenameDrawnMap(r.Context(), store.RenameDrawnMapParams{ID: id, Name: name})
	if s.changed(w, r, n, err) && s.logged(w, r, "mapa_renomeado", name) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) deleteMap(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	m, err := s.Q.GetDrawnMap(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	n, err := s.Q.DeleteDrawnMap(r.Context(), id)
	if s.changed(w, r, n, err) && s.logged(w, r, "mapa_apagado", m.Name) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// changed answers the request itself when nothing was changed.
func (s *Server) changed(w http.ResponseWriter, r *http.Request, rows int64, err error) bool {
	if err == nil && rows == 0 {
		err = pgx.ErrNoRows
	}
	if err != nil {
		s.fail(w, r, err)
		return false
	}
	return true
}

// placeNodes adds devices to the map or moves the ones that are there.
func (s *Server) placeNodes(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Nodes []struct {
			DeviceID int64   `json:"device_id"`
			X        int32   `json:"x"`
			Y        int32   `json:"y"`
			Shape    *string `json:"shape"`
			Root     *bool   `json:"root"`
		} `json:"nodes"`
	}
	if !decode(w, r, &in) {
		return
	}
	if len(in.Nodes) == 0 || len(in.Nodes) > mapMost {
		writeError(w, http.StatusUnprocessableEntity, "mapa_cheio", fmt.Sprintf("Um mapa aceita até %d equipamentos.", mapMost))
		return
	}
	for _, n := range in.Nodes {
		if n.X < 0 || n.X > gridLimit || n.Y < 0 || n.Y > gridLimit || n.Shape != nil && !slices.Contains(mapShapes, *n.Shape) {
			writeError(w, http.StatusUnprocessableEntity, "posicao_invalida", "A posição ou a forma do equipamento não é válida.")
			return
		}
	}
	errFull := errors.New("map is full")
	err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		q := s.Q.WithTx(tx)
		ids := make([]int64, len(in.Nodes))
		for i, n := range in.Nodes {
			ids[i] = n.DeviceID
		}
		if _, err := q.GetDrawnMap(r.Context(), id); err != nil {
			return err
		}
		if err := topology.CheckDevices(r.Context(), q, ids); err != nil {
			return err
		}
		added := []int64{}
		for _, n := range in.Nodes {
			created, err := q.UpsertMapNode(r.Context(), store.UpsertMapNodeParams{MapID: id, DeviceID: n.DeviceID, X: n.X, Y: n.Y, Shape: n.Shape, Root: n.Root})
			if err != nil {
				return fmt.Errorf("place device: %w", err)
			}
			if created {
				added = append(added, n.DeviceID)
			}
		}
		if len(added) == 0 {
			return nil
		}
		if nodes, err := q.MapNodes(r.Context(), id); err != nil {
			return err
		} else if len(nodes) > mapMost {
			return errFull
		}
		return q.DrawKnownLinks(r.Context(), store.DrawKnownLinksParams{MapID: id, Added: added})
	})
	switch {
	case errors.Is(err, errFull):
		writeError(w, http.StatusUnprocessableEntity, "mapa_cheio", fmt.Sprintf("Um mapa aceita até %d equipamentos.", mapMost))
	case err != nil:
		s.topologyError(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) removeNode(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	device, ok := pathID(w, r, "device")
	if !ok {
		return
	}
	err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		q := s.Q.WithTx(tx)
		if err := q.EraseLinesOf(r.Context(), store.EraseLinesOfParams{MapID: id, Device: device}); err != nil {
			return err
		}
		n, err := q.DeleteMapNode(r.Context(), store.DeleteMapNodeParams{MapID: id, DeviceID: device})
		if err == nil && n == 0 {
			err = pgx.ErrNoRows
		}
		return err
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) drawLine(w http.ResponseWriter, r *http.Request)  { s.line(w, r, true) }
func (s *Server) eraseLine(w http.ResponseWriter, r *http.Request) { s.line(w, r, false) }

func (s *Server) line(w http.ResponseWriter, r *http.Request, draw bool) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	link, ok := pathID(w, r, "link")
	if !ok {
		return
	}
	var n int64
	var err error
	if draw {
		n, err = s.Q.DrawLink(r.Context(), store.DrawLinkParams{MapID: id, LinkID: link})
	} else {
		n, err = s.Q.EraseLink(r.Context(), store.EraseLinkParams{MapID: id, LinkID: link})
	}
	if s.changed(w, r, n, err) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) setLineOptions(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	link, ok := pathID(w, r, "link")
	if !ok {
		return
	}
	var in struct {
		Traffic *bool `json:"traffic"`
		Numbers *bool `json:"numbers"`
	}
	if !decode(w, r, &in) {
		return
	}
	n, err := s.Q.SetLineOptions(r.Context(), store.SetLineOptionsParams{MapID: id, LinkID: link, Traffic: in.Traffic, Numbers: in.Numbers})
	if s.changed(w, r, n, err) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// --- TV ---

func tvHash(token string) []byte { h := sha256.Sum256([]byte(token)); return h[:] }

func (s *Server) listTVLinks(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	items, err := s.Q.ListTVLinks(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// createTVLink is the only time that the token is shown.
func (s *Server) createTVLink(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	name, ok := readName(w, r, "a TV")
	if !ok {
		return
	}
	m, err := s.Q.GetDrawnMap(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)
	token := base64.RawURLEncoding.EncodeToString(raw)
	link, err := s.Q.InsertTVLink(r.Context(), store.InsertTVLinkParams{MapID: id, Name: name, TokenHash: tvHash(token)})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if s.logged(w, r, "tv_criada", m.Name+": "+name) {
		writeJSON(w, http.StatusCreated, map[string]any{"id": link, "token": token})
	}
}

func (s *Server) deleteTVLink(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	link, ok := pathID(w, r, "link")
	if !ok {
		return
	}
	name, err := s.Q.DeleteTVLink(r.Context(), store.DeleteTVLinkParams{ID: link, MapID: id})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if s.logged(w, r, "tv_cancelada", name) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// tvData answers a TV without login. It has one map and never an address, a port or anything else.
func (s *Server) tvData(w http.ResponseWriter, r *http.Request) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	var id int64
	err := pgx.ErrNoRows
	if ok && len(token) < 200 {
		id, err = s.Q.OpenTVLink(r.Context(), tvHash(token))
	}
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusUnauthorized, "tv_cancelada", "Este endereço não vale mais. Crie outro em Mapa da rede, no botão Abrir na TV.")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	m, err := s.loadMap(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	nodes, lines := make([]tvNodeJSON, len(m.Nodes)), make([]tvLineJSON, len(m.Lines))
	for i, n := range m.Nodes {
		nodes[i] = n.tvNodeJSON
	}
	for i, l := range m.Lines {
		lines[i] = l.tvLineJSON
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": m.Name, "nodes": nodes, "lines": lines, "ping_problem": m.PingProblem})
}

// --- ping ---

type pingJSON struct {
	Enabled       bool       `json:"enabled"`
	CustomAddress string     `json:"custom_address"`
	NodeAddress   string     `json:"node_address"`
	State         string     `json:"state"`
	LatencyMs     *float32   `json:"latency_ms"`
	Since         *time.Time `json:"since"`
	Problem       bool       `json:"problem"`
}

func (s *Server) getPing(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	p, err := s.Q.GetPing(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := pingJSON{Enabled: p.Ping, CustomAddress: p.PingAddress, NodeAddress: p.NodeAddress, State: monitor.Unknown, Problem: s.pingProblem()}
	switch {
	case fresh(p.Ping, p.CheckedAt):
		out.State, out.LatencyMs, out.Since = p.State, p.LatencyMs, p.Since
	case p.Ping:
		out.State = waiting
	}
	writeJSON(w, http.StatusOK, out)
}

var hostName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9_-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9_-]*[A-Za-z0-9])?)*$`)

func (s *Server) setPing(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Enabled bool    `json:"enabled"`
		Address *string `json:"address"` // without it, the old one stays
	}
	if !decode(w, r, &in) {
		return
	}
	cur, err := s.Q.GetPing(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	address := cur.PingAddress
	if in.Address != nil {
		address = strings.TrimSpace(*in.Address)
		ip, err := netip.ParseAddr(address)
		bad := err != nil && !hostName.MatchString(address) || err == nil && (ip.IsUnspecified() || ip.IsMulticast())
		if address != "" && (bad || len(address) > 253) {
			writeError(w, http.StatusUnprocessableEntity, "endereco_invalido", "Informe um IP ou um nome, como 192.0.2.10.")
			return
		}
	}
	if in.Enabled && address == "" && cur.NodeAddress == "" {
		writeError(w, http.StatusUnprocessableEntity, "sem_endereco", "Este equipamento não tem IP de acesso. Informe o IP para o ping.")
		return
	}
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		q := s.Q.WithTx(tx)
		if err := q.SetPing(r.Context(), store.SetPingParams{ID: id, Ping: in.Enabled, PingAddress: address}); err != nil {
			return err
		}
		if !in.Enabled || address != cur.PingAddress {
			if err := q.ForgetPing(r.Context(), id); err != nil {
				return err
			}
		}
		action := "ping_desligado"
		if in.Enabled {
			action = "ping_ligado"
		}
		return audit.Log(r.Context(), q, actor(r), action, cur.Name, map[string]any{"id": id})
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// readNeighbors asks the device who is connected to it and compares with the links.
func (s *Server) readNeighbors(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	dev, err := s.Q.GetDevice(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if dev.NodeID == nil {
		writeError(w, http.StatusUnprocessableEntity, "sem_acesso", "O Mimic não entra neste equipamento por SSH.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 50*time.Second)
	defer cancel()
	list, err := s.Neighbors(ctx, *dev.NodeID)
	var refusal diagnostics.Refusal
	switch {
	case errors.As(err, &refusal):
		writeError(w, http.StatusUnprocessableEntity, "sem_resposta", refusal.Error())
		return
	case errors.Is(err, diagnostics.ErrNoNeighbors):
		writeError(w, http.StatusUnprocessableEntity, "marca_sem_consulta", "Por enquanto, o Mimic só lê os vizinhos de MikroTik.")
		return
	case errors.Is(err, context.DeadlineExceeded):
		writeError(w, http.StatusGatewayTimeout, "sem_resposta", "O equipamento não respondeu a tempo. Tente de novo.")
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	sightings := make([]topology.Sighting, len(list))
	for i, n := range list {
		sightings[i] = topology.Sighting(n)
	}
	seen, err := s.topologyService().See(r.Context(), actor(r), id, sightings)
	if err != nil {
		s.topologyError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, seen)
}
