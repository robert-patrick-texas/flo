package query

import (
	"context"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// coverage says how complete one period is: contract/query.md, "Coverage".
type coverage struct {
	out     model.Coverage
	seconds [3]int64            // by model.Direction: the time that a rate is over
	cells   []covCell           // one for each point of a series
	clocks  map[string][3]int64 // the seconds of each hour of the day or weekday that the rows are about
}

type covCell struct {
	seconds [3]int64
	clear   [3]int64 // of these, those in which nothing is known to be silent. Without any, the point is not known
	share   *float64
}

const maxNotes = 20

// coverage reads how complete a period is. now is the end of the newest full minute, in ms.
func (q *Querier) coverage(ctx context.Context, qu *question, p *period, c cells, now int64) (*coverage, error) {
	r := qu.covRows()
	cov := &coverage{cells: make([]covCell, c.count(p.to))}
	seen, err := q.shares(ctx, qu, r, p, c, cov)
	if err != nil {
		return nil, err
	}
	long := (p.to+999)/1000 - p.from/1000
	if slices.ContainsFunc(cov.seconds[:], func(s int64) bool { return s > 0 && s < long }) {
		a, cell := &args{}, "toUInt32(0)"
		if c.step > 0 {
			cell = c.number(a, "t")
		}
		more, err := q.bare(ctx, qu, r, p, a, cell)
		if err != nil {
			return nil, err
		}
		for at, s := range more {
			cov.seconds = longer(cov.seconds, s)
			if i := int(numbersIn(at)); i < len(cov.cells) {
				cov.cells[i].seconds = longer(cov.cells[i].seconds, s)
			}
		}
	}
	if clocks := qu.clocks(); len(clocks) > 0 {
		if cov.clocks, err = q.clocked(ctx, qu, r, p, clocks); err != nil {
			return nil, err
		}
	}
	gone, err := q.gone(ctx, qu, r, p, now)
	if err != nil {
		return nil, err
	}
	cov.out.Silent, cov.out.Lost = gone.silent, gone.lost
	cov.thin(p, c, gone)
	gaps, more, err := q.missing(ctx, qu, r, p, &gone, seen.perfect, now)
	if err != nil {
		return nil, err
	}
	cov.out.Notes = slices.Concat(p.notes, qu.notes, seen.notes(), gaps, more, qu.doubles(r))
	cov.out.Notes = cov.out.Notes[:min(len(cov.out.Notes), maxNotes)]
	switch {
	case !seen.any:
		cov.out.Status = apitypes.CoverageStatusNone
	case seen.perfect && len(gone.silent) == 0 && len(gaps) == 0:
		cov.out.Status = apitypes.CoverageStatusComplete
	default:
		cov.out.Status = apitypes.CoverageStatusIncomplete
	}
	if p.lacks && seen.any {
		cov.out.Status = apitypes.CoverageStatusIncomplete
	}
	if p.uneven && seen.any {
		cov.out.Status = apitypes.CoverageStatusIncomplete
		cov.out.Notes = append([]string{"flo could not read two periods of the same length, so their amounts do not compare. Choose whole hours, or compare a rate."}, cov.out.Notes...)
	}
	return cov, nil
}

// missing gives the notes about what a period lacks, and those that leave the coverage as it is.
func (q *Querier) missing(ctx context.Context, qu *question, r covRows, p *period, g *gone, perfect bool, now int64) (gaps, more []string, err error) {
	if gaps, err = q.gaps(ctx, qu, r, p); err != nil {
		return nil, nil, err
	}
	k, err := q.horizon(ctx)
	if err != nil {
		return nil, nil, err
	}
	lines, mute, err := q.lines(ctx, qu, r, p, perfect)
	return slices.Concat(qu.half(k, p), qu.lineGaps(r, p, g.silent), lines, gaps, g.before(qu), g.late(qu, p, now)), mute, err
}

// half names the times of a period in which the totals do not agree with the records.
func (qu *question) half(k *kept, p *period) (notes []string) {
	for _, x := range k.half {
		if x.from < p.to && x.to > p.from {
			notes = append(notes, "A correction of the flows "+qu.between(max(x.from, p.from), min(x.to, p.to))+" is not finished, so totals of that time can be wrong. The page Jobs shows it.")
		}
	}
	return notes
}

// thin lowers the share of the times before a gap. A transfer that goes on is missing there from its last report to the gap. That is half
// of an active timeout in the mean, so such a time counts as half when all traffic is long, and flo cannot know how much is.
func (cov *coverage) thin(p *period, c cells, g gone) {
	lower := func(share *float64, from, to int64) {
		lacks := 0.0
		for _, x := range g.unsaid {
			lacks += x.part * float64(max(0, min(to, x.to)-max(from, x.from)))
		}
		if share != nil && lacks > 0 {
			*share = min(max(*share/2, *share-lacks/2/float64((to-from)*int64(len(g.timeouts)))), math.Nextafter(1, 0))
		}
	}
	lower(cov.out.Share, p.from, p.to)
	for i := range cov.cells {
		lower(cov.cells[i].share, max(c.begin(i).UnixMilli(), p.from), min(c.begin(i+1).UnixMilli(), p.to))
	}
}

// seen is what the rows of coverage say together.
type seen struct {
	any     bool  // a router reported in some minute
	perfect bool  // every row is exactly 1 and no minute is missing
	before  int64 // seconds before the first record of any collector: flo is younger than the period, or the older ones are removed
	off     int64 // seconds after that without a word from any collector
	early   int64 // seconds in which one ran, and no router measured this traffic
}

func (s seen) notes() (out []string) {
	if s.before > 0 {
		out = append(out, "Before the first record of flo: "+duration(s.before)+" of this period.")
	}
	if s.off > 0 {
		out = append(out, "For "+duration(s.off)+" of this period no collector ran, or what it measured still waits in its spool.")
	}
	if s.early > 0 {
		out = append(out, "For "+duration(s.early)+" of this period flo had no router that measures this traffic.")
	}
	return out
}

// ran gives the seconds of a period in which a collector ran and what it measured has arrived, and those before the first record of all.
func (q *Querier) ran(ctx context.Context, p *period) (ran, before int64, err error) {
	a := &args{}
	var sum, first proto.ColInt64
	err = q.ask(ctx, "SELECT toInt64(sum("+p.inside(a)+")) AS s, ifNull((SELECT toInt64(toUnixTimestamp(min(time))) FROM collector_1m), 0) AS f FROM (SELECT DISTINCT toInt64(toUnixTimestamp(time)) AS t FROM collector_1m WHERE "+p.minutes(a)+")", a, proto.Results{{Name: "s", Data: &sum}, {Name: "f", Data: &first}}, func(int) error { return nil })
	if err != nil || sum.Rows() == 0 {
		return 0, 0, err
	}
	from, to := p.from/1000, (p.to+999)/1000
	return sum.Row(0), max(0, min(first.Row(0), to)-from), nil // without any record the first one is of 1970
}

// absent says why a part of a period has no row.
func (q *Querier) absent(ctx context.Context, p *period, s *seen, long, missing int64) error {
	ran, before, err := q.ran(ctx, p)
	if err != nil {
		return err
	}
	s.off = min(long-ran, missing)
	s.early = missing - s.off
	s.before = min(before, s.off)
	s.off -= s.before
	return nil
}

func duration(seconds int64) string { return format.Length(time.Duration(seconds) * time.Second) }

// sideRows gives the SELECT of the rows for one direction, with the columns side, t, share and known. A share above 0 is known,
// but for what a site gets by a line of its own to the Internet while the router of that line is silent.
func (qu *question) sideRows(a *args, r covRows, d model.Direction, p *period) string {
	when := p.minutes(a)
	head := "SELECT " + itoa(d) + " AS side, toInt64(toUnixTimestamp(time)) AS t, "
	if r.routers != nil {
		return head + routerShare + " AS share, share > 0 AS known FROM router_1m FINAL WHERE " + when + " AND router IN " + a.ids(r.routers) + " GROUP BY router, time"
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
			which = or(which, and("direction = 2", "site NOT IN "+a.ids(qu.ix.inlets)))
		}
	}
	known := "share > 0"
	if lines := qu.ownLines(r); d == model.In && len(lines) > 0 {
		known += " AND (direction, site, time) NOT IN (SELECT toUInt8(1), site, time FROM router_1m FINAL WHERE " + when + " AND router IN " + a.ids(lines) + " GROUP BY router, site, time HAVING NOT max(reporting))"
	}
	return head + "toFloat64(share) AS share, " + known + " AS known FROM coverage_1m FINAL WHERE " + when + " AND " + which
}

// inside is how many seconds of the minute t are in the period.
func (p *period) inside(a *args) string {
	return "greatest(0, least(t + 60, " + a.number((p.to+999)/1000) + ") - greatest(t, " + a.number(p.from/1000) + "))"
}

// minutes is the condition that a row of health or coverage is for a minute of the period.
func (p *period) minutes(a *args) string {
	return "time >= " + a.seconds(p.from/60000*60) + " AND time < " + a.seconds((p.to+999)/1000)
}

// routerShare is model.RouterCoverage in SQL, for the rows of one router and minute.
const routerShare = `multiIf(max(unmetered), 0.,
	sum(records + lost_records + no_template + broken) = 0, 1 / greatest(1, max(sampling)),
	sum((records - least(records, not_stored + not_set)) / greatest(1, sampling)) / sum(records + lost_records + no_template + broken)) * countIf(reporting) / count()`

func (qu *question) directions() []model.Direction {
	if qu.dir != 0 {
		return []model.Direction{qu.dir}
	}
	return []model.Direction{model.In, model.Out}
}

// mean is that of the rows of a time. had is how many seconds of it have a row, for each direction one after the other.
type mean struct{ sum, n, had float64 }

// of gives the share of a time of so many seconds. A second without any row has none: nobody measured it. nil: not known.
func (m mean) of(seconds int64) *float64 {
	if m.n == 0 || seconds <= 0 {
		return nil
	}
	return new(m.sum / m.n * m.had / float64(seconds))
}

func (m *mean) add(x mean) { m.sum, m.n, m.had = m.sum+x.sum, m.n+x.n, m.had+x.had }

// minuteRows gives the SELECT of each minute and direction: how much of it is in the period, and what its rows say.
func (qu *question) minuteRows(a *args, r covRows, p *period) string {
	var parts []string
	for _, d := range qu.directions() {
		parts = append(parts, qu.sideRows(a, r, d, p))
	}
	return "SELECT side, t, " + p.inside(a) + " AS len, max(share) AS best, max(known) AS clear, min(share) AS worst, sum(share) AS total, count() AS rows FROM (" +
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
	at := "arrayStringConcat([" + strings.Join(keys, ", ") + "], ' ')"
	var side proto.ColUInt8
	var key proto.ColStr
	var good proto.ColInt64
	out := map[string][3]int64{}
	sql := "SELECT toUInt8(side) AS d, " + at + " AS k, sumIf(len, best > 0) AS good FROM (SELECT *, t AS c_t FROM (" + qu.minuteRows(a, r, p) + ")) GROUP BY d, k"
	err := q.ask(ctx, sql, a, proto.Results{{Name: "d", Data: &side}, {Name: "k", Data: &key}, {Name: "good", Data: &good}}, func(rows int) error {
		for i := range rows {
			s := out[key.Row(i)]
			s[side.Row(i)] = good.Row(i)
			out[strings.Clone(key.Row(i))] = s
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	more, err := q.bare(ctx, qu, r, p, a, at)
	for k, s := range more {
		out[k] = longer(out[k], s)
	}
	return out, err
}

// sentByOthers is how much of what the other field sites sent was measured. What a site gets from them came in at their routers, and its own
// row does not know when one of those was silent. So the share of what comes in falls by as much. It is by model.Direction. 1: every sender has
// rows of its own in the answer.
func (q *Querier) sentByOthers(ctx context.Context, qu *question, r covRows, p *period) (share [3]float64, err error) {
	share = [3]float64{1, 1, 1}
	near := r.sites[model.In].near
	if r.routers != nil || r.centers || near == nil || r.senders(model.In) != nil || !slices.Contains(qu.directions(), model.In) {
		return share, nil
	}
	a, sent, rows := &args{}, 0.0, 0.0
	var site proto.ColUInt32
	var sum proto.ColFloat64
	var n proto.ColUInt64
	// The same text for each site, so flo reads it once for all of them.
	err = q.ask(ctx, "SELECT site, sum(toFloat64(share)) AS s, count() AS n FROM coverage_1m FINAL WHERE "+and(p.minutes(a), "direction = 2", "site NOT IN "+a.ids(qu.ix.inlets))+" GROUP BY site ORDER BY site", a,
		proto.Results{{Name: "site", Data: &site}, {Name: "s", Data: &sum}, {Name: "n", Data: &n}}, func(count int) error {
			for i := range count {
				if !slices.Contains(near, site.Row(i)) {
					sent, rows = sent+sum.Row(i), rows+float64(n.Row(i))
				}
			}
			return nil
		})
	if rows > 0 {
		share[model.In] = sent / rows
	}
	return share, err
}

// shares reads the rows and fills the seconds, the share and the cells of cov.
func (q *Querier) shares(ctx context.Context, qu *question, r covRows, p *period, c cells, cov *coverage) (seen, error) {
	a := &args{}
	cell := "toUInt32(0)"
	if c.step > 0 {
		cell = c.number(a, "t")
	}
	sql := "SELECT toUInt8(side) AS d, " + cell + " AS c, sum(len) AS have, sumIf(len, best > 0) AS good, sumIf(len, clear) AS clear, sum(total) AS s, toUInt64(sum(rows)) AS n, min(worst) AS w FROM (" + qu.minuteRows(a, r, p) + ") GROUP BY d, c"
	var side proto.ColUInt8
	var at proto.ColUInt32
	var have, good, clear proto.ColInt64
	var sum, worst proto.ColFloat64
	var n proto.ColUInt64
	var all mean
	had := [3]int64{}
	s := seen{perfect: true}
	means := make([]mean, len(cov.cells))
	sent, err := q.sentByOthers(ctx, qu, r, p)
	if err != nil {
		return s, err
	}
	err = q.ask(ctx, sql, a, proto.Results{{Name: "d", Data: &side}, {Name: "c", Data: &at}, {Name: "have", Data: &have}, {Name: "good", Data: &good}, {Name: "clear", Data: &clear}, {Name: "s", Data: &sum}, {Name: "n", Data: &n}, {Name: "w", Data: &worst}}, func(count int) error {
		for i := range count {
			d := side.Row(i)
			cov.seconds[d] += good.Row(i)
			had[d] += have.Row(i)
			m := mean{sum.Row(i), float64(n.Row(i)), float64(have.Row(i))}
			all.add(mean{m.sum * sent[d], m.n, m.had})
			s.any = s.any || good.Row(i) > 0
			s.perfect = s.perfect && worst.Row(i) == 1
			if j := int(at.Row(i)); j < len(cov.cells) {
				cov.cells[j].seconds[d], cov.cells[j].clear[d] = good.Row(i), clear.Row(i)
				means[j].add(m)
			}
		}
		return nil
	})
	if err != nil {
		return s, err
	}
	sides := int64(len(qu.directions()))
	for i, m := range means {
		from, to := max(c.begin(i).UnixMilli(), p.from), min(c.begin(i+1).UnixMilli(), p.to)
		cov.cells[i].share = m.of(sides * ((to+999)/1000 - from/1000))
	}
	long, missing := (p.to+999)/1000-p.from/1000, int64(0)
	for _, d := range qu.directions() {
		missing = max(missing, long-had[d])
	}
	if missing > 0 {
		if err := q.absent(ctx, p, &s, long, missing); err != nil {
			return s, err
		}
	}
	s.perfect = s.perfect && missing == 0 && all.n > 0
	if cov.out.Share = all.of(sides * long); cov.out.Share != nil && !s.perfect {
		*cov.out.Share = min(*cov.out.Share, math.Nextafter(1, 0))
	}
	return s, nil
}
