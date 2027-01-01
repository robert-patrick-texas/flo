package chstore

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/spool"
)

// wholeDays is how many days of the summaries by minutes always stay, beside the day of now.
const wholeDays = 7

// dropEarly removes one part before its time when a limit is exceeded, and gives the words for it. The oldest day of flow records goes first. When
// only the newest one is left, the oldest part of the largest summary goes. What always stays: see mayGo. Coverage, counters and the state of
// routers never go.
func (s *Store) dropEarly(ctx context.Context, db *chpool.Pool, own parts, gone removed, x space, sure bool) (note string, err error) {
	keep, now := s.o.Keep(), s.o.Clock.Now()
	var next table
	var part uint32
	var largest, share uint64
	for _, t := range tables {
		list := t.mayGo(own[t.name], now)
		for _, p := range list {
			share += own[t.name][p]
		}
		if size := own.bytes(t.name); len(list) > 0 && next.name != "flow" && (t.name == "flow" || size > largest) {
			next, part, largest = t, list[0], size
		}
	}
	limit := keep.nearest(x)
	others := limit.By != maxSize && keep.Apart == 0 && share*100 < x.used*s.least
	if i := slices.IndexFunc(keep.limits(x), func(l Limit) bool { return l.By == maxSize && l.Over() }); others && i >= 0 {
		others, limit = false, keep.limits(x)[i] // whatever else is on the disk, flo takes too much itself
	}
	switch {
	case next.name == "":
		return keep.excess("is", limit) + ", and flo can remove nothing more before its time. flo always keeps the newest day of flow records, " +
			"and 7 days of the summaries by minutes. Of those by the hour it keeps this month and the last one. Make space on the disk, give flo a larger one, or raise the limit. A person can remove more: flo flows remove", nil
	case others:
		return fmt.Sprintf("%s, and what flo may remove early takes less than %d%% of what is used. "+
			"That would not help, so flo removes nothing early. Make space on that disk, or give flo a larger one of its own.", keep.excess("is", limit), s.least), nil
	case next.name != "flow" && !sure && keep.Apart == 0: // the summaries of the demo are made up: they go before anything real, by any clock
		return unsure(now), nil
	}
	if err := s.take(ctx, db, gone, next, part, byLimit); err != nil {
		return "", err
	}
	// The excess is small, as flo looks each minute: two sums would look the same.
	why := fmt.Sprintf("%s: %s over the limit of %s. So flo removed ", keep.excess("was", limit), spool.Size(limit.Counts-limit.Allows), spool.Size(limit.Allows))
	end := next.end(part)
	if next.name == "flow" {
		return why + "the flow records of " + end.AddDate(0, 0, -1).Format(time.DateOnly) + " before their time. The summaries stay.", nil
	}
	return fmt.Sprintf("%sthe oldest part of the summary %q before its time: only the newest day of flow records was left. This summary now begins on %s.", why, SummaryName(next.name), end.Format(time.DateOnly)), nil
}

// mayGo gives the partitions of a table that may go before their time, the oldest first. What stays: of the flow records the newest day, and what
// is still to come by the clock. Of a summary by minutes 7 whole days, and of one by the hour this month and the one before.
func (t table) mayGo(list map[uint32]uint64, now time.Time) (out []uint32) {
	now = now.UTC()
	from := time.Date(now.Year(), now.Month(), now.Day()-wholeDays, 0, 0, 0, 0, time.UTC)
	switch {
	case t.name == "flow":
		from = time.Time{}
		for p := range list {
			if day := t.end(p).AddDate(0, 0, -1); !day.After(now) && day.After(from) {
				from = day
			}
		}
	case !t.day:
		from = time.Date(now.Year(), now.Month()-1, 1, 0, 0, 0, 0, time.UTC)
	}
	for _, p := range slices.Sorted(maps.Keys(list)) {
		if !t.end(p).After(from) {
			out = append(out, p)
		}
	}
	return out
}
