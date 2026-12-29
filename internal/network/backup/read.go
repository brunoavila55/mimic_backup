package backup

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"mimic/internal/network/redact"
	"mimic/internal/network/store"
)

// DeviceRef is the public subset used for matching and review.
type DeviceRef struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Role   string `json:"role"`
	Vendor string `json:"vendor"`
}

// Summary deliberately excludes both the original and all configuration text.
type Summary struct {
	ID             int64       `json:"id"`
	Device         *DeviceRef  `json:"device"`
	Version        int32       `json:"version"`
	Filename       string      `json:"filename"`
	Vendor         string      `json:"vendor"`
	Hostname       string      `json:"hostname"`
	UploadedByName string      `json:"uploaded_by_name"`
	UploadedAt     time.Time   `json:"uploaded_at"`
	LineCount      int32       `json:"line_count"`
	Released       bool        `json:"mcp_liberado"`
	ReleasedAt     *time.Time  `json:"released_at"`
	MaskCount      int32       `json:"mask_count"`
	SuspicionCount int32       `json:"suspicion_count"`
	Hold           *string     `json:"hold"`
	Candidates     []DeviceRef `json:"candidates"`
}

func summaries(ctx context.Context, q *store.Queries, id int64) ([]Summary, error) {
	rows, err := q.BackupSummaries(ctx, id)
	if err != nil {
		return nil, err
	}
	items := make([]Summary, 0, len(rows))
	for _, r := range rows {
		item := Summary{ID: r.ID, Version: r.Version, Filename: r.Filename, Vendor: r.Vendor, Hostname: r.Hostname,
			UploadedByName: r.UploadedByName, UploadedAt: r.UploadedAt, LineCount: r.LineCount, Released: r.McpLiberado,
			ReleasedAt: r.ReleasedAt, MaskCount: r.MaskCount, SuspicionCount: r.SuspicionCount}
		if err := json.Unmarshal(r.DeviceCandidates, &item.Candidates); err != nil {
			return nil, err
		}
		if r.DeviceID != nil {
			item.Device = &DeviceRef{*r.DeviceID, *r.DeviceName, *r.DeviceRole, *r.DeviceVendor}
		}
		if !item.Released && r.AiVisible {
			switch {
			case item.Device == nil:
				item.Hold = new("escolher_equipamento")
			case item.SuspicionCount > 0:
				item.Hold = new("trecho_suspeito")
			default:
				item.Hold = new("marca_nova")
			}
		}
		items = append(items, item)
	}
	return items, nil
}

// Pending lists all versions that require user intervention.
func (s *Service) Pending(ctx context.Context) ([]Summary, error) {
	return summaries(ctx, store.New(s.db), 0)
}

// Get returns a single backup's review status.
func Get(ctx context.Context, q *store.Queries, id int64) (Summary, error) {
	items, err := summaries(ctx, q, id)
	if err != nil {
		return Summary{}, err
	}
	if len(items) == 0 {
		return Summary{}, pgx.ErrNoRows
	}
	return items[0], nil
}

// Page contains masked text only. Span line numbers remain absolute.
type Page struct {
	BackupID   int64         `json:"backup_id"`
	LineCount  int32         `json:"line_count"`
	From       int           `json:"from"`
	Lines      []string      `json:"lines"`
	Masks      []redact.Span `json:"masks"`
	Suspicions []redact.Span `json:"suspicions"`
}

// Text reads one range of the masked document.
func (s *Service) Text(ctx context.Context, id int64, from, limit int) (Page, error) {
	if from < 1 || limit < 1 || limit > 5000 {
		return Page{}, Invalid("Informe uma linha inicial positiva e um limite entre 1 e 5000.")
	}
	row, err := store.New(s.db).BackupReviewText(ctx, id)
	if err != nil {
		return Page{}, err
	}
	lines := strings.Split(row.MaskedText, "\n")
	first := min(from-1, len(lines))
	last := min(first+limit, len(lines))
	page := Page{BackupID: id, LineCount: row.LineCount, From: from, Lines: lines[first:last], Masks: []redact.Span{}, Suspicions: []redact.Span{}}
	for _, set := range []struct {
		raw  json.RawMessage
		dest *[]redact.Span
	}{{row.Masks, &page.Masks}, {row.Suspicions, &page.Suspicions}} {
		var spans []redact.Span
		if err := json.Unmarshal(set.raw, &spans); err != nil {
			return Page{}, err
		}
		for _, v := range spans {
			if v.Line >= from && v.Line <= last {
				*set.dest = append(*set.dest, v)
			}
		}
	}
	return page, nil
}

// Comparison pairs two versions of a single device.
type Comparison struct {
	From  Summary `json:"from"`
	To    Summary `json:"to"`
	Hunks []Hunk  `json:"hunks"`
}

// Compare defaults to the previous version.
func (s *Service) Compare(ctx context.Context, id, against int64) (Comparison, error) {
	q := store.New(s.db)
	to, err := Get(ctx, q, id)
	if err != nil {
		return Comparison{}, err
	}
	if to.Device == nil {
		return Comparison{}, Invalid("Escolha o equipamento antes de comparar versões.")
	}
	if against == 0 {
		against, err = q.EarlierBackup(ctx, store.EarlierBackupParams{DeviceID: &to.Device.ID, Version: to.Version - 1})
		if err != nil {
			return Comparison{}, err
		}
	}
	from, err := Get(ctx, q, against)
	if err != nil {
		return Comparison{}, err
	}
	if from.Device == nil || from.Device.ID != to.Device.ID {
		return Comparison{}, Invalid("Escolha duas versões do mesmo equipamento.")
	}
	a, err := q.BackupReviewText(ctx, against)
	if err != nil {
		return Comparison{}, err
	}
	b, err := q.BackupReviewText(ctx, id)
	if err != nil {
		return Comparison{}, err
	}
	return Comparison{from, to, Diff(strings.Split(a.MaskedText, "\n"), strings.Split(b.MaskedText, "\n"), 3)}, nil
}
