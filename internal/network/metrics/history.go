package metrics

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"mimic/internal/network/store"
)

// Spans are the periods of the charts, in hours, and the seconds between two points.
var Spans = map[int]int{1: 60, 6: 60, 24: 300, 168: 900, 720: 3600, 8760: 86400}

// Point is one moment of a chart.
type Point struct {
	At              time.Time
	Low, Mean, High float32
}

// Charts finds the points of the charts: in the database for what came by SNMP, and in Zabbix, when a
// person asks, for what comes from there.
type Charts struct {
	Q      *store.Queries
	Zabbix Zabbix
}

// History returns the points of each series. step is in seconds, and the one that comes back can be
// larger, when Zabbix measures less often.
func (c Charts) History(ctx context.Context, ids []int64, since time.Time, step int) (map[int64][]Point, int, error) {
	sources, err := c.Q.SeriesSources(ctx, ids)
	if err != nil {
		return nil, step, err
	}
	var own []int64
	type group struct {
		server int64
		kind   int
	}
	outside := map[group][]store.SeriesSourcesRow{}
	for _, s := range sources {
		switch {
		case s.Item == "":
			own = append(own, s.ID)
		case s.ZabbixID != nil:
			g := group{*s.ZabbixID, int(s.ItemType)}
			outside[g] = append(outside[g], s)
		}
	}
	out := map[int64][]Point{}
	if len(own) > 0 {
		if out, err = history(ctx, c.Q, own, since, step); err != nil {
			return nil, step, err
		}
	}
	for g, list := range outside {
		server, err := OpenZabbix(ctx, c.Q, g.server)
		if err != nil {
			return nil, step, err
		}
		items := make([]string, len(list))
		for i, s := range list {
			items[i] = s.Item
		}
		points, err := c.raw(ctx, server, items, g.kind, since)
		if err != nil {
			return nil, step, err
		}
		for _, s := range list {
			for _, p := range points[s.Item] {
				f := float32(s.Factor)
				out[s.ID] = append(out[s.ID], Point{p.At, p.Low * f, p.Mean * f, p.High * f})
			}
			if s.Kind == In || s.Kind == Out {
				step = max(step, pace(out[s.ID], step))
			} else {
				out[s.ID] = hold(out[s.ID], step)
			}
		}
	}
	if len(outside) > 0 {
		for id, list := range out {
			out[id] = gather(list, step)
		}
	}
	return out, step, nil
}

// ItemHistory returns the points of one item of a Zabbix, known or not by Mimic.
func (c Charts) ItemHistory(ctx context.Context, server int64, item Item, since time.Time, step int) ([]Point, int, error) {
	z, err := OpenZabbix(ctx, c.Q, server)
	if err != nil {
		return nil, step, err
	}
	points, err := c.raw(ctx, z, []string{item.ID}, item.Type, since)
	if err != nil {
		return nil, step, err
	}
	list := points[item.ID]
	step = max(step, pace(list, step))
	return gather(list, step), step, nil
}

// raw gets the values of a day or less, and the sums by hour of more than that. Each Zabbix decides for
// how long it keeps the values, so without them the sums are used.
func (c Charts) raw(ctx context.Context, server ZabbixServer, items []string, kind int, since time.Time) (map[string][]Point, error) {
	if time.Since(since) <= 26*time.Hour {
		points, whole, err := c.Zabbix.History(ctx, server, items, kind, since)
		if err != nil || whole && len(points) > 0 {
			return points, err
		}
	}
	return c.Zabbix.Trends(ctx, server, items, since)
}

// pace is the usual time between two points, in whole minutes, when it is longer than step.
func pace(list []Point, step int) int {
	if len(list) < 3 {
		return step
	}
	gaps := make([]int, len(list)-1)
	for i := range gaps {
		gaps[i] = int(list[i+1].At.Sub(list[i].At).Seconds())
	}
	slices.Sort(gaps)
	usual := (gaps[len(gaps)/2] + 30) / 60 * 60
	if usual <= step {
		return step
	}
	return min(usual, 86400)
}

// hold repeats a value until the next one. Many templates throw away a temperature that did not change,
// and send it again only once an hour.
func hold(list []Point, step int) []Point {
	out := make([]Point, 0, len(list))
	each := time.Duration(step) * time.Second
	for i, p := range list {
		out = append(out, p)
		next := time.Now()
		if i+1 < len(list) {
			next = list[i+1].At
		}
		if next.Sub(p.At) > 65*time.Minute {
			continue
		}
		for at := p.At.Add(each); at.Before(next); at = at.Add(each) {
			out = append(out, Point{at, p.Mean, p.Mean, p.Mean})
		}
	}
	return out
}

// gather puts together the points of each step. The list is in order.
func gather(list []Point, step int) []Point {
	out := []Point{}
	var sum float64
	n := 0
	for _, p := range list {
		at := time.Unix(p.At.Unix()/int64(step)*int64(step), 0)
		if len(out) == 0 || !out[len(out)-1].At.Equal(at) {
			out, sum, n = append(out, Point{at, p.Low, p.Mean, p.High}), 0, 0
		}
		last := &out[len(out)-1]
		n++
		sum += float64(p.Mean)
		last.Low, last.High, last.Mean = min(last.Low, p.Low), max(last.High, p.High), float32(sum/float64(n))
	}
	return out
}

func history(ctx context.Context, q *store.Queries, ids []int64, since time.Time, step int) (map[int64][]Point, error) {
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

// FindItem gets one item by its number, if it belongs to the host.
func (c Charts) FindItem(ctx context.Context, server int64, host, id string) (Item, error) {
	z, err := OpenZabbix(ctx, c.Q, server)
	if err != nil {
		return Item{}, err
	}
	list, err := c.Zabbix.Last(ctx, z, []string{id})
	if err != nil {
		return Item{}, err
	}
	if len(list) != 1 || list[0].Host != host || list[0].Type != 0 && list[0].Type != 3 {
		return Item{}, pgx.ErrNoRows
	}
	return list[0], nil
}
