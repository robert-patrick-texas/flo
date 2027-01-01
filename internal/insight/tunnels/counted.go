package tunnels

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/tally"
)

// This file says for which time the outside is counted. The inside is there as soon as flod has stored it, and flo-worker counts the outside later. Where the
// two are not about the same time, a part of the one would stand beside the whole of the other.

// longest is how long one record can last: its time in flow is that of its start.
const longest = time.Hour

// choosePeriod ends the period where the outside is counted, as a rule a minute or two after the flows.
func (r *report) choosePeriod(ctx context.Context, t model.TimeRange) error {
	from, to, err := r.Questions.CapacityPeriod(t, short)
	if err != nil {
		return err
	}
	states, err := r.Questions.Counted(ctx, tally.Tunnels)
	if err != nil {
		return err
	}
	whole := r.countedTo(states)
	r.period = period{from: from, to: to, table: "tunnel_5m", of: short}
	if r.counting || len(r.list) == 0 {
		return r.head(ctx)
	}
	byHour, err := r.readKept(ctx, from, to.Sub(from) > longFrom)
	if err != nil {
		return err
	}
	if byHour {
		r.period = period{from: from.Truncate(time.Hour), table: "tunnel_1h", of: time.Hour}
	}
	late, err := r.uncounted(ctx, states, earlier(to, whole))
	if err != nil {
		return err
	}
	if r.period.to = late.Truncate(r.period.of); r.period.to.Before(r.period.from) {
		r.period.to = r.period.from
	}
	return r.head(ctx)
}

func earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// countedTo gives the moment before which every step is counted, but for batches that came since. It also says whether the stored days are still to be counted.
func (r *report) countedTo(states map[uint16]tally.State) (whole time.Time) {
	for _, s := range states {
		if s.Until == 0 || s.Rule != r.table.Mark() {
			r.counting = true
			continue
		}
		until := time.Unix(int64(s.Until), 0).UTC()
		if r.until.IsZero() || until.Before(r.until) {
			r.until = until
		}
		if until = model.Settled(until); s.Batch != s.Taken { // from here on the tables can hold a part of a batch
			until = earlier(until, time.Unix(int64(s.Oldest), 0).UTC())
		}
		if whole.IsZero() || until.Before(whole) {
			whole = until
		}
	}
	r.counting = r.table.Mark() != 0 && (r.counting || len(states) == 0) // without a tunnel there is nothing to count
	return whole
}

// uncounted gives the start of the oldest record of a tunnel that flo-worker has not counted, or else the end. A collector that was cut off sends old flows
// late, and a new collector has no state yet.
func (r *report) uncounted(ctx context.Context, states map[uint16]tally.State, end time.Time) (time.Time, error) {
	from := r.period.from.Add(-longest)
	if !from.Before(end) {
		return end, nil
	}
	a := new(query.Args)
	measured, err := query.Small[struct{ Collector uint16 }](ctx, r.Questions, "SELECT DISTINCT collector FROM collector_1m WHERE time >= "+a.Moment(from), a)
	if err != nil {
		return end, err
	}
	taken := map[uint16]uint64{}
	for _, x := range measured {
		taken[x.Collector] = 0
	}
	for n, s := range states {
		taken[n] = s.Taken
	}
	a = new(query.Args)
	var newer []string // in this form the index of the batches helps
	for _, n := range slices.Sorted(maps.Keys(taken)) {
		newer = append(newer, "collector = "+a.Number(int64(n))+" AND batch > "+a.Number(int64(taken[n])))
	}
	rows, err := query.Rows[struct{ At int64 }](ctx, r.Questions, r.v, "SELECT toInt64(toUnixTimestamp(min(time))) AS at FROM flow WHERE time >= "+a.Moment(from)+" AND time < "+a.Moment(end)+" AND to_ms > "+a.Number(r.period.from.UnixMilli())+
		" AND "+outsideAt(a, r.table.Gateways())+" AND ("+strings.Join(newer, " OR ")+")", a)
	if err != nil || len(rows) == 0 || rows[0].At == 0 {
		return end, err
	}
	return time.Unix(rows[0].At, 0).UTC(), nil
}

// readKept reads from when on the tables have everything, and says whether to read the one by the hour: for a long period, and where
// the steps of 5 minutes are gone.
func (r *report) readKept(ctx context.Context, from time.Time, long bool) (byHour bool, err error) {
	now, err := r.Questions.Newest(ctx)
	if err != nil {
		return false, err
	}
	a := new(query.Args)
	first := func(table string) string { return "toInt64(toUnixTimestamp((SELECT min(time) FROM " + table + ")))" }
	gone := func(table string) string {
		return "toInt64(toUnixTimestamp((SELECT max(until) FROM removed_part WHERE table = " + a.Text(table) + " AND until <= " + a.Moment(now.Add(day)) + ")))"
	}
	rows, err := query.Small[struct{ Fine, FineGone, Coarse, CoarseGone, Flows int64 }](ctx, r.Questions, "SELECT "+first("tunnel_5m")+" AS Fine, "+gone("tunnel_5m")+" AS FineGone, "+
		first("tunnel_1h")+" AS Coarse, "+gone("tunnel_1h")+" AS CoarseGone, "+first("flow")+" AS Flows", a)
	if err != nil || len(rows) == 0 {
		return false, err
	}
	x := rows[0] // 0: the table is empty, or lost nothing early. A part that is still to come went while the clock was ahead
	if r.stored = now; x.Flows > 0 {
		r.stored = time.Unix(x.Flows, 0).UTC()
	}
	fine, coarse := max(x.Fine, x.FineGone), max(x.Coarse, x.CoarseGone)
	byHour = long || x.Coarse > 0 && (x.Fine == 0 || fine > from.Unix() && coarse+3600 <= fine)
	if r.whole = time.Unix(x.FineGone, 0).UTC(); byHour {
		r.whole = time.Unix(x.CoarseGone, 0).UTC()
	}
	return byHour, nil
}

// since says from when on flo knows the outside of a connection. The stored records are all counted by the tunnels as they are typed now. Older days
// stay as they were counted then, so a tunnel that was typed later has nothing there: it is known from its first packet on. One that never had a packet
// says nothing of that. Since the last change of the connection each of them was counted as it is, also one that carried nothing for weeks.
func (r *report) since(c *model.Connection) time.Time {
	var out time.Time
	for _, t := range c.Tunnels {
		if first, ok := r.first[t.ID]; ok {
			out = later(out, earlier(first, r.stored))
		}
	}
	if out.IsZero() {
		out = r.stored
	}
	if !c.Changed.IsZero() {
		out = earlier(out, c.Changed)
	}
	return later(out, r.whole)
}
