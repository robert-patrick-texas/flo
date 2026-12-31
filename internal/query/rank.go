package query

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// amount is what one row holds: in and out, for the period and for the other one.
type amount struct{ in, out, wasIn, wasOut uint64 }

func (a *amount) add(b amount) {
	a.in, a.out, a.wasIn, a.wasOut = a.in+b.in, a.out+b.out, a.wasIn+b.wasIn, a.wasOut+b.wasOut
}

// less takes b away. Never below 0: hosts and tags can be in several rows.
func (a amount) less(b amount) amount {
	sub := func(x, y uint64) uint64 { return x - min(x, y) }
	return amount{sub(a.in, b.in), sub(a.out, b.out), sub(a.wasIn, b.wasIn), sub(a.wasOut, b.wasOut)}
}

// group is one row of a ranking: the text of its keys, as the database wrote them.
type group struct {
	keys []string
	amount
}

// totals are what all rows together hold, those that the limit cut off too.
type totals struct {
	amount
	count int64
	alone *amount // what the total asked by itself holds, when the same read gave it
}

// oneRead says that one read of the records can give the rows and the total of a question about hosts. The total has its own number of
// different hosts, and also the flows whose near end is no host. In the view interface a total looks at other ends than a row, and a flow
// with two tags would be read twice.
func (q *question) oneRead() bool {
	return q.hosts && q.view == apitypes.QueryViewCounted && !q.pairs && q.parts == 0 && !q.has("tag") && (!q.both || q.has("host"))
}

// order says how to rank: what a unit of in and of out is worth in each period, and what goes first.
type order struct {
	by      apitypes.QueryOrder
	worth   [2][3]float64            // by period and model.Direction
	clocks  [2]map[string][3]float64 // the same for each hour of the day or weekday. nil: no rate, or no clock
	minimum float64
	limit   int
}

// sum gives the four amounts of a group in SQL. column is b, p or f.
func (q *question) sum(column string, compare bool) string {
	one := func(d, w int) string {
		if w == 1 && !compare {
			return "toUInt64(0)"
		}
		if q.hosts {
			return fmt.Sprintf("uniqExactIf(h, d = %d AND w = %d)", d, w)
		}
		return q.notBelow(fmt.Sprintf("sumIf(%s, d = %d AND w = %d)", column, d, w))
	}
	return one(1, 0) + " AS i0, " + one(2, 0) + " AS o0, " + one(1, 1) + " AS i1, " + one(2, 1) + " AS o1"
}

// grouped is the SELECT of all groups with their amounts, before the ranking.
func (q *question) groupedSQL(a *args, periods []*period, keys []column, column string, more ...string) string {
	var parts, names []string
	for w, p := range periods {
		parts = append(parts, q.selects(a, p, shape{keys: keys, which: w, more: q.sizeColumns()})...)
	}
	for i := range keys {
		names = append(names, fmt.Sprintf("k%d", i))
	}
	list := append(append([]string{}, names...), q.sum(column, len(periods) > 1), q.notBelow("sumIf(b, w = 0)")+" AS m0", q.notBelow("sumIf(b, w = 1)")+" AS m1")
	sql := "SELECT " + strings.Join(append(list, more...), ", ") + " FROM (" + strings.Join(parts, " UNION ALL ") + ")"
	switch {
	case q.whole: // r is 1 for a row, 2 for what is no host, and 0 for the total
		sql = "SELECT r, " + strings.TrimPrefix(sql, "SELECT ") + " GROUP BY GROUPING SETS ((r, " + strings.Join(names, ", ") + "), ())"
	case len(names) > 0:
		sql += " GROUP BY " + strings.Join(names, ", ") + q.some()
	}
	if tests := q.sizeTests(map[string]string{"bytes": "sumIf(b, w = 0)", "packets": "sumIf(p, w = 0)", "seconds": "intDiv(maxIf(e, w = 0) - minIf(s, w = 0), 1000)"}); len(tests) > 0 {
		there := "countIf(w = 0) > 0" // a conversation of the other period alone has no size in this one
		if q.dir != 0 {
			there = "countIf(w = 0 AND d = " + itoa(q.dir) + ") > 0"
		}
		sql += " HAVING " + strings.Join(append(tests, there), " AND ")
	}
	return sql
}

// A size or a duration tests the whole conversation. It needs the times of its records.
func (q *question) sizeColumns() []string {
	if len(q.sizes) == 0 {
		return nil
	}
	return []string{"from_ms AS s", "to_ms AS e"}
}

// sizeTests gives the condition of each size. of has the SQL of what it tests.
func (q *question) sizeTests(of map[string]string) []string {
	var tests []string
	for _, t := range q.sizes {
		sign := " < "
		if t.over {
			sign = " > "
		}
		tests = append(tests, of[t.field]+sign+itoa(t.number))
	}
	return tests
}

// mostShared is how many rows flo asks for where fewer would do. Two panels with the same ranking, one long and one short, then ask the
// same, and flo reads it once.
const mostShared = 500

// rank gives the first rows by the order, and what all rows hold together.
func (q *Querier) rank(ctx context.Context, qu *question, periods []*period, keys []column, column string, o order) ([]group, totals, error) {
	a := &args{}
	inner := qu.groupedSQL(a, periods, keys, column)
	var names, texts []string
	for i, c := range keys {
		names, texts = append(names, "k"+itoa(i)), append(texts, textOf(i, c)+" AS t"+itoa(i))
	}
	first, show := o.sql(a, keys)
	sums := []string{"i0", "o0", "i1", "o1", "n", "ni0", "no0", "ni1", "no1"}
	over, only := "count() OVER () AS n, sum(i0) OVER () AS ni0, sum(o0) OVER () AS no0, sum(i1) OVER () AS ni1, sum(o1) OVER () AS no1", ""
	if qu.whole {
		sums, only = append(sums, "ti0", "to0", "ti1", "to1"), " WHERE r = 1"
		over = "countIf(r = 1) OVER () AS n, sumIf(i0, r = 1) OVER () AS ni0, sumIf(o0, r = 1) OVER () AS no0, sumIf(i1, r = 1) OVER () AS ni1, sumIf(o1, r = 1) OVER () AS no1, " +
			"sumIf(i0, r = 0) OVER () AS ti0, sumIf(o0, r = 0) OVER () AS to0, sumIf(i1, r = 0) OVER () AS ti1, sumIf(o1, r = 0) OVER () AS to1"
	}
	sql := "SELECT " + strings.Join(slices.Concat(texts, sums, []string{"toUInt8(" + show + ") AS show"}), ", ") + " FROM (SELECT *, " + over + " FROM (" + inner + "))" + only +
		" ORDER BY show DESC, " + strings.Join(append([]string{first}, names...), ", ") + " LIMIT " + itoa(max(o.limit, mostShared))
	cols := make([]proto.ColStr, len(keys))
	nums := make([]proto.ColUInt64, len(sums))
	var shown proto.ColUInt8
	var result proto.Results
	for i := range cols {
		result = append(result, proto.ResultColumn{Name: "t" + itoa(i), Data: &cols[i]})
	}
	for i, name := range sums {
		result = append(result, proto.ResultColumn{Name: name, Data: &nums[i]})
	}
	result = append(result, proto.ResultColumn{Name: "show", Data: &shown})
	var rows []group
	var all totals
	err := q.ask(ctx, sql, a, result, func(n int) error {
		for r := range n {
			all = totals{amount: amount{nums[5].Row(r), nums[6].Row(r), nums[7].Row(r), nums[8].Row(r)}, count: int64(nums[4].Row(r))}
			if qu.whole {
				all.alone = &amount{nums[9].Row(r), nums[10].Row(r), nums[11].Row(r), nums[12].Row(r)}
			}
			if shown.Row(r) == 0 || len(rows) == o.limit {
				continue
			}
			g := group{amount: amount{nums[0].Row(r), nums[1].Row(r), nums[2].Row(r), nums[3].Row(r)}}
			for i := range cols {
				g.keys = append(g.keys, strings.Clone(cols[i].Row(r)))
			}
			rows = append(rows, g)
		}
		return nil
	})
	return rows, all, err
}

// sql gives what to sort by, and the condition for a row to show at all.
func (o order) sql(a *args, keys []column) (first, show string) {
	var clock []string
	for i, c := range keys {
		if isClock(c.field) {
			clock = append(clock, textOf(i, c))
		}
	}
	unit := func(w int, d model.Direction) string {
		if len(clock) == 0 || o.clocks[w] == nil {
			return a.float(o.worth[w][d])
		}
		var texts, worth []string
		for _, k := range slices.Sorted(maps.Keys(o.clocks[w])) {
			texts, worth = append(texts, quote(k)), append(worth, strconv.FormatFloat(o.clocks[w][k][d], 'g', -1, 64))
		}
		return "transform(arrayStringConcat([" + strings.Join(clock, ", ") + "], ' '), " + a.array("String", texts) + ", " + a.array("Float64", worth) + ", 0.)"
	}
	worth := func(w int, in, out string) string {
		return "(" + in + " * " + unit(w, model.In) + " + " + out + " * " + unit(w, model.Out) + ")"
	}
	now, was := worth(0, "i0", "o0"), worth(1, "i1", "o1")
	show = "1"
	if o.minimum > 0 {
		m := a.float(o.minimum)
		show = "(m0 >= " + m + " OR m1 >= " + m + ")"
	}
	switch o.by {
	case apitypes.QueryOrderIn:
		return "i0 * " + unit(0, model.In) + " DESC", show
	case apitypes.QueryOrderOut:
		return "o0 * " + unit(0, model.Out) + " DESC", show
	case apitypes.QueryOrderChange:
		return "abs(" + now + " - " + was + ") DESC", show
	case apitypes.QueryOrderGrew:
		return now + " - " + was + " DESC", show + " AND " + now + " > " + was
	case apitypes.QueryOrderChangePercent:
		// A fall ends at 100%, and a growth has no end. So a percentage would put every fall behind what only doubled.
		return "if(" + now + " = " + was + ", 0., abs(log(" + now + " / " + was + "))) DESC, greatest(" + now + ", " + was + ") DESC", show
	}
	return now + " DESC", show
}

// one gives the amounts without groups.
func (q *Querier) one(ctx context.Context, qu *question, periods []*period, column string) (amount, error) {
	a := &args{}
	sql := "SELECT i0, o0, i1, o1 FROM (" + qu.groupedSQL(a, periods, nil, column) + ")"
	nums := make([]proto.ColUInt64, 4)
	var out amount
	err := q.ask(ctx, sql, a, proto.Results{{Name: "i0", Data: &nums[0]}, {Name: "o0", Data: &nums[1]}, {Name: "i1", Data: &nums[2]}, {Name: "o1", Data: &nums[3]}}, func(int) error {
		out = amount{nums[0].Row(0), nums[1].Row(0), nums[2].Row(0), nums[3].Row(0)}
		return nil
	})
	return out, err
}

// points gives in and out for each cell, of all flows or of each of some rows.
func (q *Querier) points(ctx context.Context, qu *question, p *period, keys []column, rows []group, column string, c cells) (map[string][][2]uint64, error) {
	a := &args{}
	parts := qu.selects(a, p, shape{keys: keys, cells: c})
	names, texts, filter := "", "''", ""
	if len(keys) > 0 {
		b := &builder{q: qu, a: a, t: flow, p: p}
		names, texts, filter = b.onlyRows(keys, rows)
	}
	sum := func(d int) string {
		if qu.hosts {
			return fmt.Sprintf("uniqExactIf(h, d = %d)", d)
		}
		return qu.notBelow(fmt.Sprintf("sumIf(%s, d = %d)", column, d))
	}
	sql := "SELECT " + texts + " AS t, c, " + sum(1) + " AS i, " + sum(2) + " AS o FROM (" + strings.Join(parts, " UNION ALL ") + ")" + filter + " GROUP BY " + names + "c"
	var text proto.ColStr
	var cell proto.ColUInt32
	var in, out proto.ColUInt64
	n := c.count(p.to)
	found := map[string][][2]uint64{}
	err := q.ask(ctx, sql, a, proto.Results{{Name: "t", Data: &text}, {Name: "c", Data: &cell}, {Name: "i", Data: &in}, {Name: "o", Data: &out}}, func(count int) error {
		for r := range count {
			line := found[text.Row(r)]
			if line == nil {
				line = make([][2]uint64, n)
				found[text.Row(r)] = line
			}
			if at := int64(cell.Row(r)); at < n {
				line[at] = [2]uint64{in.Row(r), out.Row(r)}
			}
		}
		return nil
	})
	return found, err
}

// textOf writes a key as text. The keys of one row stand on lines of their own.
func textOf(i int, c column) string {
	k := "k" + itoa(i)
	if c.field == "conversation" {
		return "concat(toString(" + k + ".1), ' ', toString(" + k + ".2))"
	}
	return "toString(" + k + ")"
}

// onlyRows holds a query to the rows that are known: the names to group by, the text of a row, and the condition.
func (b *builder) onlyRows(keys []column, rows []group) (names, text, filter string) {
	var ks, ts, kinds []string
	for i, c := range keys {
		_, kind := b.key(c)
		ks, ts, kinds = append(ks, "k"+itoa(i)), append(ts, textOf(i, c)), append(kinds, kind)
	}
	var values []string
	for _, g := range rows {
		var one []string
		for i := range keys {
			one = append(one, literal(kinds[i], g.keys[i]))
		}
		if len(keys) == 1 {
			values = append(values, one[0])
			continue
		}
		values = append(values, "("+strings.Join(one, ",")+")")
	}
	kind, what := kinds[0], ks[0]
	if len(keys) > 1 {
		kind, what = "Tuple("+strings.Join(kinds, ", ")+")", "("+strings.Join(ks, ", ")+")"
	}
	return strings.Join(ks, ", ") + ", ", "concat(" + strings.Join(ts, ", '\\n', ") + ", '')", " WHERE " + in(what, b.a.array(kind, values))
}

// literal writes a key as ClickHouse reads it in an array.
func literal(kind, text string) string {
	switch kind {
	case "UInt32":
		return text
	case "Tuple(IPv6, IPv6)":
		one, other, _ := strings.Cut(text, " ")
		return "(" + quote(one) + "," + quote(other) + ")"
	}
	return quote(text)
}
