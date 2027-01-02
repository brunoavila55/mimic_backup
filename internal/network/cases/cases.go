// Package cases keeps the problems that a person asked an AI to investigate.
//
//nolint:misspell // Portuguese tool fields and messages.
package cases

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"mimic/internal/network/findings"
	"mimic/internal/network/store"
)

const (
	maxTitle    = 300   // characters of the problem and of the cause
	maxResult   = 250   // characters of the summary of one query
	maxText     = 12000 // characters of all the other texts together
	maxDevices  = 20
	maxEvidence = 20
)

// Evidence points to lines of a released backup or, with Base, to what changed since an older version.
type Evidence struct {
	Backup int64  `json:"backup_id"`
	Base   *int64 `json:"base_backup_id,omitempty" jsonschema:"Versão anterior do mesmo equipamento, para mostrar o que mudou. Dispensa as linhas"`
	Start  int32  `json:"linha_inicio,omitempty"`
	End    int32  `json:"linha_fim,omitempty"`
	Note   string `json:"observacao,omitempty"`
}

// Check is what the AI understood from a query that the server recorded.
type Check struct {
	ID     int64  `json:"consulta_id" jsonschema:"Devolvido por diagnosticar_equipamento"`
	Result string `json:"resultado" jsonschema:"Uma frase curta com o que a resposta mostrou"`
	Alert  bool   `json:"alerta,omitempty" jsonschema:"true quando aponta para o problema"`
}

// Conclusion deliberately has no status: only a person closes a case.
type Conclusion struct {
	ID          int64      `json:"caso_id"`
	Cause       string     `json:"causa" jsonschema:"Uma frase curta. Se não encontrou, escreva Causa não encontrada"`
	Explanation string     `json:"explicacao" jsonschema:"Por que isso causa o problema, em palavras simples"`
	Confidence  string     `json:"confianca" jsonschema:"alta, media ou baixa"`
	Checks      []Check    `json:"consultas,omitempty"`
	Evidence    []Evidence `json:"evidencias,omitempty"`
	Fix         string     `json:"comandos_correcao,omitempty"`
	Undo        string     `json:"comandos_desfazer,omitempty"`
	Notes       string     `json:"notas_correcao,omitempty"`
	AccessRisk  bool       `json:"risco_acesso,omitempty"`
	RiskNote    string     `json:"observacao_risco,omitempty"`
	Unverified  string     `json:"nao_verificado,omitempty" jsonschema:"O que não deu para conferir"`
}

// Query is one answer of a device.
type Query struct {
	Kind, Target string
	Failed       bool
}

const errClosed = findings.ValidationError("Uma pessoa já encerrou este caso. Abra outro com abrir_caso.")

// Open starts a case. The caller already checked that the AI can see the devices.
func Open(ctx context.Context, db *pgxpool.Pool, token int64, problem, since string, devices []int64) (int64, error) {
	problem, since = strings.TrimSpace(problem), strings.TrimSpace(since)
	if problem == "" || utf8.RuneCountInString(problem) > maxTitle || utf8.RuneCountInString(since) > 100 {
		return 0, findings.ValidationError("Descreva o problema em uma frase de até 300 caracteres e, em desde, só quando começou.")
	}
	if len(devices) == 0 || len(devices) > maxDevices {
		return 0, findings.ValidationError("Informe de 1 a 20 equipamentos envolvidos.")
	}
	var id int64
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		q := store.New(tx)
		var err error
		if id, err = q.CaseOpen(ctx, store.CaseOpenParams{Problem: problem, Since: since, TokenID: token}); err != nil {
			return err
		}
		return addDevices(ctx, q, id, devices)
	})
	return id, err
}

func addDevices(ctx context.Context, q *store.Queries, id int64, devices []int64) error {
	for _, d := range devices {
		if err := q.CaseAddDevice(ctx, store.CaseAddDeviceParams{CaseID: id, DeviceID: d}); err != nil {
			return err
		}
	}
	return nil
}

// lock refuses a case that a person closed.
func lock(ctx context.Context, q *store.Queries, id int64) error {
	status, err := q.CaseLock(ctx, id)
	if err == nil && status != "investigando" && status != "aguardando" {
		err = errClosed
	}
	return err
}

// Ready tells before a visit to a device whether the case still accepts queries.
func Ready(ctx context.Context, db *pgxpool.Pool, id int64) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error { return lock(ctx, store.New(tx), id) })
}

// Record stores which queries were made, never the answers. It returns one ID for each.
func Record(ctx context.Context, db *pgxpool.Pool, token, id, device int64, queries []Query) ([]int64, error) {
	ids := make([]int64, len(queries))
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		q := store.New(tx)
		if err := lock(ctx, q, id); err != nil {
			return err
		}
		if err := addDevices(ctx, q, id, []int64{device}); err != nil {
			return err
		}
		for i, x := range queries {
			var err error
			if ids[i], err = q.CaseAddCheck(ctx, store.CaseAddCheckParams{CaseID: id, DeviceID: device, Kind: x.Kind, Target: x.Target, Failed: x.Failed}); err != nil {
				return err
			}
		}
		return q.CaseTouch(ctx, store.CaseTouchParams{ID: id, TokenID: token})
	})
	return ids, err
}

func (in *Conclusion) validate() error {
	for _, s := range []*string{&in.Cause, &in.Explanation, &in.Fix, &in.Undo, &in.Notes, &in.RiskNote, &in.Unverified} {
		*s = strings.TrimSpace(*s)
	}
	size := 0
	for _, s := range []string{in.Explanation, in.Fix, in.Undo, in.Notes, in.RiskNote, in.Unverified} {
		size += utf8.RuneCountInString(s)
	}
	for _, e := range in.Evidence {
		size += utf8.RuneCountInString(e.Note)
	}
	switch {
	case in.Cause == "" || in.Explanation == "":
		return findings.ValidationError("Informe a causa e a explicação.")
	case utf8.RuneCountInString(in.Cause) > maxTitle:
		return findings.ValidationError("Resuma a causa em uma frase de até 300 caracteres. O resto vai em explicacao.")
	case size > maxText:
		return findings.ValidationError("Texto muito longo. Resuma a explicação e os comandos a 12 mil caracteres no total.")
	case !slices.Contains([]string{"alta", "media", "baixa"}, in.Confidence):
		return findings.ValidationError("A confiança deve ser alta, media ou baixa.")
	case len(in.Evidence) > maxEvidence:
		return findings.ValidationError("Envie até 20 evidências, só as que sustentam a causa.")
	case len(in.Evidence) == 0 && len(in.Checks) == 0:
		return findings.ValidationError("Cite pelo menos uma evidência: linhas de um backup, uma mudança entre versões ou uma consulta feita neste caso.")
	case in.Fix != "" && in.Undo == "" && in.Notes == "":
		return findings.ValidationError("Informe como desfazer a correção, ou explique em notas_correcao por que não há como.")
	}
	return nil
}

// Conclude stores the cause and its evidence. Concluding again replaces the previous conclusion.
func Conclude(ctx context.Context, db *pgxpool.Pool, token int64, in Conclusion) error {
	if err := in.validate(); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		q := store.New(tx)
		if err := lock(ctx, q, in.ID); err != nil {
			return err
		}
		for _, c := range in.Checks {
			c.Result = strings.TrimSpace(c.Result)
			if c.Result == "" || utf8.RuneCountInString(c.Result) > maxResult {
				return findings.ValidationError("Resuma cada consulta em uma frase de até 250 caracteres.")
			}
			n, err := q.CaseCheckResult(ctx, store.CaseCheckResultParams{ID: c.ID, CaseID: in.ID, Result: c.Result, Alert: c.Alert})
			if err != nil {
				return err
			}
			if n == 0 {
				return findings.ValidationError("Use só consulta_id de consultas que responderam neste caso. Informe caso_id em diagnosticar_equipamento.")
			}
		}
		if err := q.CaseClearEvidences(ctx, in.ID); err != nil {
			return err
		}
		for _, e := range in.Evidence {
			if err := addEvidence(ctx, q, in.ID, e); err != nil {
				return err
			}
		}
		return q.CaseConclude(ctx, store.CaseConcludeParams{ID: in.ID, TokenID: token, Cause: in.Cause, Explanation: in.Explanation, Confidence: in.Confidence,
			FixCommands: in.Fix, UndoCommands: in.Undo, FixNotes: in.Notes, AccessRisk: in.AccessRisk, AccessRiskNote: in.RiskNote, NotVerified: in.Unverified})
	})
}

func addEvidence(ctx context.Context, q *store.Queries, id int64, e Evidence) error {
	const wrong = findings.ValidationError("Confira a evidência: backup liberado, linhas que existem e, para mudança, uma versão mais antiga do mesmo equipamento.")
	source := func(backup int64) (store.CaseSourceRow, error) {
		row, err := q.CaseSource(ctx, backup)
		if errors.Is(err, pgx.ErrNoRows) {
			err = wrong
		}
		return row, err
	}
	b, err := source(e.Backup)
	if err != nil {
		return err
	}
	p := store.CaseAddEvidenceParams{CaseID: id, BackupID: e.Backup, BaseBackupID: e.Base, Note: strings.TrimSpace(e.Note)}
	if e.Base != nil {
		base, err := source(*e.Base)
		if err != nil {
			return err
		}
		if base.DeviceID != b.DeviceID || base.Version >= b.Version {
			return wrong
		}
	} else {
		if e.End == 0 {
			e.End = e.Start
		}
		if e.Start < 1 || e.End < e.Start || e.End > b.LineCount {
			return wrong
		}
		p.LineStart, p.LineEnd = &e.Start, &e.End
	}
	if err := addDevices(ctx, q, id, []int64{b.DeviceID}); err != nil {
		return err
	}
	return q.CaseAddEvidence(ctx, p)
}
