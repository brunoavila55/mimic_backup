// Package findings registers observations with verifiable evidence.
package findings

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"mimic/internal/network/store"
)

// Evidence references stored records. Devices are derived from the source.
type Evidence struct {
	Kind   string   `json:"tipo,omitempty" jsonschema:"config ou log. Por enquanto use apenas config"`
	Backup int64    `json:"backup_id,omitempty"`
	Start  int32    `json:"linha_inicio,omitempty"`
	End    int32    `json:"linha_fim,omitempty"`
	LogIDs []string `json:"log_ids,omitempty"`
	Note   string   `json:"observacao,omitempty"`
}

// Input deliberately has no status, fingerprint or device fields.
//
//nolint:misspell // Portuguese tool fields.
type Input struct {
	Analysis    *int64     `json:"analise_id,omitempty"`
	Key         string     `json:"chave" jsonschema:"Identificador estável do problema no equipamento, sem data ou número de linha"`
	Category    string     `json:"categoria"`
	Title       string     `json:"titulo"`
	Description string     `json:"descricao"`
	Severity    string     `json:"severidade" jsonschema:"critica, alta, media, baixa ou info"`
	Confidence  string     `json:"confianca" jsonschema:"alta, media ou baixa"`
	Impact      string     `json:"impacto"`
	Fix         string     `json:"comandos_correcao,omitempty"`
	Undo        string     `json:"comandos_desfazer,omitempty"`
	Notes       string     `json:"notas_correcao,omitempty" jsonschema:"Explique em texto se a sintaxe for incerta"`
	AccessRisk  bool       `json:"risco_acesso,omitempty"`
	RiskNote    string     `json:"observacao_risco,omitempty"`
	Evidence    []Evidence `json:"evidencias"`
}

// ValidationError can be shown to MCP clients without leaking database errors.
type ValidationError string

func (e ValidationError) Error() string { return string(e) }

// fingerprint expects sorted, unique devices.
func fingerprint(category, key string, devices []int64) string {
	category = strings.ToLower(strings.Join(strings.Fields(category), " "))
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s\x00%v\x00%s", category, devices, strings.TrimSpace(key)))))
}

// Register serializes updates on the unique fingerprint, including evidence deduplication.
func Register(ctx context.Context, db *pgxpool.Pool, token int64, in Input) (store.FindingUpsertRow, error) {
	var result store.FindingUpsertRow
	if strings.TrimSpace(in.Key) == "" || strings.TrimSpace(in.Category) == "" || strings.TrimSpace(in.Title) == "" || strings.TrimSpace(in.Description) == "" {
		return result, ValidationError("Informe chave estável, categoria, título e descrição.")
	}
	if !slices.Contains([]string{"alta", "media", "baixa"}, in.Confidence) || !slices.Contains([]string{"critica", "alta", "media", "baixa", "info"}, in.Severity) {
		return result, ValidationError("Confira a severidade e a confiança entre as opções indicadas.")
	}
	if len(in.Evidence) == 0 || len(in.Evidence) > 100 {
		return result, ValidationError("Envie de 1 a 100 evidências com backup_id e linhas.")
	}
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		q := store.New(tx)
		if in.Analysis != nil {
			_, err := q.FindingAnalysis(ctx, store.FindingAnalysisParams{ID: *in.Analysis, TokenID: &token})
			if errors.Is(err, pgx.ErrNoRows) {
				return ValidationError("Use uma análise aberta com este token ou omita analise_id.")
			}
			if err != nil {
				return err
			}
		}
		var latest time.Time
		devices := make([]int64, 0, len(in.Evidence))
		sources := make([]store.FindingAddEvidenceParams, 0, len(in.Evidence))
		for _, e := range in.Evidence {
			if e.Kind == "log" || len(e.LogIDs) != 0 {
				return ValidationError("Evidências de log exigem IDs de registros e ainda não estão disponíveis. Use evidência de configuração.")
			}
			if e.Kind != "" && e.Kind != "config" {
				return ValidationError("Use o tipo config com backup_id e linhas.")
			}
			if e.End == 0 {
				e.End = e.Start
			}
			b, err := q.FindingSource(ctx, store.FindingSourceParams{ID: e.Backup, FirstLine: e.Start, LastLine: e.End})
			if errors.Is(err, pgx.ErrNoRows) {
				return ValidationError("Confira a faixa de linhas e use um backup liberado e associado a um equipamento.")
			}
			if err != nil {
				return fmt.Errorf("validate finding source: %w", err)
			}
			if b.UploadedAt.After(latest) {
				latest = b.UploadedAt
			}
			devices = append(devices, b.DeviceID)
			sources = append(sources, store.FindingAddEvidenceParams{BackupID: &e.Backup, DeviceID: &b.DeviceID, LineStart: &e.Start, LineEnd: &e.End, Note: e.Note})
		}
		// Several ranges of one device are still one device.
		slices.Sort(devices)
		devices = slices.Compact(devices)
		var err error
		result, err = q.FindingUpsert(ctx, store.FindingUpsertParams{
			Fingerprint: fingerprint(in.Category, in.Key, devices), AnalysisID: in.Analysis,
			Category: in.Category, Title: in.Title, Description: in.Description, Severity: in.Severity, Confidence: in.Confidence,
			Impact: in.Impact, FixCommands: in.Fix, UndoCommands: in.Undo, FixNotes: in.Notes, AccessRisk: in.AccessRisk, AccessRiskNote: in.RiskNote,
		})
		if err != nil {
			return fmt.Errorf("upsert finding: %w", err)
		}
		if result.Status == "resolvido" {
			n, err := q.FindingReopen(ctx, store.FindingReopenParams{ID: result.ID, Latest: latest})
			if err != nil {
				return err
			}
			if n > 0 {
				result.Status = "aberto"
			}
		}
		for _, id := range devices {
			if err := q.FindingAddDevice(ctx, store.FindingAddDeviceParams{FindingID: result.ID, DeviceID: id}); err != nil {
				return err
			}
		}
		for _, source := range sources {
			source.FindingID = result.ID
			if err := q.FindingAddEvidence(ctx, source); err != nil {
				return err
			}
		}
		return nil
	})
	return result, err
}
