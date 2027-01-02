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
)

// Diagnose reads the log and the state of a node, already masked.
type Diagnose func(ctx context.Context, nodeID int64, in diagnostics.Request) ([]diagnostics.Answer, error)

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
	id, err := s.resolve(ctx, in.device, false)
	if err != nil {
		return nil, err
	}
	node, err := s.q.MCPNode(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, advice("Este equipamento não tem coleta por SSH ou o backup atual ainda não foi liberado.")
	}
	if err != nil {
		return nil, err
	}
	if in.Case != 0 { // before the visit, so a wrong case does not cost one
		if err := s.caseVisible(ctx, in.Case); err != nil {
			return nil, err
		}
		if err := cases.Ready(ctx, s.db, in.Case); err != nil {
			return nil, err
		}
	}
	if !s.busy.enter(node) {
		return nil, advice("Já há uma consulta em andamento neste equipamento. Aguarde a resposta dela.")
	}
	defer s.busy.leave(node)
	if err := audit.Log(ctx, s.q, audit.Actor{TokenID: c.ID}, "mcp.acesso_ao_equipamento", "", object{"dispositivo_id": id, "consultas": in.Kinds}); err != nil {
		return nil, err
	}
	answers, err := s.diagnose(ctx, node, diagnostics.Request{Kinds: in.Kinds, Address: in.Address, Interface: in.Interface, Text: in.Text, Topic: in.Topic, Since: since, Until: until})
	var refusal diagnostics.Refusal
	if errors.As(err, &refusal) {
		return nil, advice(refusal)
	}
	if err != nil {
		return nil, err
	}
	var checks []int64
	if in.Case != 0 {
		if checks, err = s.recordChecks(ctx, c, in, id, answers); err != nil {
			return nil, err
		}
	}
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
	return object{"dispositivo_id": id, "consultado_em": time.Now(), "respostas": list}, nil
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
