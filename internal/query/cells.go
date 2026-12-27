package query

import (
	"slices"
	"time"
)

// cells cut time into steps. The zero value is no cut. After each change of the clocks the steps have another origin, so a day
// still begins at midnight, and has 23 or 25 hours when the clocks change in it.
type cells struct {
	step int64 // ms
	eras []era // in order: one, and one more for each change
}

// era is a time in which every step has the same origin. It ends where the next one begins.
type era struct{ from, origin int64 } // ms

func (c cells) at(ms int64) era {
	i := len(c.eras) - 1
	for i > 0 && ms < c.eras[i].from {
		i--
	}
	return c.eras[i]
}

// number gives the step of a moment as SQL. t is the SQL of the moment, in seconds.
func (c cells) number(a *args, t string) string {
	origin := a.number(c.eras[0].origin / 1000)
	if len(c.eras) > 1 { // 57 years have 114 changes: an if for each one is too long where this stands many times
		var from, origins []string
		for _, e := range c.eras {
			from, origins = append(from, itoa(e.from/1000)), append(origins, itoa(e.origin/1000))
		}
		eras := a.array("Int64", from)
		origin = "transform(roundDown(toInt64(" + t + "), " + eras + "), " + eras + ", " + a.array("Int64", origins) + ", toInt64(0))"
	}
	return "toUInt32(greatest(intDiv(" + t + " - " + origin + ", " + a.number(c.step/1000) + "), 0))"
}

// count is how many steps there are up to the end of the period.
func (c cells) count(to int64) int64 {
	if c.step == 0 {
		return 0
	}
	return (to - c.at(to-1).origin + c.step - 1) / c.step
}

// begin is when a step begins.
func (c cells) begin(i int) time.Time {
	at := int64(0)
	for _, e := range slices.Backward(c.eras) {
		if at = e.origin + int64(i)*c.step; at >= e.from {
			break
		}
	}
	return time.UnixMilli(at).UTC()
}

// cellsFrom gives the cells again of which each start is known. After a change of the clocks, what is left of the time before belongs to
// the cell in which they changed.
func cellsFrom(starts []time.Time, step int64) cells {
	c := cells{step: step}
	for i, at := range starts {
		from, origin := at.UnixMilli(), at.UnixMilli()-int64(i)*step
		if i > 0 && origin == c.eras[len(c.eras)-1].origin {
			continue
		}
		if i > 0 {
			from = min(from, starts[i-1].UnixMilli()+step)
		}
		c.eras = append(c.eras, era{from, origin})
	}
	return c
}

// split cuts a stretch of time where the clocks change.
func (c cells) split(x span) []span {
	var out []span
	for _, e := range c.eras {
		if e.from > x.from && e.from < x.to {
			out = append(out, span{x.from, e.from})
			x.from = e.from
		}
	}
	return append(out, x)
}

// offset is how far a zone is ahead of UTC from a moment on, in ms.
type offset struct{ from, ahead int64 }

// offsets gives those of a stretch of time: one, and one more for each change of the clocks.
func offsets(zone *time.Location, from, to int64) []offset {
	var out []offset
	for {
		at := time.UnixMilli(from).In(zone)
		_, ahead := at.Zone()
		out = append(out, offset{from, int64(ahead) * 1000})
		_, end := at.ZoneBounds()
		if end.IsZero() || end.UnixMilli() >= to {
			return out
		}
		from = end.UnixMilli()
	}
}

var niceSteps = []int64{60, 300, 900, 1800, 3600, 7200, 14400, 21600, 43200, 86400, 7 * 86400, 30 * 86400}

// cut chooses the length of a point: what was asked for, where the tables have it and it gives most points or fewer.
// coarsest is the longest step of those tables.
// Points of a day or a part of one begin at midnight in the time zone of flo.
func cut(p *period, coarsest, step int64, most int, zone *time.Location) cells {
	fits := func(s int64) bool {
		return s >= coarsest && s%max(coarsest, 1000) == 0 && (p.to-p.from)/s < int64(most)
	}
	if step > 0 && !fits(step) {
		step = 0
	}
	for i := 0; step == 0 && i < len(niceSteps); i++ {
		if s := niceSteps[i] * 1000; fits(s) || i == len(niceSteps)-1 {
			step = s
		}
	}
	if step <= hour {
		return cells{step, []era{{p.from, p.from / step * step}}}
	}
	c := cells{step: step}
	all := offsets(zone, p.from, p.to)
	first := (p.from + all[0].ahead) / step * step // by the clock of the zone
	for _, o := range all {
		c.eras = append(c.eras, era{o.from, first - o.ahead})
	}
	return c
}
