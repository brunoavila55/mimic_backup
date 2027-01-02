package metrics

import (
	"context"
	"time"

	"mimic/internal/network/store"
)

// Spans are the periods of the charts, in hours, and the seconds between two points.
var Spans = map[int]int{1: 60, 6: 60, 24: 300, 168: 900, 720: 3600, 8760: 86400}

// Point is one moment of a chart.
type Point struct {
	At              time.Time
	Low, Mean, High float32
}

// History returns the points of each series. step is in seconds.
func History(ctx context.Context, q *store.Queries, ids []int64, since time.Time, step int) (map[int64][]Point, error) {
	out := make(map[int64][]Point, len(ids))
	add := func(id int64, at time.Time, low, mean, high float32) {
		out[id] = append(out[id], Point{at, low, mean, high})
	}
	since = since.Truncate(time.Duration(step) * time.Second)
	// By minute there are 7 days and by 5 minutes 90. The first parts are dropped whole, so stay inside.
	switch age := time.Since(since); {
	case age <= 26*time.Hour:
		rows, err := q.MinuteHistory(ctx, store.MinuteHistoryParams{Ids: ids, Since: since, Step: int32(step)}) //nolint:gosec // one of Spans
		for _, r := range rows {
			add(r.SeriesID, r.Bin, r.Low, r.Mean, r.High)
		}
		return out, err
	case age <= 80*24*time.Hour:
		rows, err := q.FiveMinuteHistory(ctx, store.FiveMinuteHistoryParams{Ids: ids, Since: since, Step: int32(step)}) //nolint:gosec // one of Spans
		for _, r := range rows {
			add(r.SeriesID, r.Bin, r.Low, r.Mean, r.High)
		}
		return out, err
	default:
		rows, err := q.HourHistory(ctx, store.HourHistoryParams{Ids: ids, Since: since, Step: int32(step)}) //nolint:gosec // one of Spans
		for _, r := range rows {
			add(r.SeriesID, r.Bin, r.Low, r.Mean, r.High)
		}
		return out, err
	}
}
