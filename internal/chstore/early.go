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

// wholePairs is how many days of Host pairs always stay.
const wholePairs = 2

// pairShare is how much of a disk Host pairs may take.
func (k Keep) pairShare(disk uint64) uint64 { return disk / 100 * uint64(k.PairPercent) }

// PairsFull says that a day of Host pairs would go again at once: they take all that they may, and it would be the oldest one. That is never so for a day
// that is there: made again, it takes no more room.
func (k Keep) PairsFull(ctx context.Context, db *chpool.Pool, now, day time.Time) (bool, error) {
	own, _, err := partitions(ctx, db, "")
	if err != nil {
		return false, err
	}
	t := named(HostPairs)
	p := t.partition(uint32(day.Unix()))
	if _, there := own[t.name][p]; there {
		return false, nil
	}
	_, all, err := disk(ctx, db)
	if err != nil || own.bytes(t.name) < k.pairShare(all) {
		return false, err
	}
	with := map[uint32]uint64{p: 0}
	maps.Copy(with, own[t.name])
	first := t.mayGo(with, now)
	return len(first) > 0 && first[0] == p, nil
}

// holdPairs removes the oldest days of Host pairs while they take more than their share of the disk (retention.pair_percent). freed: one went, and the
// disk gets its space within the next minute.
func (s *Store) holdPairs(ctx context.Context, db *chpool.Pool, own parts, gone removed, disk uint64) (freed bool, err error) {
	t, share := named(HostPairs), s.o.Keep().pairShare(disk)
	for _, p := range t.mayGo(own[t.name], s.o.Clock.Now()) {
		if own.bytes(t.name) <= share {
			break
		}
		if err := s.take(ctx, db, gone, t, p, byShare); err != nil {
			return freed, err
		}
		freed = true
		delete(own[t.name], p)
	}
	return freed, nil
}

// dropEarly removes one part before its time when a limit is exceeded, and gives the words for it. The oldest day of Host pairs goes first when it has
// no flow records any more, and then the oldest day of flow records. When only the newest one is left, the oldest part of the largest summary goes.
// What always stays: see mayGo. Coverage, counters and the state of routers never go.
func (s *Store) dropEarly(ctx context.Context, db *chpool.Pool, own parts, gone removed, x space, sure bool) (note string, err error) {
	keep, now := s.o.Keep(), s.o.Clock.Now()
	var next table
	var part uint32
	var largest, share uint64
	for _, t := range tables {
		list := t.mayGo(own[t.name], now)
		if t.name == HostPairs {
			list = slices.DeleteFunc(list, func(p uint32) bool { _, there := own["flow"][p]; return there })
		}
		for _, p := range list {
			share += own[t.name][p]
		}
		if size := own.bytes(t.name); len(list) > 0 && (t.name == HostPairs || next.name != "flow" && (t.name == "flow" || size > largest)) {
			next, part, largest = t, list[0], size // Host pairs are the last of the tables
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
			"and 7 days of the summaries by minutes. Of those by the hour it keeps this month and the last one. Of Host pairs it keeps 2 days. Make space on the disk, give flo a larger one, or raise the limit. A person can remove more: flo flows remove", nil
	case others:
		return fmt.Sprintf("%s, and what flo may remove early takes less than %d%% of what is used. "+
			"That would not help, so flo removes nothing early. Make space on that disk, or give flo a larger one of its own.", keep.excess("is", limit), s.least), nil
	case next.name != "flow" && next.name != HostPairs && !sure && keep.Apart == 0: // the summaries of the demo are made up: they go before anything real, by any clock
		return unsure(now), nil
	}
	if err := s.take(ctx, db, gone, next, part, byLimit); err != nil {
		return "", err
	}
	// The excess is small, as flo looks each minute: two sums would look the same.
	why := fmt.Sprintf("%s: %s over the limit of %s. So flo removed ", keep.excess("was", limit), spool.Size(limit.Counts-limit.Allows), spool.Size(limit.Allows))
	end := next.end(part)
	switch next.name {
	case HostPairs:
		return why + "the Host pairs of " + end.AddDate(0, 0, -1).Format(time.DateOnly) + " before their time. That day has no flow records any more.", nil
	case "flow":
		return why + "the flow records of " + end.AddDate(0, 0, -1).Format(time.DateOnly) + " before their time. The summaries stay.", nil
	}
	return fmt.Sprintf("%sthe oldest part of the summary %q before its time: only the newest day of flow records was left. This summary now begins on %s.", why, SummaryName(next.name), end.Format(time.DateOnly)), nil
}

// mayGo gives the partitions of a table that may go before their time, the oldest first. What stays: of the flow records the newest day, and what
// is still to come by the clock. Of Host pairs the newest 2 days. Of a summary by minutes 7 whole days, and of one by the hour this month and the one
// before.
func (t table) mayGo(list map[uint32]uint64, now time.Time) (out []uint32) {
	now = now.UTC()
	from := time.Date(now.Year(), now.Month(), now.Day()-wholeDays, 0, 0, 0, 0, time.UTC)
	switch {
	case t.name == "flow", t.name == HostPairs:
		var days []time.Time // the newest one first
		for _, p := range slices.Backward(slices.Sorted(maps.Keys(list))) {
			if day := t.end(p).AddDate(0, 0, -1); !day.After(now) {
				days = append(days, day)
			}
		}
		stay := map[string]int{"flow": 1, HostPairs: wholePairs}[t.name]
		if from = (time.Time{}); len(days) >= stay {
			from = days[stay-1]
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
