package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"mimic/internal/network/audit"
	"mimic/internal/network/store"
	"mimic/internal/network/topology"
)

func (s *server) paths(ctx context.Context, c call, in selection) (any, error) {
	id, err := s.resolve(ctx, in.device, true)
	if err != nil {
		return nil, err
	}
	return c.list(in.Cursor, func(skip int32) ([]json.RawMessage, error) {
		return s.q.MCPPaths(ctx, store.MCPPathsParams{Device: id, SkipRows: skip})
	})
}

func (s *server) links(ctx context.Context, c call, in selection) (any, error) {
	id, err := s.resolve(ctx, in.device, true)
	if err != nil {
		return nil, err
	}
	result, err := c.list(in.Cursor, func(skip int32) ([]json.RawMessage, error) {
		return s.q.MCPLinks(ctx, store.MCPLinksParams{Device: id, SkipRows: skip})
	})
	if err != nil {
		return nil, err
	}
	groups := map[string][]json.RawMessage{"confirmada": {}, "sugerida": {}}
	for _, raw := range result["itens"].([]json.RawMessage) {
		var l struct {
			Status string `json:"situacao"`
		}
		if err := json.Unmarshal(raw, &l); err != nil {
			return nil, err
		}
		groups[l.Status] = append(groups[l.Status], raw)
	}
	delete(result, "itens")
	result["confirmadas"] = groups["confirmada"]
	result["sugeridas"] = groups["sugerida"]
	return result, nil
}

type pathInput struct {
	Name string  `json:"nome"`
	Kind string  `json:"tipo" jsonschema:"principal ou reserva"`
	IDs  []int64 `json:"dispositivo_ids" jsonschema:"IDs em ordem. Se houver ambiguidade pergunte ao usuário antes de criar"`
	Note string  `json:"observacao,omitempty"`
}

func (s *server) path(ctx context.Context, c call, in pathInput) (any, error) {
	if strings.TrimSpace(in.Name) == "" || in.Kind != "principal" && in.Kind != "reserva" {
		return nil, advice("Informe o nome e o tipo principal ou reserva.")
	}
	if err := s.visible(ctx, slices.Clone(in.IDs)...); err != nil {
		return nil, err
	}
	p, err := s.topology.CreatePath(ctx, audit.Actor{TokenID: c.ID}, topology.PathInput{Name: in.Name, Kind: in.Kind, Note: in.Note, DeviceIDs: in.IDs, Origin: "claude_code"})
	return object{"caminho_id": p.ID}, err
}

type linkInput struct {
	ID         int64  `json:"ligacao_id,omitempty"`
	A          int64  `json:"dispositivo_a_id,omitempty"`
	B          int64  `json:"dispositivo_b_id,omitempty"`
	NameA      string `json:"nome_a,omitempty"`
	NameB      string `json:"nome_b,omitempty"`
	InterfaceA string `json:"interface_a,omitempty"`
	InterfaceB string `json:"interface_b,omitempty"`
	Kind       string `json:"tipo,omitempty" jsonschema:"fibra, radio, cabo, transporte, vpn ou outro"`
	Role       string `json:"papel,omitempty" jsonschema:"principal, backup ou agregado"`
	Capacity   *int64 `json:"capacidade_mbps,omitempty"`
	Note       string `json:"observacao,omitempty"`
	User       bool   `json:"informada_pelo_usuario_na_conversa,omitempty" jsonschema:"Verdadeiro somente quando o usuário informou explicitamente esta ligação na conversa. Nunca derive do backup."`
}

func (s *server) link(ctx context.Context, c call, in linkInput) (any, error) {
	a, err := s.resolve(ctx, device{in.A, in.NameA}, false)
	if err != nil {
		return nil, err
	}
	b, err := s.resolve(ctx, device{in.B, in.NameB}, false)
	if err != nil {
		return nil, err
	}
	if a == b {
		return nil, topology.ErrSameDevice
	}
	if a > b {
		a, b = b, a
		in.InterfaceA, in.InterfaceB = in.InterfaceB, in.InterfaceA
	}
	data := topology.LinkInput{DeviceA: a, DeviceB: b, InterfaceA: strings.TrimSpace(in.InterfaceA), InterfaceB: strings.TrimSpace(in.InterfaceB),
		Origin: "claude_code", Status: "sugerida", Kind: in.Kind, Role: in.Role, Note: in.Note, CapacityMbps: in.Capacity}
	if in.User {
		data.Status = "confirmada"
	}
	actor := audit.Actor{TokenID: c.ID}
	existing, err := s.q.MCPLinkPair(ctx, store.MCPLinkPairParams{DeviceAID: a, DeviceBID: b})
	if err != nil {
		return nil, err
	}
	var candidates []store.Link
	for _, l := range existing {
		if in.ID != 0 {
			if l.ID == in.ID {
				candidates = []store.Link{l}
				break
			}
			continue
		}
		if data.InterfaceA == l.InterfaceA && data.InterfaceB == l.InterfaceB {
			candidates = []store.Link{l}
			break
		}
		if compatible(data.InterfaceA, l.InterfaceA) && compatible(data.InterfaceB, l.InterfaceB) {
			candidates = append(candidates, l)
		}
	}
	var saved store.Link
	switch {
	case len(candidates) > 1:
		return nil, advice("Há várias ligações possíveis. Consulte mapear_vizinhanca e pergunte ao usuário qual ligacao_id preencher.")
	case len(candidates) == 1:
		l := candidates[0]
		if l.Status == "rejeitada" {
			return nil, advice("Ligação rejeitada pelo usuário. Não repita a sugestão.")
		}
		if !compatible(data.InterfaceA, l.InterfaceA) || !compatible(data.InterfaceB, l.InterfaceB) {
			return nil, topology.ErrLinkConfirmed
		}
		saved, err = s.topology.CompleteLink(ctx, actor, l.ID, data)
	case in.ID != 0:
		return nil, advice("Confira o par e o ligacao_id com mapear_vizinhanca.")
	default:
		saved, err = s.topology.CreateLink(ctx, actor, data)
	}
	if errors.Is(err, topology.ErrDuplicateLink) {
		return nil, advice("Essa ligação já existe. Consulte mapear_vizinhanca e use o ligacao_id.")
	}
	return object{"ligacao_id": saved.ID, "situacao": saved.Status}, err
}
func compatible(a, b string) bool { return a == "" || b == "" || a == b }
