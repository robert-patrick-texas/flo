package rebuild

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/jobs"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// span is the part of one day that a rebuild changes.
type span struct {
	partition uint32
	from, to  time.Time
	least     time.Time // where its totals can begin
	needs     []uint32  // the days whose records its totals come from
}

// days gives the days of the period that still have their records, and counts the others. The first hour of a day holds a part of the
// records of the day before: where those are gone, the rebuild begins an hour later, or it would lose that part.
func (w *work) days(ctx context.Context) (out []span, gone int, err error) {
	there, err := w.whole(ctx)
	if err != nil {
		return nil, 0, err
	}
	if err := w.settle(ctx, there); err != nil {
		return nil, 0, err
	}
	removed, err := numbersOf(ctx, w.flows, removedDays)
	if err != nil {
		return nil, 0, err
	}
	// A month after the period says nothing of it: it went while the clock was ahead.
	hours, err := chdb.Number(ctx, w.flows, "SELECT toUInt64(toUnixTimestamp(max(until))) AS n FROM removed_part WHERE table = 'interface_1h' AND partition <= "+w.to.Format("200601"))
	if err != nil {
		return nil, 0, err
	}
	whole := func(t time.Time) bool { return slices.Contains(there, ymd(t)) }
	for d := w.from.Truncate(day); d.Before(w.to); d = d.Add(day) {
		x := span{partition: ymd(d), to: model.Earlier(d.Add(day), w.to), least: d}
		had := func(from time.Time, length time.Duration) (bool, error) {
			n, err := chdb.Number(ctx, w.flows, fmt.Sprintf("SELECT count() AS n FROM (SELECT 1 FROM interface_1h WHERE time >= %d AND time < %d LIMIT 1)", from.Unix(), from.Add(length).Unix()))
			return n > 0 || slices.Contains(removed, ymd(from)), err
		}
		if !whole(d) {
			lost, err := had(d, day)
			if err != nil {
				return nil, 0, err
			}
			if lost {
				gone++
			}
			continue
		}
		if !whole(d.Add(-day)) {
			lost, err := had(d.Add(-hour), hour)
			if err != nil {
				return nil, 0, err
			}
			if lost || d.Unix() <= int64(hours) { // the hours went early too, so nobody knows
				x.least = d.Add(hour)
			}
		}
		for _, near := range []time.Time{d.Add(-day), d, d.Add(day)} {
			if whole(near) {
				x.needs = append(x.needs, ymd(near))
			}
		}
		if x.from = model.Later(x.least, w.from); x.from.Before(x.to) {
			out = append(out, x)
		}
	}
	return out, gone, nil
}

// removedDays asks for the days whose records went early. One that was still to come then, by a clock that was ahead, has all of its records.
const removedDays = "SELECT partition AS n FROM removed_part WHERE table = 'flow' AND toYYYYMMDD(until - 1) >= partition"

// whole gives the days that have all their records.
func (w *work) whole(ctx context.Context) ([]uint32, error) {
	return numbersOf(ctx, w.flows, `SELECT DISTINCT toUInt32OrZero(partition) AS n FROM system.parts WHERE database = currentDatabase() AND active AND table = 'flow'
		AND n NOT IN (`+removedDays+")")
}

// settle ends the correction of each day that an earlier try left half done, and whose records went since: its other totals stay as they were.
func (w *work) settle(ctx context.Context, whole []uint32) error {
	half, err := numbersOf(ctx, w.flows, "SELECT DISTINCT day AS n FROM half_day")
	for _, n := range half {
		if err == nil && !slices.Contains(whole, n) {
			err = chdb.Exec(ctx, w.flows, fmt.Sprintf("ALTER TABLE half_day DROP PARTITION %d", n))
		}
	}
	return err
}

// still says in an error that records went which the totals of a day come from: by their age, a limit or a person. A total of what is left would
// be too small, and nobody could make it again. Records are written down before they go, so what was read before this question was whole. The next
// try leaves out what is gone.
func (w *work) still(ctx context.Context, d span) error {
	whole, err := w.whole(ctx)
	if err == nil && slices.ContainsFunc(d.needs, func(n uint32) bool { return !slices.Contains(whole, n) }) {
		return jobs.Away(errors.New("flow records of this day or the one before went while they were corrected, so their totals stay as they are"), time.Minute)
	}
	return err
}

func ymd(t time.Time) uint32 { return uint32(t.Year()*10_000 + int(t.Month())*100 + t.Day()) }
