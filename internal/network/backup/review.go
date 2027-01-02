package backup

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"mimic/internal/network/redact"
	"mimic/internal/network/store"
)

type ruleSet []struct {
	rule    redact.Rule
	through *int64
}

func (rs ruleSet) forBackup(id int64) []redact.Rule {
	var rules []redact.Rule
	for _, r := range rs {
		if r.through == nil || id != 0 && id <= *r.through {
			rules = append(rules, r.rule)
		}
	}
	return rules
}

func ruleAAD(id int64) []byte { return []byte(fmt.Sprintf("redaction_rules/%d/literal", id)) }

func (c change) rules(ctx context.Context) (ruleSet, error) {
	rows, err := c.EncryptedBackupRules(ctx)
	if err != nil {
		return nil, err
	}
	set := make(ruleSet, len(rows))
	for i, r := range rows {
		set[i].through = r.AppliesThrough
		set[i].rule.KeyPrefix = r.KeyPrefix
		if r.LiteralEncrypted == nil {
			continue
		}
		if len(r.LiteralEncrypted) < c.Overhead() {
			return nil, errors.New("truncated rule")
		}
		literal, err := c.Open(nil, nil, r.LiteralEncrypted, ruleAAD(r.ID))
		if err != nil {
			return nil, fmt.Errorf("open rule: %w", err)
		}
		set[i].rule.Literal = string(literal)
	}
	return set, nil
}

// Masker returns how to hide the secrets of text that is not a backup, with the current rules.
func (s *Service) Masker(ctx context.Context) (func(lines []string) redact.Result, error) {
	var rules []redact.Rule
	err := s.mutate(ctx, 0, func(c change) error {
		set, err := c.rules(ctx)
		rules = set.forBackup(0)
		return err
	})
	return func(lines []string) redact.Result { return s.engine.Apply(lines, rules) }, err
}

// Selection uses Unicode code point positions in the masked text.
type Selection struct {
	Line  int `json:"line"`
	Start int `json:"start"`
	End   int `json:"end"`
}

// MaskResult shows the effect of a new global rule.
type MaskResult struct {
	RuleID      int64   `json:"rule_id"`
	Reprocessed int     `json:"reprocessed"`
	Backup      Summary `json:"backup"`
}

var (
	prefix = regexp.MustCompile(`(?:^|[\s;?&])([a-zA-Z][a-zA-Z0-9_.-]{0,63}\s*[:=])\s*["']?$`)
	common = regexp.MustCompile(`(?i)^(?:name|nome|admin|user|usuario|usuário|interface|address|password|senha|secret|segredo|token|community|comment|description|default|disabled|enabled|true|false|system|router(?:os)?|mikrotik|huawei|ethernet|bridge|network|local|port|vlan|public|private|access|config|configuration|service|ether\d+|[[:punct:]\s]+)$`)
)

func selected(b store.Backup, sel Selection) (string, string, error) {
	const invalid = Invalid("Selecione um trecho válido do texto mascarado.")
	lines := strings.Split(b.MaskedText, "\n")
	if sel.Line < 1 || sel.Line > len(lines) {
		return "", "", invalid
	}
	line := []rune(lines[sel.Line-1])
	if sel.Start < 0 || sel.End <= sel.Start || sel.End > len(line) {
		return "", "", invalid
	}
	var masks []redact.Span
	if err := json.Unmarshal(b.Masks, &masks); err != nil {
		return "", "", err
	}
	for _, m := range masks {
		if sel.Line == m.Line && sel.Start < m.End && sel.End > m.Start {
			return "", "", Invalid("Escolha um trecho que ainda não foi mascarado.")
		}
	}
	literal := strings.TrimSpace(string(line[sel.Start:sel.End]))
	if utf8.RuneCountInString(literal) < 4 || common.MatchString(literal) {
		return "", "", Invalid("Selecione pelo menos 4 caracteres específicos do segredo. Evite palavras comuns.")
	}
	key := capture(prefix, string(line[:sel.Start]))
	if strings.Contains(key, literal) {
		key = ""
	}
	return literal, key, nil
}

// Mask installs an encrypted literal and replays every original atomically.
func (s *Service) Mask(ctx context.Context, user, id int64, sel Selection) (MaskResult, error) {
	var out MaskResult
	err := s.mutate(ctx, user, func(c change) error {
		b, err := c.LoadBackupForReview(ctx, id)
		if err != nil {
			return err
		}
		literal, key, err := selected(b, sel)
		if err != nil {
			return err
		}
		out.RuleID, err = c.AddBackupRule(ctx, store.AddBackupRuleParams{KeyPrefix: key, CreatedBy: user})
		if err != nil {
			return err
		}
		sealed := c.encrypt([]byte(literal), ruleAAD(out.RuleID))
		if err := c.SealBackupRule(ctx, store.SealBackupRuleParams{ID: out.RuleID, LiteralEncrypted: sealed}); err != nil {
			return err
		}
		rules, err := c.rules(ctx)
		if err != nil {
			return err
		}
		ids, err := c.BackupIDsForReview(ctx)
		if err != nil {
			return err
		}
		for _, bid := range ids {
			if err := s.reprocess(ctx, c, bid, rules); err != nil {
				return err
			}
			out.Reprocessed++
		}
		if err := c.scrub(ctx, literal, s.engine.Placeholder(literal)); err != nil {
			return fmt.Errorf("scrub recorded text: %w", err)
		}
		if err := c.log(ctx, "regra_criada", out.RuleID); err != nil {
			return err
		}
		out.Backup, err = Get(ctx, c.Queries, id)
		return err
	})
	return out, err
}

// scrub removes a newly masked value from everything Claude Code recorded
// while the value was still visible.
func (c change) scrub(ctx context.Context, literal, mask string) error {
	quoted, err := json.Marshal(literal)
	if err != nil {
		return err
	}
	inJSON, err := c.JSONText(ctx, quoted)
	if err != nil {
		return err
	}
	if err := c.ScrubInventory(ctx, store.ScrubInventoryParams{Literal: literal, Mask: mask, JsonLiteral: inJSON[1 : len(inJSON)-1]}); err != nil {
		return err
	}
	if err := c.ScrubFindings(ctx, store.ScrubFindingsParams{Literal: literal, Mask: mask}); err != nil {
		return err
	}
	if err := c.ScrubEvidenceNotes(ctx, store.ScrubEvidenceNotesParams{Literal: literal, Mask: mask}); err != nil {
		return err
	}
	if err := c.ScrubAnalyses(ctx, store.ScrubAnalysesParams{Literal: literal, Mask: mask}); err != nil {
		return err
	}
	if err := c.ScrubCases(ctx, store.ScrubCasesParams{Literal: literal, Mask: mask}); err != nil {
		return err
	}
	return c.ScrubTopologyNotes(ctx, store.ScrubTopologyNotesParams{Literal: literal, Mask: mask})
}

// Position-independent fingerprints keep dismissals valid when a mask
// earlier on the same line changes width. Disambiguate repeated warnings.
func (s *Service) fingerprints(lines []string, spans []redact.Span) []string {
	keys := make([]string, len(spans))
	occurrences := map[string]int{}
	var runes []rune
	last := 0
	for i, v := range spans {
		if last != v.Line {
			runes = []rune(lines[v.Line-1])
			last = v.Line
		}
		mac := hmac.New(sha256.New, s.hmacKey)
		_, _ = fmt.Fprintf(mac, "%d:%s:%s", v.Line, v.Cause, string(runes[v.Start:v.End]))
		key := hex.EncodeToString(mac.Sum(nil))
		occurrences[key]++
		keys[i] = fmt.Sprintf("%s:%d", key, occurrences[key])
	}
	return keys
}

func (s *Service) reprocess(ctx context.Context, c change, id int64, rules ruleSet) error {
	b, err := c.LoadBackupForReview(ctx, id)
	if err != nil {
		return err
	}
	lines, err := c.original(b)
	if err != nil {
		return err
	}
	result := s.engine.Apply(lines, rules.forBackup(id))
	var old []redact.Span
	if err := json.Unmarshal(b.Suspicions, &old); err != nil {
		return err
	}
	known := map[string]bool{}
	for _, key := range s.fingerprints(strings.Split(b.MaskedText, "\n"), old) {
		known[key] = true
	}
	dismissed := map[string]bool{}
	for _, key := range b.Dismissed {
		dismissed[key] = true
	}
	alerts := []redact.Span{}
	added := false
	for i, key := range s.fingerprints(result.Lines, result.Suspicions) {
		if !dismissed[key] {
			alerts = append(alerts, result.Suspicions[i])
			added = added || !known[key]
		}
	}
	masks, _ := json.Marshal(result.Masks)
	warnings, _ := json.Marshal(alerts)
	if err := c.UpdateBackupReview(ctx, store.UpdateBackupReviewParams{ID: id, MaskedText: strings.Join(result.Lines, "\n"), Masks: masks, Suspicions: warnings, Dismissed: b.Dismissed}); err != nil {
		return err
	}
	if b.McpLiberado && added {
		if err := c.HoldBackup(ctx, id); err != nil {
			return err
		}
		return c.log(ctx, "backup_bloqueado", id)
	}
	if !b.McpLiberado && len(alerts) == 0 {
		_, err = c.release(ctx, id, false)
	}
	return err
}

// Remask applies the current masking to files stored by an older Mimic, whose
// masks may have been weaker. It returns how many changed.
func (s *Service) Remask(ctx context.Context) (int, error) {
	ids, err := store.New(s.db).BackupIDsForReview(ctx)
	if err != nil {
		return 0, err
	}
	changed := 0
	var errs []error
	for _, id := range ids {
		if ctx.Err() != nil {
			break
		}
		// One transaction per file, so uploads and reviews do not wait for all of them.
		err := s.mutate(ctx, 0, func(c change) error {
			b, err := c.LoadBackupForReview(ctx, id)
			if err != nil {
				return err
			}
			lines, err := c.original(b)
			if err != nil {
				return err
			}
			rules, err := c.rules(ctx)
			if err != nil {
				return err
			}
			if strings.Join(s.engine.Apply(lines, rules.forBackup(id)).Lines, "\n") == b.MaskedText {
				return nil
			}
			changed++
			return s.reprocess(ctx, c, id, rules)
		})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			errs = append(errs, fmt.Errorf("backup %d: %w", id, err))
		}
	}
	return changed, errors.Join(errs...)
}

// Dismiss records only an existing warning. Recompute all occurrences from
// the original so a second dismissal on the same line keeps its identity.
func (s *Service) Dismiss(ctx context.Context, user, id int64, sel Selection) (Summary, error) {
	var out Summary
	err := s.mutate(ctx, user, func(c change) error {
		b, err := c.LoadBackupForReview(ctx, id)
		if err != nil {
			return err
		}
		rules, err := c.rules(ctx)
		if err != nil {
			return err
		}
		lines, err := c.original(b)
		if err != nil {
			return err
		}
		result := s.engine.Apply(lines, rules.forBackup(id))
		keys := s.fingerprints(result.Lines, result.Suspicions)
		var alerts []redact.Span
		if err := json.Unmarshal(b.Suspicions, &alerts); err != nil {
			return err
		}
		for i, v := range result.Suspicions {
			if sel != (Selection{v.Line, v.Start, v.End}) || !slices.Contains(alerts, v) {
				continue
			}
			b.Dismissed = append(b.Dismissed, keys[i])
			alerts = slices.DeleteFunc(alerts, func(a redact.Span) bool { return a == v })
			warnings, _ := json.Marshal(alerts)
			if err := c.UpdateBackupReview(ctx, store.UpdateBackupReviewParams{ID: id, MaskedText: b.MaskedText, Masks: b.Masks, Suspicions: warnings, Dismissed: b.Dismissed}); err != nil {
				return err
			}
			if _, err := c.release(ctx, id, false); err != nil {
				return err
			}
			if err := c.log(ctx, "suspeita_descartada", id); err != nil {
				return err
			}
			out, err = Get(ctx, c.Queries, id)
			return err
		}
		return Invalid("Escolha um trecho suspeito destacado e tente de novo.")
	})
	return out, err
}

// DeleteRule retires a rule for future uploads without exposing older files.
func (s *Service) DeleteRule(ctx context.Context, user, id int64) error {
	return s.mutate(ctx, user, func(c change) error {
		n, err := c.RetireBackupRule(ctx, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return pgx.ErrNoRows
		}
		return c.log(ctx, "regra_excluida", id)
	})
}
