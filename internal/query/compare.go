package query

import (
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// settled ends a period with the newest full minute. The two minutes after it still fill up: a total of them is too low. So
// nothing is left of a period that begins in them.
func (q *Querier) settled(from, to time.Time) time.Time {
	full := model.Settled(q.o.Clock.Now())
	if from.After(full) {
		full = from
	}
	if to.After(full) {
		return full
	}
	return to
}

// settled is the same for a question. One that only the tables by server can answer ends where these do.
func (j *job) settled(from, to time.Time) time.Time {
	to = j.q.settled(from, to)
	if j.qu.onlyTables() {
		to = model.Later(from, model.Earlier(to, time.UnixMilli(j.qu.counts.tableEnd())))
	}
	return to
}

// times gives the period, and the one to compare with.
func (j *job) times(from, to time.Time) ([]stretch, error) {
	const step = time.Millisecond // what the tables know: else a period and the one before it are not of one length
	from, to = from.Truncate(step), to.Truncate(step)
	times := []stretch{{from, to}}
	if j.in.Compare.With == "" {
		return times, nil
	}
	a, b, err := j.q.other(j.in.Compare, from, to)
	return append(times, stretch{a.Truncate(step), j.settled(a, b).Truncate(step)}), err
}

// oldest is from when on a question needs Host pairs, in ms: see steady. Who met whom is faster by the table for any period.
func (j *job) oldest(from, to time.Time) int64 {
	if j.qu.hosts {
		return anyTime
	}
	if a, _, err := j.q.other(j.in.Compare, from, to); err == nil {
		from = model.Earlier(from, a)
	}
	return from.UnixMilli()
}

type stretch struct{ from, to time.Time }

// inner is the longest stretch of whole steps in it.
func (s stretch) inner(step time.Duration) stretch {
	return stretch{s.from.Add(step - 1).Truncate(step), s.to.Truncate(step)}
}

// other gives the period to compare with. A day has the same hours in the time zone of flo, also where clocks change: so a
// whole day is compared with a whole day.
func (q *Querier) other(c apitypes.Compare, from, to time.Time) (time.Time, time.Time, error) {
	back := func(days int) (time.Time, time.Time, error) {
		z := q.o.Zone()
		a, b := from.In(z).AddDate(0, 0, -days), to.In(z).AddDate(0, 0, -days)
		if !a.Before(b) { // the hour that the clock shows twice
			b = a.Add(to.Sub(from))
		}
		return a, b, nil
	}
	switch c.With {
	case apitypes.CompareWithPrevious:
		return from.Add(from.Sub(to)), from, nil
	case apitypes.CompareWithDayBefore:
		return back(1)
	case apitypes.CompareWithWeekBefore:
		return back(7)
	case apitypes.CompareWithPeriod:
		return model.Resolve(c.Period, model.Settled(q.o.Clock.Now()), q.o.Zone())
	}
	return from, to, apitypes.Invalid("The other period is not clear.", "Use previous, day-before, week-before or period.")
}

// planEach plans the periods. Amounts compare only over the same length: where an old period has only whole steps left, both
// periods become the whole steps in them. A rate compares anyhow.
func (j *job) planEach(times []stretch) error {
	plans := func(times []stretch) (out []*period) {
		for _, t := range times {
			out = append(out, j.qu.plan(j.kept, t.from, t.to))
		}
		return out
	}
	j.periods = plans(times)
	if len(times) == 1 || j.perSec > 0 {
		return nil
	}
	longer := func(p []*period) int64 { return (p[1].to - p[1].from) - (p[0].to - p[0].from) }
	want := (times[1].to.Sub(times[1].from) - times[0].to.Sub(times[0].from)).Milliseconds()
	if longer(j.periods) == want {
		return nil
	}
	step := time.Duration(max(j.periods[0].coarsest(), j.periods[1].coarsest(), 1)) * time.Millisecond
	if in := times[0].inner(step); in.from.Before(in.to) {
		again, err := j.times(in.from, in.to)
		if err != nil {
			return err
		}
		again[1] = again[1].inner(step)
		if even := plans(again); again[1].from.Before(again[1].to) && longer(even) == want {
			even[0].notes = append(even[0].notes, "Of one period only steps of "+duration(int64(step.Seconds()))+" are left. So both are cut to such steps, to compare the same length.")
			j.periods = even
			return nil
		}
	}
	j.periods[1].uneven = true
	return nil
}
