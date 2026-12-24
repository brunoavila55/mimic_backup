// Package inventory verifies inventory claims against delivered masked text.
package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"mimic/internal/network/queue"
	"mimic/internal/network/store"
)

// Item separates observed values from unverified vendor defaults.
type Item struct {
	Kind       string         `json:"tipo" jsonschema:"interface, ip, vlan, rota, peer_bgp, ospf, servico, firewall ou outro"`
	Name       string         `json:"nome" jsonschema:"Nome ou valor literal encontrado nas linhas citadas"`
	Start      int32          `json:"linha_inicio"`
	End        int32          `json:"linha_fim,omitempty" jsonschema:"Última linha inclusive. Omita para uma só linha"`
	Attributes map[string]any `json:"atributos,omitempty" jsonschema:"Valores observados no texto"`
	Presumed   map[string]any `json:"padrao_presumido,omitempty" jsonschema:"Valores padrão ausentes no texto"`
}

// Refusal identifies an invalid item by its one-based position in the batch.
type Refusal struct {
	Index  int    `json:"posicao"`
	Reason string `json:"motivo"`
}

// Result reports the outcome of an inventory batch.
type Result struct {
	Saved   int       `json:"gravados"`
	Refused []Refusal `json:"recusados"`
}

// ErrBatch is returned before opening a transaction.
var ErrBatch = errors.New("envie de 1 a 100 itens por chamada")

// Save holds the lease lock through validation and all successful upserts.
func Save(ctx context.Context, db *pgxpool.Pool, token int64, reading string, items []Item) (Result, error) {
	result := Result{Refused: []Refusal{}}
	if len(items) == 0 || len(items) > 100 {
		return result, ErrBatch
	}
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		q := store.New(tx)
		r, err := queue.Renew(ctx, q, token, reading)
		if err != nil {
			return err
		}
		b, err := q.InventoryEvidence(ctx, r.BackupID)
		if err != nil {
			return fmt.Errorf("load inventory evidence: %w", err)
		}
		lines := strings.Split(b.MaskedText, "\n")
		for index, it := range items {
			if it.End == 0 {
				it.End = it.Start
			}
			it.Name = strings.TrimSpace(it.Name)
			if why := validate(it, lines, r.Delivered); why != "" {
				result.Refused = append(result.Refused, Refusal{index + 1, why})
				continue
			}
			attrs, err := object(it.Attributes)
			if err != nil {
				return err
			}
			presumed, err := object(it.Presumed)
			if err != nil {
				return err
			}
			if len(attrs)+len(presumed)+len(it.Name) > 16000 || strings.Contains(string(attrs)+string(presumed), `\u0000`) {
				result.Refused = append(result.Refused, Refusal{index + 1, "Remova caracteres nulos e reduza o item a 16 kB."})
				continue
			}
			err = q.InventorySave(ctx, store.InventorySaveParams{BackupID: r.BackupID, Kind: it.Kind, Name: it.Name,
				Attributes: attrs, Presumed: presumed, LineStart: it.Start, LineEnd: it.End})
			if err != nil {
				return fmt.Errorf("save inventory item: %w", err)
			}
			result.Saved++
		}
		return nil
	})
	return result, err
}

func object(m map[string]any) (json.RawMessage, error) {
	if m == nil {
		return json.RawMessage("{}"), nil
	}
	return json.Marshal(m)
}

func validate(it Item, lines []string, delivered queue.Ranges) string {
	if len(it.Name) > 2000 {
		return "Reduza o nome a 2.000 bytes e use atributos para os detalhes."
	}
	if !slices.Contains([]string{"interface", "ip", "vlan", "rota", "peer_bgp", "ospf", "servico", "firewall", "outro"}, it.Kind) {
		return "Escolha um dos tipos de inventário disponíveis."
	}
	if it.Start < 1 || it.End < it.Start || int(it.End) > len(lines) {
		return "Faixa inexistente. Confira a numeração das linhas no backup."
	}
	if !slices.ContainsFunc(delivered, func(rangespan pgtype.Range[pgtype.Int4]) bool {
		return rangespan.Lower.Int32 <= it.Start && rangespan.Upper.Int32 > it.End
	}) {
		return "Linhas ainda não entregues. Leia toda a faixa com ler_configuracao e leitura_id."
	}
	text := continuation.ReplaceAllString(strings.Join(lines[it.Start-1:it.End], "\n"), "")
	if it.Name == "" || strings.ContainsRune(it.Name, 0) || !present(text, it.Name, it.Kind == "vlan") {
		return "Nome ausente nas linhas indicadas. Use o nome exato e cite todas as linhas de continuação."
	}
	if !attributesPresent(text, it.Attributes, "", it.Kind == "vlan") {
		return "IP, VLAN ou nome de atributo ausente na evidência. Confira os valores ou separe os padrões em padrao_presumido."
	}
	return ""
}
