package query

import (
	"cmp"
	"context"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// maxNamed is how many rows flo sorts by name. The names are not in the flow database.
const maxNamed = 10_000

// run asks the database and makes the answer.
func (j *job) run(ctx context.Context) error {
	j.a = &model.Answer{Measure: j.in.Measure, Columns: j.in.GroupBy, Info: j.q.info(j.qu.ix, j.periods[0], j.kept)}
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
	total, err := j.total(ctx, all)
	if err != nil {
		return err
	}
	cut := amount{}
	for _, g := range rows {
		cut.add(g.amount)
	}
	whole := total
	if j.qu.has("tag") {
		whole = all.amount // a flow with two tags is in two rows
	}
	rest := whole.less(cut)
	j.a.Total = j.row(total, []apitypes.Key{})
	j.a.Rest = apitypes.Rest{Count: max(0, all.count-int64(len(rows))), Row: j.row(rest, []apitypes.Key{})}
	if j.qu.hosts && len(j.qu.by) > 0 {
		j.a.Rest.Row = model.Row{Key: []apitypes.Key{}} // different hosts cannot be added: not known
	}
	for i, keys := range j.q.keysOf(ctx, j.qu.ix, j.qu.by, rows) {
		j.a.Rows = append(j.a.Rows, j.row(rows[i].amount, keys))
	}
	return j.lines(ctx, rows)
}

func (j *job) order() order {
	return order{by: j.in.Order, worth: j.worth(), minimum: j.in.Minimum, limit: j.limit}
}

// ranking gives the rows. By name, it reads them all and sorts them here.
func (j *job) ranking(ctx context.Context) ([]group, totals, error) {
	o := j.order()
	if o.by != apitypes.QueryOrderName {
		return j.q.rank(ctx, j.qu, j.periods, j.qu.by, j.column, o)
	}
	o.limit = maxNamed + 1
	rows, all, err := j.q.rank(ctx, j.qu, j.periods, j.qu.by, j.column, o)
	if err != nil {
		return nil, all, err
	}
	if len(rows) > maxNamed {
		return nil, all, notPossible("There are too many rows to sort by name.", "Sort by the amount, or select less.")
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

// total is what the rows and the rest add up to. Where rows can overlap, or leave out flows, it is asked by itself.
func (j *job) total(ctx context.Context, all totals) (amount, error) {
	apart := j.qu.hosts || j.qu.has("tag") || (j.qu.family[0] == hosts5m[0] && !j.qu.hostTerm())
	if len(j.qu.by) > 0 && !apart {
		return all.amount, nil
	}
	qu, periods := j.qu, j.periods
	if len(j.qu.by) > 0 {
		alone := *j.qu
		alone.by, alone.need, alone.parts, alone.notes = nil, map[string]bool{}, 0, nil
		for _, t := range alone.terms {
			alone.needs(t.field, t.ids)
		}
		alone.family = alone.pick()
		qu, periods = &alone, nil
		for _, p := range j.periods {
			periods = append(periods, alone.plan(j.kept, time.UnixMilli(p.from), time.UnixMilli(p.to)))
		}
	}
	return j.q.one(ctx, qu, periods, j.column)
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
			line := found[strings.Join(g.keys, "\n")]
			if j.in.Kind == apitypes.QueryKindSeries {
				j.a.Rows[i].PointsIn, j.a.Rows[i].PointsOut = j.both(line)
			} else {
				j.a.Rows[i].Trend = j.together(line)
			}
		}
	}
	if j.in.Kind != apitypes.QueryKindSeries {
		return nil
	}
	j.a.Start, j.a.Points = time.UnixMilli(j.cells.origin).UTC(), int64(len(p.cov.cells))
	j.a.Info.Step = j.cells.step / 1000
	for _, c := range p.cov.cells {
		j.a.Covered = append(j.a.Covered, c.share)
	}
	alone := *j.qu
	alone.by = nil
	if j.qu.family[0] == hosts5m[0] && !j.qu.hostTerm() {
		return nil // the rows leave out what has no host at its near end: no line for the total
	}
	all, err := j.q.points(ctx, &alone, p, nil, nil, j.column, j.cells)
	if err != nil {
		return err
	}
	j.a.Total.PointsIn, j.a.Total.PointsOut = j.both(all[""])
	j.peak()
	if len(rows) > 0 && !j.qu.hosts && !j.qu.has("tag") {
		j.a.Rest.Row.PointsIn, j.a.Rest.Row.PointsOut = j.left(j.a.Total.PointsIn, in1), j.left(j.a.Total.PointsOut, out1)
	}
	return nil
}

func in1(r model.Row) []*float64  { return r.PointsIn }
func out1(r model.Row) []*float64 { return r.PointsOut }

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

// both gives the points for in and for out. A point without a minute that has data is null.
func (j *job) both(line [][2]uint64) (in, out []*float64) {
	cov := j.periods[0].cov.cells
	in, out = make([]*float64, len(cov)), make([]*float64, len(cov))
	for i, c := range cov {
		var a [2]uint64
		if i < len(line) {
			a = line[i]
		}
		if s := c.seconds[model.In]; s > 0 {
			in[i] = j.value(a[0], s, model.In)
		}
		if s := c.seconds[model.Out]; s > 0 {
			out[i] = j.value(a[1], s, model.Out)
		}
	}
	return in, out
}

func (j *job) together(line [][2]uint64) []*float64 {
	in, out := j.both(line)
	sum := make([]*float64, len(in))
	for i := range in {
		if in[i] == nil && out[i] == nil {
			continue
		}
		v := 0.0
		for _, x := range []*float64{in[i], out[i]} {
			if x != nil {
				v += *x
			}
		}
		sum[i] = &v
	}
	return sum
}

// peak finds the highest point of the total.
func (j *job) peak() {
	best := -1.0
	look := func(points []*float64, d apitypes.PeakDirection) {
		for i, v := range points {
			if v != nil && *v > best {
				best = *v
				j.a.Peak = apitypes.Peak{At: j.a.Start.Add(time.Duration(int64(i)*j.cells.step) * time.Millisecond), Direction: d, Value: *v}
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
				for _, one := range splitConversation(text) {
					addrs = append(addrs, address(one))
				}
			case col.field == "as":
				as = append(as, numbersIn(text))
			}
		}
	}
	slices.SortFunc(addrs, netip.Addr.Compare)
	slices.Sort(as)
	return q.names(ctx, slices.Compact(addrs), slices.Compact(as))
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
		return notPossible("The matrix would have too many cells.", "Lower the limit, or leave out a column.")
	}
	slices.SortStableFunc(rows, func(a, b group) int { return cmp.Compare(b.in+b.out, a.in+a.out) })
	total, err := j.total(ctx, all)
	if err != nil {
		return err
	}
	j.a.Total = j.row(total, []apitypes.Key{})
	whole := total
	if j.qu.has("tag") {
		whole = all.amount
	}
	j.a.Rest = apitypes.Rest{Row: j.row(whole.less(all.amount), []apitypes.Key{})}
	for i, keys := range j.q.keysOf(ctx, j.qu.ix, j.qu.by, rows) {
		j.a.Rows = append(j.a.Rows, j.row(rows[i].amount, keys))
	}
	return nil
}
