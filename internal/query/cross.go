package query

import (
	"context"
	"strings"

	"github.com/ClickHouse/ch-go/proto"
)

// crossed groups by all columns at once. top has the values that each column keeps, with "" at its end; an empty list
// keeps them all. What a column does not keep has the key cutOff.
func (q *Querier) crossed(ctx context.Context, qu *question, periods []*period, column string, top [][]string) ([]group, totals, error) {
	a := &args{}
	var parts []string
	for w, p := range periods {
		parts = append(parts, qu.selects(a, p, shape{keys: qu.by, which: w})...)
	}
	b := &builder{q: qu, a: a, t: flow, p: periods[0]}
	var texts, names []string
	for i, c := range qu.by {
		_, kind := b.key(c)
		name, text := "t"+itoa(i), textOf(i, c)
		if n := len(top[i]); n > 0 {
			var values []string
			for _, v := range top[i][:n-1] {
				values = append(values, literal(kind, v))
			}
			text = "if(" + in("k"+itoa(i), a.array(kind, values)) + ", " + text + ", '\\0')"
		}
		texts, names = append(texts, text+" AS "+name), append(names, name)
	}
	sql := "SELECT " + strings.Join(texts, ", ") + ", " + qu.sum(column, len(periods) > 1) + " FROM (" + strings.Join(parts, " UNION ALL ") + ") GROUP BY " +
		strings.Join(names, ", ") + qu.some() + " LIMIT " + itoa(maxCells+1)
	cols := make([]proto.ColStr, len(names))
	nums := make([]proto.ColUInt64, 4)
	var result proto.Results
	for i := range cols {
		result = append(result, proto.ResultColumn{Name: names[i], Data: &cols[i]})
	}
	for i, name := range []string{"i0", "o0", "i1", "o1"} {
		result = append(result, proto.ResultColumn{Name: name, Data: &nums[i]})
	}
	var rows []group
	var all totals
	err := q.ask(ctx, sql, a, result, func(n int) error {
		for r := range n {
			g := group{amount: amount{nums[0].Row(r), nums[1].Row(r), nums[2].Row(r), nums[3].Row(r)}}
			for i := range cols {
				g.keys = append(g.keys, strings.Clone(cols[i].Row(r)))
			}
			all.add(g.amount)
			all.count++
			rows = append(rows, g)
		}
		return nil
	})
	return rows, all, err
}
