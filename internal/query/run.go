package query

import (
	"cmp"
	"context"
	"net/netip"
	"slices"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// maxNamed is how many rows flo sorts by name. The names are not in the flow database.
const maxNamed = 10_000

// run asks the database and makes the answer.
func (j *job) run(ctx context.Context) error {
	j.a = &model.Answer{Measure: j.in.Measure, Columns: j.in.GroupBy, BothEnds: j.qu.both, Info: j.q.info(j.qu.ix, j.periods[0], j.kept)}
	if j.a.Columns == nil || len(j.qu.by) == 0 {
		j.a.Columns = []string{}
	}
	if len(j.periods) > 1 {
		j.a.Before = j.q.info(j.qu.ix, j.periods[1], j.kept)
	}
	if j.in.Kind == apitypes.QueryKindCross {
		return j.cross(ctx)
	}
	var rows []group
	var all totals
	var err error
	if len(j.qu.by) > 0 {
		if rows, all, err = j.ranking(ctx); err != nil {
			return err
		}
	}
	total, whole, err := j.total(ctx, all)
	if err != nil {
		return err
	}
	cut := amount{}
	for _, g := range rows {
		cut.add(g.amount)
	}
	rest := whole.less(cut)
	j.a.Total = j.row(total, []apitypes.Key{})
	j.a.Rest = apitypes.Rest{Count: max(0, all.count-int64(len(rows))), Row: j.row(rest, []apitypes.Key{})}
	if j.qu.hosts && len(j.qu.by) > 0 || j.perSec > 0 && j.a.Rest.Count > 0 && len(j.qu.clocks()) > 0 {
		j.a.Rest.Row = model.Row{Key: []apitypes.Key{}} // different hosts cannot be added, nor rates of other hours: not known
	}
	for i, keys := range j.q.keysOf(ctx, j.qu.ix, j.qu.by, rows) {
		j.a.Rows = append(j.a.Rows, j.row(rows[i].amount, keys))
	}
	return j.lines(ctx, rows)
}

func (j *job) order() order {
	o := order{by: j.in.Order, minimum: j.in.Minimum, limit: j.limit}
	for i, p := range j.periods {
		o.worth[i] = j.worth(p.cov.seconds)
		if p.cov.clocks == nil || j.perSec == 0 {
			continue
		}
		o.clocks[i] = map[string][3]float64{}
		for clock, seconds := range p.cov.clocks {
			o.clocks[i][clock] = j.worth(seconds)
		}
	}
	return o
}

// ranking gives the rows. By name, it reads them all and sorts them here.
func (j *job) ranking(ctx context.Context) ([]group, totals, error) {
	o, qu := j.order(), *j.qu
	qu.whole = qu.oneRead()
	if o.by != apitypes.QueryOrderName {
		return j.q.rank(ctx, &qu, j.periods, qu.by, j.column, o)
	}
	o.limit = maxNamed + 1
	rows, all, err := j.q.rank(ctx, &qu, j.periods, qu.by, j.column, o)
	if err != nil {
		return nil, all, err
	}
	if len(rows) > maxNamed {
		return nil, all, apitypes.NotPossible("There are too many rows to sort by name.", "Sort by the amount, or select less.")
	}
	keys := j.q.keysOf(ctx, j.qu.ix, j.qu.by, rows)
	place := make([]int, len(rows))
	for i := range place {
		place[i] = i
	}
	slices.SortStableFunc(place, func(a, b int) int {
		for c := range keys[a] {
			if d := strings.Compare(strings.ToLower(keys[a][c].Name), strings.ToLower(keys[b][c].Name)); d != 0 {
				return d
			}
		}
		return 0
	})
	out := make([]group, 0, j.limit)
	for _, i := range place[:min(j.limit, len(place))] {
		out = append(out, rows[i])
	}
	return out, all, nil
}

// total gives the total, and the whole: what the rows and the rest add up to. Where rows can overlap, or leave out flows, the
// total is asked by itself.
func (j *job) total(ctx context.Context, all totals) (total, whole amount, err error) {
	if len(j.qu.by) > 0 && !j.apart() {
		return all.amount, all.amount, nil
	}
	if all.alone != nil {
		return *all.alone, *all.alone, nil
	}
	total, err = j.q.one(ctx, j.alone, j.alonePeriods, j.column)
	if j.qu.has("tag") || j.qu.both {
		return total, all.amount, err // a flow with two tags is in two rows, and so is one with an end in each
	}
	return total, total, err
}

// lines adds the points of a series, or the small line of each row.
func (j *job) lines(ctx context.Context, rows []group) error {
	if j.cells.step == 0 {
		return nil
	}
	p := j.periods[0]
	if len(rows) > 0 {
		found, err := j.q.points(ctx, j.qu, p, j.qu.by, rows, j.column, j.cells)
		if err != nil {
			return err
		}
		for i, g := range rows {
			line, since := found[strings.Join(g.keys, "\n")], j.countedSince(j.a.Rows[i].Key)
			if j.in.Kind == apitypes.QueryKindSeries {
				j.a.Rows[i].PointsIn, j.a.Rows[i].PointsOut = j.both(line, since)
			} else {
				j.a.Rows[i].Trend = j.together(line, since)
			}
		}
	}
	if j.in.Kind != apitypes.QueryKindSeries {
		return nil
	}
	j.a.Start, j.a.Points = j.cells.begin(0), int64(len(p.cov.cells))
	j.a.Info.Step = j.cells.step / 1000
	for i, c := range p.cov.cells {
		j.a.Covered = append(j.a.Covered, c.share)
		if len(j.cells.eras) > 1 {
			j.a.Starts = append(j.a.Starts, j.cells.begin(i))
		}
	}
	all, err := j.q.points(ctx, j.alone, j.alonePeriods[0], nil, nil, j.column, j.cells)
	if err != nil {
		return err
	}
	j.a.Total.PointsIn, j.a.Total.PointsOut = j.both(all[""], 0)
	j.peak()
	if len(rows) > 0 && !j.qu.hosts && !j.qu.has("tag") {
		j.a.Rest.Row.PointsIn = j.left(j.a.Total.PointsIn, func(r model.Row) []*float64 { return r.PointsIn })
		j.a.Rest.Row.PointsOut = j.left(j.a.Total.PointsOut, func(r model.Row) []*float64 { return r.PointsOut })
	}
	return nil
}

// left takes the points of the rows from those of the total.
func (j *job) left(total []*float64, of func(model.Row) []*float64) []*float64 {
	out := make([]*float64, len(total))
	for i, t := range total {
		if t == nil {
			continue
		}
		v := *t
		for _, r := range j.a.Rows {
			if x := of(r)[i]; x != nil {
				v -= *x
			}
		}
		v = max(v, 0)
		out[i] = &v
	}
	return out
}

// both gives the points for in and for out. A point without a minute that has data is null, and so is one with nothing that begins before since.
func (j *job) both(line [][2]uint64, since int64) (in, out []*float64) {
	cov := j.periods[0].cov.cells
	in, out = make([]*float64, len(cov)), make([]*float64, len(cov))
	for i, c := range cov {
		var a [2]uint64
		if i < len(line) {
			a = line[i]
		}
		if c.clear[model.In] > 0 {
			in[i] = j.value(a[0], c.seconds[model.In], model.In)
		}
		if c.clear[model.Out] > 0 {
			out[i] = j.value(a[1], c.seconds[model.Out], model.Out)
		}
		if since > max(j.cells.begin(i).UnixMilli(), j.periods[0].from) {
			in[i], out[i] = notZero(in[i]), notZero(out[i])
		}
	}
	return in, out
}

// together gives in and out as one line. A point is null when one of the two is not known: half of it would look like a fall.
func (j *job) together(line [][2]uint64, since int64) []*float64 {
	in, out := j.both(line, since)
	if j.qu.dir != 0 {
		return map[model.Direction][]*float64{model.In: in, model.Out: out}[j.qu.dir]
	}
	sum := make([]*float64, len(in))
	for i := range in {
		if in[i] != nil && out[i] != nil {
			sum[i] = new(*in[i] + *out[i])
		}
	}
	return sum
}

// peak finds the highest point of the total.
func (j *job) peak() {
	best, from := -1.0, j.a.Info.From // the first step can begin before the period
	look := func(points []*float64, d apitypes.PeakDirection) {
		for i, v := range points {
			if v != nil && *v > best {
				best = *v
				j.a.Peak = apitypes.Peak{At: j.cells.begin(i), Direction: d, Value: *v}
				if j.a.Peak.At.Before(from) {
					j.a.Peak.At = from
				}
			}
		}
	}
	look(j.a.Total.PointsIn, apitypes.PeakDirectionIn)
	look(j.a.Total.PointsOut, apitypes.PeakDirectionOut)
}

// namesFor collects the addresses and AS numbers of the rows, and looks up their names.
func (q *Querier) namesFor(ctx context.Context, by []column, rows []group) (map[netip.Addr]string, map[uint32]string) {
	var addrs []netip.Addr
	var as []uint32
	for c, col := range by {
		for _, g := range rows {
			switch text := g.keys[c]; {
			case text == cutOff:
			case col.field == "host":
				addrs = append(addrs, address(text))
			case col.field == "conversation":
				for _, one := range strings.Split(text, " ") {
					addrs = append(addrs, address(one))
				}
			case col.field == "as":
				as = append(as, numbersIn(text))
			}
		}
	}
	return q.lookup(ctx, addrs, as)
}

// cutOff is the text of a key that stands for all values which cross cut from its column. No key begins with it.
const cutOff = "\x00"

// maxCells is how many cells a matrix may have.
const maxCells = 20_000

// cross finds the largest values of each column, and then what each mix of them holds. The other values of a column
// join in one, so all cells add up to the total.
func (j *job) cross(ctx context.Context) error {
	top := make([][]string, len(j.qu.by))
	o := j.order()
	o.minimum = 0
	for i, c := range j.qu.by {
		if c.field == "hour" || c.field == "weekday" {
			continue // a clock is never cut
		}
		one := *j.qu
		one.by = []column{c}
		rows, _, err := j.q.rank(ctx, &one, j.periods, one.by, j.column, o)
		if err != nil {
			return err
		}
		for _, g := range rows {
			top[i] = append(top[i], g.keys[0])
		}
		top[i] = append(top[i], "") // marks that the column is cut
	}
	rows, all, err := j.q.crossed(ctx, j.qu, j.periods, j.column, top)
	if err != nil {
		return err
	}
	if len(rows) > maxCells {
		return apitypes.NotPossible("The matrix would have too many cells.", "Lower the limit, or leave out a column.")
	}
	slices.SortStableFunc(rows, func(a, b group) int { return cmp.Compare(b.in+b.out, a.in+a.out) })
	total, whole, err := j.total(ctx, all)
	if err != nil {
		return err
	}
	j.a.Total = j.row(total, []apitypes.Key{})
	j.a.Rest = apitypes.Rest{Row: j.row(whole.less(all.amount), []apitypes.Key{})}
	for i, keys := range j.q.keysOf(ctx, j.qu.ix, j.qu.by, rows) {
		j.a.Rows = append(j.a.Rows, j.row(rows[i].amount, keys))
	}
	return nil
}
