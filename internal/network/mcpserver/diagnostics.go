//nolint:misspell // Portuguese API names and messages.
package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"mimic/internal/network/audit"
	"mimic/internal/network/cases"
	"mimic/internal/network/diagnostics"
	"mimic/internal/network/store"
)

// Reader reads the log and the state of a node. The answers are already masked.
type Reader interface {
	Run(ctx context.Context, nodeID int64, in diagnostics.Request) ([]diagnostics.Answer, error)
	Check(ctx context.Context, nodeID int64, commands []string) ([]string, error)
	Query(ctx context.Context, nodeID int64, commands []string) ([]diagnostics.Answer, error)
	Hide(ctx context.Context, text string) (string, error)
	HideEach(ctx context.Context, texts []string) error
}

var diagnosticKinds = []string{"log", "relogio", "recursos", "processador", "saude", "interfaces", "erros_portas", "enderecos", "vizinhos",
	"arp", "ospf", "bgp", "rota_padrao", "rota", "ping", "trafego", "porta", "sessoes_ppp", "conexoes"}

const maxKinds = 5

type diagnosticInput struct {
	device
	Case      int64    `json:"caso_id,omitempty" jsonschema:"Caso aberto com abrir_caso. Registra nele o que foi consultado"`
	Kinds     []string `json:"consultas" jsonschema:"De 1 a 5: log, recursos, processador, saude, interfaces, erros_portas, enderecos, vizinhos, arp, ospf, bgp, rota_padrao, rota (exige ip), ping (exige ip), trafego (exige interface), porta (link e sinal óptico, exige interface), sessoes_ppp, conexoes ou relogio"`
	Address   string   `json:"ip,omitempty" jsonschema:"Para rota e ping"`
	Interface string   `json:"interface,omitempty" jsonschema:"Nome exato, para trafego e porta"`
	Text      string   `json:"texto,omitempty" jsonschema:"Só para log: texto literal na mensagem"`
	Topic     string   `json:"topico,omitempty" jsonschema:"Só para log: um tópico, como error, critical, ospf, bgp, pppoe ou interface"`
	Since     string   `json:"desde,omitempty" jsonschema:"Só para log: data e hora com fuso, como 2026-01-31T08:00:00-03:00"`
	Until     string   `json:"ate,omitempty" jsonschema:"Só para log: data e hora com fuso, como 2026-01-31T18:00:00-03:00"`
}

func moment(v string) (*time.Time, error) {
	if v == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return nil, advice("Informe desde e ate com data, hora e fuso, como 2026-01-31T08:00:00-03:00.")
	}
	return &t, nil
}

// busy allows one visit at a time to each device, so an AI that repeats itself does not load it.
type busy struct {
	mu    sync.Mutex
	nodes map[int64]bool
}

func (b *busy) enter(id int64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.nodes[id] {
		return false
	}
	if b.nodes == nil {
		b.nodes = map[int64]bool{}
	}
	b.nodes[id] = true
	return true
}

func (b *busy) leave(id int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.nodes, id)
}

func (s *server) diagnostic(ctx context.Context, c call, in diagnosticInput) (any, error) {
	if len(in.Kinds) == 0 || len(in.Kinds) > maxKinds {
		return nil, advice("Informe de 1 a 5 consultas.")
	}
	for i, k := range in.Kinds {
		if !slices.Contains(diagnosticKinds, k) || slices.Contains(in.Kinds[:i], k) {
			return nil, advice("Consulta inexistente ou repetida. Confira a lista na descrição do campo consultas.")
		}
	}
	since, err := moment(in.Since)
	if err != nil {
		return nil, err
	}
	until, err := moment(in.Until)
	if err != nil {
		return nil, err
	}
	id, node, err := s.visit(ctx, in.device, in.Case)
	if err != nil {
		return nil, err
	}
	if !s.busy.enter(node.ID) {
		return nil, errBusy
	}
	defer s.busy.leave(node.ID)
	if err := audit.Log(ctx, s.q, audit.Actor{TokenID: c.ID}, "mcp.acesso_ao_equipamento", "", object{"dispositivo_id": id, "consultas": in.Kinds}); err != nil {
		return nil, err
	}
	answers, err := s.reader.Run(ctx, node.ID, diagnostics.Request{Kinds: in.Kinds, Address: in.Address, Interface: in.Interface, Text: in.Text, Topic: in.Topic, Since: since, Until: until})
	if err != nil {
		return nil, shown(err)
	}
	checks, err := s.recordChecks(ctx, c, in.Case, id, answers, func(kind string) (string, string) {
		switch kind {
		case "rota", "ping":
			return kind, in.Address
		case "trafego", "porta":
			return kind, in.Interface
		}
		return kind, ""
	})
	if err != nil {
		return nil, err
	}
	return object{"dispositivo_id": id, "consultado_em": time.Now(), "respostas": replies(answers, checks)}, nil
}

const errBusy = advice("Já há uma consulta em andamento neste equipamento. Aguarde a resposta dela.")

// shown passes on the refusals that were written to be read.
func shown(err error) error {
	var refusal diagnostics.Refusal
	if errors.As(err, &refusal) {
		return advice(refusal)
	}
	return err
}

// visit finds the node behind a device the AI can see. The case, when there is one, is checked
// before entering, so a wrong one does not cost a visit.
func (s *server) visit(ctx context.Context, d device, caseID int64) (int64, store.MCPNodeRow, error) {
	id, err := s.resolve(ctx, d, false)
	if err != nil {
		return 0, store.MCPNodeRow{}, err
	}
	node, err := s.q.MCPNode(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = advice("Este equipamento não tem coleta por SSH ou o backup atual ainda não foi liberado.")
	}
	if err != nil {
		return 0, node, err
	}
	if caseID != 0 {
		if err := s.caseVisible(ctx, caseID); err != nil {
			return 0, node, err
		}
		if err := cases.Ready(ctx, s.db, caseID); err != nil {
			return 0, node, err
		}
	}
	return id, node, nil
}

// replies shares the size of the reply among the answers.
func replies(answers []diagnostics.Answer, checks []int64) []object {
	list := make([]object, len(answers))
	for i, a := range answers {
		item := object{"consulta": a.Kind}
		if checks != nil {
			item["consulta_id"] = checks[i]
		}
		if a.Error != "" {
			item["erro"] = a.Error
		} else {
			lines, omitted := cut(a.Lines, (maxReply-3000)/len(answers), a.Kind == "log")
			item["linhas"] = lines
			if a.Partial {
				item["aviso"] = "O Mimic parou de ler, porque a resposta era longa ou demorada. Filtre mais."
			}
			if omitted > 0 {
				item["linhas_omitidas"] = omitted
				item["aviso"] = "Resposta cortada. Faça esta consulta sozinha."
				if a.Kind == "log" {
					item["aviso"] = "Só as linhas mais novas couberam. Filtre por texto, topico, desde ou ate."
				}
			}
		}
		list[i] = item
	}
	return list
}

// cut keeps whole lines within the budget in bytes, from the start when the newest are at the end.
func cut(lines []string, budget int, newest bool) ([]string, int) {
	n, size := 0, 0
	for ; n < len(lines); n++ {
		i := n
		if newest {
			i = len(lines) - 1 - n
		}
		raw, _ := json.Marshal(lines[i])
		if size += len(raw) + 1; size > budget {
			break
		}
	}
	if newest {
		return lines[len(lines)-n:], len(lines) - n
	}
	return lines[:n], len(lines) - n
}
