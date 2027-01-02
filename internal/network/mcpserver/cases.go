//nolint:misspell // Portuguese tool fields and messages.
package mcpserver

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"mimic/internal/network/cases"
	"mimic/internal/network/diagnostics"
	"mimic/internal/network/store"
)

type caseFilter struct {
	selection
	Text   string `json:"texto,omitempty" jsonschema:"Palavra do problema ou da causa"`
	Status string `json:"situacao,omitempty" jsonschema:"investigando, aguardando, resolvido ou descartado"`
}

func (s *server) cases(ctx context.Context, c call, in caseFilter) (any, error) {
	id, err := s.resolve(ctx, in.device, true)
	if err != nil {
		return nil, err
	}
	return c.list(in.Cursor, func(skip int32) ([]json.RawMessage, error) {
		return s.q.MCPCases(ctx, store.MCPCasesParams{Device: id, State: in.Status, Words: strings.TrimSpace(in.Text), SkipRows: skip})
	})
}

type caseID struct {
	ID int64 `json:"caso_id"`
}

// caseVisible refuses a case with hidden devices with the same answer as one that does not exist.
func (s *server) caseVisible(ctx context.Context, id int64) error {
	ok, err := s.q.CaseVisible(ctx, id)
	if err == nil && !ok {
		err = pgx.ErrNoRows
	}
	return err
}

func (s *server) readCase(ctx context.Context, _ call, in caseID) (any, error) {
	if err := s.caseVisible(ctx, in.ID); err != nil {
		return nil, err
	}
	return s.q.MCPCase(ctx, in.ID)
}

type caseInput struct {
	Problem string  `json:"problema" jsonschema:"O que a pessoa relatou, em uma frase, com o local ou o equipamento"`
	Since   string  `json:"desde,omitempty" jsonschema:"Quando começou, como a pessoa disse"`
	Devices []int64 `json:"dispositivo_ids"`
}

func (s *server) openCase(ctx context.Context, c call, in caseInput) (any, error) {
	slices.Sort(in.Devices)
	in.Devices = slices.Compact(in.Devices)
	if len(in.Devices) > 0 {
		if err := s.visible(ctx, in.Devices...); err != nil {
			return nil, err
		}
	}
	id, err := cases.Open(ctx, s.db, c.ID, in.Problem, in.Since, in.Devices)
	if err != nil {
		return nil, err
	}
	// The same problem may have happened before. The AI decides whether it is alike.
	before := []json.RawMessage{}
	for _, d := range in.Devices {
		rows, err := s.q.MCPCases(ctx, store.MCPCasesParams{Device: d})
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			var x caseID
			if len(before) < 5 && json.Unmarshal(r, &x) == nil && x.ID != id && !slices.ContainsFunc(before, func(b json.RawMessage) bool { return string(b) == string(r) }) {
				before = append(before, r)
			}
		}
	}
	return object{"caso_id": id, "casos_anteriores": before}, nil
}

func (s *server) concludeCase(ctx context.Context, c call, in cases.Conclusion) (any, error) {
	if err := s.caseVisible(ctx, in.ID); err != nil {
		return nil, err
	}
	if err := cases.Conclude(ctx, s.db, c.ID, in); err != nil {
		return nil, err
	}
	return object{"caso_id": in.ID, "situacao": "aguardando", "aviso": "O caso ficou no Mimic, em IA, Casos. Só uma pessoa aplica a correção e encerra o caso."}, nil
}

// recordChecks writes in the case, when there is one, what was asked. It returns the ID that
// concluir_caso will cite. name tells the kind and the target of each answer.
func (s *server) recordChecks(ctx context.Context, c call, caseID, device int64, answers []diagnostics.Answer, name func(string) (kind, target string)) ([]int64, error) {
	if caseID == 0 {
		return nil, nil
	}
	queries := make([]cases.Query, len(answers))
	for i, a := range answers {
		queries[i].Kind, queries[i].Target = name(a.Kind)
		queries[i].Failed = a.Error != ""
	}
	return cases.Record(ctx, s.db, c.ID, caseID, device, queries)
}
