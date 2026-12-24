// Package queue orders and hands out the backups that Claude Code has to read.
package queue

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"mimic/internal/network/store"
)

// Enqueue replaces the previous queue entry, but preserves historical inventory.
// The caller owns the transaction. Out-of-order releases never replace a newer backup.
func Enqueue(ctx context.Context, q *store.Queries, id int64) error {
	target, err := q.QueueTarget(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("lock queue target: %w", err)
	}
	if _, err = q.QueueInsert(ctx, id); errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("insert queue entry: %w", err)
	}
	prev, err := q.QueuePrevious(ctx, store.QueuePreviousParams{DeviceID: &target.DeviceID, Version: target.Version})
	if err == nil && len(prev.Delivered) > 0 {
		if err = carry(ctx, q, prev, target); err != nil {
			return fmt.Errorf("carry inventory: %w", err)
		}
	} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("load previous backup: %w", err)
	}
	if err = q.QueueRetire(ctx, store.QueueRetireParams{DeviceID: &target.DeviceID, Version: target.Version}); err != nil {
		return fmt.Errorf("retire queue entry: %w", err)
	}
	return Reprioritize(ctx, q)
}

func carry(ctx context.Context, q *store.Queries, prev store.QueuePreviousRow, target store.QueueTargetRow) error {
	mapping := lineMap(strings.Split(prev.MaskedText, "\n"), strings.Split(target.MaskedText, "\n"))
	copied := store.QueueCopyItemsParams{OldID: prev.ID, NewID: target.ID}
	delivered := Ranges{}
	// An item is reusable only if its entire evidence is one contiguous, unchanged run.
	for _, span := range prev.Delivered {
		for i := span.Lower.Int32; i < span.Upper.Int32 && int(i) < len(mapping); {
			start := i
			i++
			if mapping[start] == 0 {
				continue
			}
			delta := mapping[start] - start
			for i < span.Upper.Int32 && int(i) < len(mapping) && mapping[i] != 0 && mapping[i]-i == delta {
				i++
			}
			copied.Starts = append(copied.Starts, start)
			copied.Ends = append(copied.Ends, i-1)
			copied.Deltas = append(copied.Deltas, delta)
			delivered = append(delivered, pgtype.Range[pgtype.Int4]{
				Lower: pgtype.Int4{Int32: start + delta, Valid: true}, Upper: pgtype.Int4{Int32: i + delta, Valid: true},
				LowerType: pgtype.Inclusive, UpperType: pgtype.Exclusive, Valid: true,
			})
		}
	}
	if err := q.QueueCarry(ctx, store.QueueCarryParams{BackupID: target.ID, BaseBackupID: &prev.ID, Delivered: delivered}); err != nil {
		return err
	}
	if len(copied.Starts) == 0 {
		return nil
	}
	return q.QueueCopyItems(ctx, copied)
}

// Reprioritize recomputes the order after a change in paths or device roles.
func Reprioritize(ctx context.Context, q *store.Queries) error { return q.QueueReprioritize(ctx) }

// Ranges holds canonical PostgreSQL half-open intervals of delivered lines.
type Ranges = pgtype.Multirange[pgtype.Range[pgtype.Int4]]

// Span uses the inclusive, one-based numbering shown to the reader.
type Span struct {
	Start int32 `json:"inicio"`
	End   int32 `json:"fim"`
}

// Coverage rounds down so that a single missing line never displays as 100%.
func Coverage(lines int32, delivered Ranges) (int, []Span) {
	missing := []Span{}
	next, read := int32(1), int64(0)
	for _, r := range delivered {
		if next < r.Lower.Int32 {
			missing = append(missing, Span{next, r.Lower.Int32 - 1})
		}
		next = r.Upper.Int32
		read += int64(next - r.Lower.Int32)
	}
	if next <= lines {
		missing = append(missing, Span{next, lines})
	}
	if lines <= 0 {
		return 0, missing
	}
	return int(100 * read / int64(lines)), missing
}

// ErrReservation means the caller must acquire a fresh lease.
var ErrReservation = errors.New("reserva inválida ou vencida. Use proximo_da_fila e o leitura_id recebido com o mesmo token")

// Next atomically claims one available entry. No rows means the queue is empty or busy.
func Next(ctx context.Context, q *store.Queries, token int64) (store.ReadingQueue, error) {
	return q.QueueReserve(ctx, &token)
}

// Renew validates ownership and locks the reading for the caller's transaction.
func Renew(ctx context.Context, q *store.Queries, token int64, id string) (store.ReadingQueue, error) {
	var uuid pgtype.UUID
	if uuid.Scan(id) != nil || !uuid.Valid {
		return store.ReadingQueue{}, ErrReservation
	}
	row, err := q.QueueRenew(ctx, store.QueueRenewParams{ReservationID: uuid, ReservedBy: &token})
	if errors.Is(err, pgx.ErrNoRows) {
		return row, ErrReservation
	}
	return row, err
}

// Deliver accounts only for complete lines sent by the reading tool.
func Deliver(ctx context.Context, q *store.Queries, token int64, r store.ReadingQueue, first, last int32) error {
	n, err := q.QueueDeliver(ctx, store.QueueDeliverParams{BackupID: r.BackupID, TokenID: &token, ReservationID: r.ReservationID, FirstLine: first, LastLine: last})
	if err == nil && n != 1 {
		return ErrReservation
	}
	return err
}

// Result describes coverage when a lease is returned.
type Result struct {
	BackupID int64  `json:"backup_id"`
	Status   string `json:"situacao"`
	Coverage int    `json:"cobertura"`
	Missing  []Span `json:"faltam"`
}

// Finish frees the lease while preserving coverage for partial readings.
func Finish(ctx context.Context, db *pgxpool.Pool, token int64, id string) (Result, error) {
	var result Result
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		q := store.New(tx)
		r, err := Renew(ctx, q, token, id)
		if err != nil {
			return err
		}
		b, err := q.QueueInfo(ctx, r.BackupID)
		if err != nil {
			return err
		}
		result.BackupID = r.BackupID
		result.Coverage, result.Missing = Coverage(b.LineCount, r.Delivered)
		result.Status = "parcial"
		if result.Coverage == 100 {
			result.Status = "lido"
		}
		return q.QueueFinish(ctx, store.QueueFinishParams{ID: r.ID, Status: result.Status})
	})
	return result, err
}
