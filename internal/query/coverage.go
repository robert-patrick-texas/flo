package query

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// coverage says how complete one period is: contract/query.md, "Coverage".
type coverage struct {
	out     model.Coverage
	seconds [3]int64            // by model.Direction: the minutes with data
	cells   []covCell           // one for each point of a series
	clocks  map[string][3]int64 // the seconds of each hour of the day or weekday that the rows are about
}

type covCell struct {
	seconds [3]int64
	share   *float64
}

const maxNotes = 20

// coverage reads how complete a period is. now is the end of the newest full minute, in ms.
func (q *Querier) coverage(ctx context.Context, qu *question, p *period, c cells, now int64) (*coverage, error) {
	r := qu.covRows()
	cov := &coverage{}
	cov.cells = make([]covCell, c.count(p.to))
	seen, err := q.shares(ctx, qu, r, p, c, cov)
	if err != nil {
		return nil, err
	}
	if clocks := qu.clocks(); len(clocks) > 0 {
		if cov.clocks, err = q.clocked(ctx, qu, r, p, clocks); err != nil {
			return nil, err
		}
	}
	silent, lost, err := q.silent(ctx, qu, r, p, now)
	if err != nil {
		return nil, err
	}
	cov.out.Silent, cov.out.Lost = silent, lost
	gaps, err := q.gaps(ctx, qu, r, p)
	if err != nil {
		return nil, err
	}
	cov.out.Notes = slices.Concat(p.notes, qu.notes, seen.notes(), gaps, qu.doubles(r))
	cov.out.Notes = cov.out.Notes[:min(len(cov.out.Notes), maxNotes)]
	switch {
	case !seen.any:
		cov.out.Status = apitypes.CoverageStatusNone
	case seen.perfect && len(silent) == 0 && len(gaps) == 0:
		cov.out.Status = apitypes.CoverageStatusComplete
	default:
		cov.out.Status = apitypes.CoverageStatusIncomplete
	}
	if p.uneven && seen.any {
		cov.out.Status = apitypes.CoverageStatusIncomplete
		cov.out.Notes = append([]string{"flo could not read two periods of the same length, so their amounts do not compare. Choose whole hours, or compare a rate."}, cov.out.Notes...)
	}
	return cov, nil
}

// seen is what the rows of coverage say together.
type seen struct {
	any     bool // a router reported in some minute
	perfect bool // every row is exactly 1 and no minute is missing
	missing int64
}

func (s seen) notes() []string {
	if s.missing == 0 || !s.any {
		return nil
	}
	return []string{fmt.Sprintf("For %s of this period no collector ran.", duration(s.missing))}
}

func duration(seconds int64) string {
	switch {
	case seconds < 120:
		return itoa(seconds) + " seconds"
	case seconds < 7200:
		return itoa(seconds/60) + " minutes"
	case seconds < 2*86400:
		return itoa(seconds/3600) + " hours"
	}
	return itoa(seconds/86400) + " days"
}

// sideRows gives the SELECT of the rows for one direction, with the columns side, t and share.
func (qu *question) sideRows(a *args, r covRows, d model.Direction, p *period) string {
	when := p.minutes(a)
	head := "SELECT " + itoa(d) + " AS side, toInt64(toUnixTimestamp(time)) AS t, "
	if r.routers != nil {
		return head + routerShare + " AS share FROM router_1m FINAL WHERE " + when + " AND router IN " + a.ids(r.routers) + " GROUP BY router, time"
	}
	sites := func(list []uint32) string {
		if list == nil {
			return ""
		}
		return in("site", a.ids(list))
	}
	var which string
	switch {
	case d == model.Out || r.senders(d) != nil:
		which = and("direction = 2", sites(r.senders(d)))
	default:
		which = and("direction = 1", sites(r.sites[d].near))
		if r.centers {
			which = or(which, and("direction = 2", "site NOT IN "+a.ids(qu.ix.centers)))
		}
	}
	return head + "toFloat64(share) AS share FROM coverage_1m FINAL WHERE " + when + " AND " + which
}

// minutes is the condition that a row of health or coverage is for a minute of the period.
func (p *period) minutes(a *args) string {
	return "time >= " + a.seconds(p.from/60000*60) + " AND time < " + a.seconds((p.to+999)/1000)
}

// routerShare is model.RouterCoverage in SQL, for the rows of one router and minute.
const routerShare = `multiIf(max(unmetered), 0., NOT max(reporting), 0.,
	sum(records + lost_records + no_template + broken) = 0, 1 / greatest(1, max(sampling)),
	sum((records - least(records, not_stored + not_set)) / greatest(1, sampling)) / sum(records + lost_records + no_template + broken))`

func (qu *question) directions() []model.Direction {
	if qu.dir != 0 {
		return []model.Direction{qu.dir}
	}
	return []model.Direction{model.In, model.Out}
}

type mean struct{ sum, n float64 }

// fill gives each cell its share. One without a row has none: not known.
func (c *coverage) fill(means []mean) {
	for i, m := range means {
		if m.n > 0 {
			v := m.sum / m.n
			c.cells[i].share = &v
		}
	}
}

// minuteRows gives the SELECT of each minute and direction: how much of it is in the period, and what its rows say.
func (qu *question) minuteRows(a *args, r covRows, p *period) string {
	var parts []string
	for _, d := range qu.directions() {
		parts = append(parts, qu.sideRows(a, r, d, p))
	}
	return "SELECT side, t, greatest(0, least(t + 60, " + a.number((p.to+999)/1000) + ") - greatest(t, " + a.number(p.from/1000) + ")) AS len, max(share) AS best, min(share) AS worst, sum(share) AS total, count() AS rows FROM (" +
		strings.Join(parts, " UNION ALL ") + ") GROUP BY side, t"
}

// clocked gives the seconds with data of each hour of the day or weekday, or of each mix of the two. A space parts the two.
func (q *Querier) clocked(ctx context.Context, qu *question, r covRows, p *period, clocks []column) (map[string][3]int64, error) {
	a := &args{}
	b := &builder{q: qu, a: a, t: flow, p: p}
	var keys []string
	for _, c := range clocks {
		keys = append(keys, "toString("+b.fact(c.field)+")")
	}
	var side proto.ColUInt8
	var key proto.ColStr
	var good proto.ColInt64
	out := map[string][3]int64{}
	sql := "SELECT toUInt8(side) AS d, arrayStringConcat([" + strings.Join(keys, ", ") + "], ' ') AS k, sumIf(len, best > 0) AS good FROM (SELECT *, t AS c_t FROM (" + qu.minuteRows(a, r, p) + ")) GROUP BY d, k"
	err := q.ask(ctx, sql, a, proto.Results{{Name: "d", Data: &side}, {Name: "k", Data: &key}, {Name: "good", Data: &good}}, func(rows int) error {
		for i := range rows {
			s := out[key.Row(i)]
			s[side.Row(i)] = good.Row(i)
			out[strings.Clone(key.Row(i))] = s
		}
		return nil
	})
	return out, err
}

// shares reads the rows and fills the seconds, the share and the cells of cov.
func (q *Querier) shares(ctx context.Context, qu *question, r covRows, p *period, c cells, cov *coverage) (seen, error) {
	a := &args{}
	cell := "toUInt32(0)"
	if c.step > 0 {
		cell = c.number(a, "t")
	}
	sql := "SELECT toUInt8(side) AS d, " + cell + " AS c, sum(len) AS have, sumIf(len, best > 0) AS good, sum(total) AS s, toUInt64(sum(rows)) AS n, min(worst) AS w FROM (" + qu.minuteRows(a, r, p) + ") GROUP BY d, c"
	var side proto.ColUInt8
	var at proto.ColUInt32
	var have, good proto.ColInt64
	var sum, worst proto.ColFloat64
	var n proto.ColUInt64
	had, shares, rows := int64(0), 0.0, 0.0
	s := seen{perfect: true}
	means := make([]mean, len(cov.cells))
	err := q.ask(ctx, sql, a, proto.Results{{Name: "d", Data: &side}, {Name: "c", Data: &at}, {Name: "have", Data: &have}, {Name: "good", Data: &good}, {Name: "s", Data: &sum}, {Name: "n", Data: &n}, {Name: "w", Data: &worst}}, func(count int) error {
		for i := range count {
			d := side.Row(i)
			cov.seconds[d] += good.Row(i)
			had += have.Row(i)
			shares, rows = shares+sum.Row(i), rows+float64(n.Row(i))
			s.any = s.any || good.Row(i) > 0
			s.perfect = s.perfect && worst.Row(i) == 1
			if j := int(at.Row(i)); j < len(cov.cells) {
				cov.cells[j].seconds[d] = good.Row(i)
				means[j].sum, means[j].n = means[j].sum+sum.Row(i), means[j].n+float64(n.Row(i))
			}
		}
		return nil
	})
	if err != nil {
		return s, err
	}
	cov.fill(means)
	sides := int64(len(qu.directions()))
	all := sides * ((p.to+999)/1000 - p.from/1000)
	if rows > 0 && all > 0 {
		// A minute without any row counts as a minute without data: the collector did not run.
		v := shares / rows * float64(had) / float64(all)
		s.missing = (all - had) / sides
		s.perfect = s.perfect && had == all
		if !s.perfect {
			v = min(v, math.Nextafter(1, 0))
		}
		cov.out.Share = &v
	}
	s.perfect = s.perfect && rows > 0
	return s, nil
}
