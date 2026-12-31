package query

import (
	"cmp"
	"context"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// listing is a list of records on its way.
type listing struct {
	qu    *question
	p     *period
	order apitypes.FlowQueryOrder
	mark  *mark // where the page before ended
}

// mark says where a page ended. The period is in it too, so that "the last hour" stays the same hour on every page.
type mark struct {
	from, to int64
	value    int64
	hash     uint64
	skip     int // rows with this value and hash that were given already
}

func (m mark) String() string {
	return fmt.Sprintf("%d.%d.%d.%d.%d", m.from, m.to, m.value, m.hash, m.skip)
}

func readMark(s string) (*mark, error) {
	parts := strings.Split(s, ".")
	m := new(mark)
	var errs [5]error
	if len(parts) == 5 {
		m.from, errs[0] = strconv.ParseInt(parts[0], 10, 64)
		m.to, errs[1] = strconv.ParseInt(parts[1], 10, 64)
		m.value, errs[2] = strconv.ParseInt(parts[2], 10, 64)
		m.hash, errs[3] = strconv.ParseUint(parts[3], 10, 64)
		m.skip, errs[4] = strconv.Atoi(parts[4])
	}
	if len(parts) != 5 || cmp.Or(errs[0], errs[1], errs[2], errs[3], errs[4]) != nil || m.from < -latest || m.from >= m.to || m.to > latest || m.skip < 0 || m.skip > maxSkip {
		return nil, apitypes.Invalid("The next page is not clear.", "Begin again with the first page.")
	}
	return m, nil
}

// latest is about the year 10,000, in ms: a cursor that somebody made up cannot run over.
const latest = int64(1) << 48

// maxSkip is how far a list can go by counting rows.
const maxSkip = 100_000

// Flows lists stored records one by one.
func (q *Querier) Flows(ctx context.Context, v model.Viewer, in model.FlowQuery) (*model.FlowPage, error) {
	begin := time.Now()
	limit := int(cmp.Or(in.Limit, 100))
	if limit < 1 || limit > 1000 {
		return nil, apitypes.Invalid("The limit is not possible.", "Use 1 to 1000.")
	}
	l, err := q.listing(ctx, v, in)
	if err != nil {
		return nil, err
	}
	page := &model.FlowPage{Items: []apitypes.FlowRecord{}}
	err = q.gated(ctx, v, 0, func(ctx context.Context) error {
		k, err := q.open(ctx, l)
		if err != nil {
			return err
		}
		rows, err := q.newestFirst(ctx, l, limit+1)
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			page.Next = l.after(rows).String()
		}
		page.Items = q.named(ctx, l.qu, rows)
		page.Info = q.info(l.qu.ix, l.p, k)
		return nil
	})
	if err != nil {
		return nil, err
	}
	page.Info.TookMs = time.Since(begin).Milliseconds()
	return page, nil
}

// listing checks a FlowQuery. A list goes up to now, and not only to the newest full minute.
func (q *Querier) listing(ctx context.Context, v model.Viewer, in model.FlowQuery) (*listing, error) {
	view := apitypes.QueryView(in.View)
	if in.View == apitypes.FlowQueryViewAll {
		view = apitypes.QueryViewCounted
	}
	if err := checkView(view, "Use counted, interface, outside or all."); err != nil {
		return nil, err
	}
	qu, err := q.question(ctx, v, model.Question{View: view, Whole: true}, in.Selection, in.Search)
	if err != nil {
		return nil, err
	}
	qu.every, qu.dir = in.View == apitypes.FlowQueryViewAll, directionOf(string(in.Direction))
	if err := qu.prepare(); err != nil {
		return nil, err
	}
	qu.joined = false // a list shows what every router sent
	l := &listing{qu: qu, order: cmp.Or(in.Order, apitypes.FlowQueryOrderNewest)}
	l.p, l.mark, err = q.stretch(in.Time, in.Cursor)
	return l, err
}

// stretch gives the period of a list, from its cursor when it has one. It never ends after now.
func (q *Querier) stretch(t model.TimeRange, cursor string) (*period, *mark, error) {
	if cursor != "" {
		m, err := readMark(cursor)
		if err != nil {
			return nil, nil, err
		}
		return &period{from: m.from, to: m.to}, m, nil
	}
	now := q.o.Clock.Now()
	from, to, err := model.Resolve(t, now, q.o.Zone())
	if err != nil {
		return nil, nil, err
	}
	return &period{from: from.UnixMilli(), to: max(from.UnixMilli(), min(to.UnixMilli(), now.UnixMilli()))}, nil, nil
}

// open fits a list to what the tables keep, and reads its coverage.
func (q *Querier) open(ctx context.Context, l *listing) (*kept, error) {
	k, err := q.horizon(ctx)
	if err != nil {
		return nil, err
	}
	l.keep(k)
	return k, q.cover(ctx, l.qu, l.p)
}

// keep shortens the period to what the records still hold, and finds the new ranges.
func (l *listing) keep(k *kept) {
	l.qu.family = records
	l.qu.renumber(max(l.p.from, k.begin))
	pl := &planner{family: records, kept: k, p: l.p, zone: l.qu.zone}
	pl.cover(l.p.from, l.p.to, 0)
	l.p.from = min(l.p.from, l.p.to)
}

// cover adds the coverage. The newest two minutes are never full, so they are left out of it.
func (q *Querier) cover(ctx context.Context, qu *question, p *period) error {
	clock := q.o.Clock.Now()
	now := model.Settled(clock).UnixMilli()
	full := *p
	full.to = max(min(p.to, now), p.from)
	cov := &coverage{out: model.Coverage{Status: apitypes.CoverageStatusNone, Notes: p.notes}}
	var err error
	switch {
	case full.to > full.from:
		cov, err = q.coverage(ctx, qu, &full, cells{}, now)
	case p.from > now && p.to == p.from, p.from >= clock.UnixMilli():
		cov.out.Notes = append(cov.out.Notes, NotYet)
	case p.to > p.from:
		cov.out.Status = apitypes.CoverageStatusIncomplete
		cov.out.Notes = append(cov.out.Notes, "The newest two minutes are not over yet for flo: how complete they are is not known.")
	}
	p.cov = cov
	return err
}

func (l *listing) after(rows []stored) mark {
	last := rows[len(rows)-1]
	m := mark{from: l.p.from, to: l.p.to, value: last.value, hash: last.hash}
	for _, r := range rows {
		if r.value == last.value && r.hash == last.hash {
			m.skip++
		}
	}
	if l.mark != nil && l.mark.value == m.value && l.mark.hash == m.hash {
		m.skip += l.mark.skip
	}
	return m
}

// newestFirst reads a page. Sorted by time, it looks at a short stretch first and at a longer one only when that has too
// few records, so that the newest hundred of ten days do not cost ten days.
func (q *Querier) newestFirst(ctx context.Context, l *listing, limit int) ([]stored, error) {
	if l.p.from >= l.p.to {
		return nil, nil
	}
	byTime := l.order == apitypes.FlowQueryOrderNewest || l.order == apitypes.FlowQueryOrderOldest
	for length := 5 * minute; ; length *= 6 {
		from, to := l.p.from-longest, l.p.to
		if l.mark != nil && l.order == apitypes.FlowQueryOrderNewest {
			to = min(to, l.mark.value+1)
		}
		if l.mark != nil && l.order == apitypes.FlowQueryOrderOldest {
			from = max(from, l.mark.value)
		}
		whole := !byTime || length >= to-from
		if !whole && l.order == apitypes.FlowQueryOrderNewest {
			from = to - length
		} else if !whole {
			to = from + length
		}
		var rows []stored
		err := q.records(ctx, l, span{from, to}, limit, func(s stored) error { rows = append(rows, s); return nil })
		if err != nil || whole || len(rows) >= limit {
			return rows, err
		}
	}
}

// records runs one SELECT for a list. begun is when a record may have begun. limit 0: all.
func (q *Querier) records(ctx context.Context, l *listing, begun span, limit int, each func(stored) error) error {
	a := &args{}
	b := &builder{q: l.qu, a: a, t: flow, p: l.p, once: true}
	value, desc := "from_ms", " DESC"
	switch l.order {
	case apitypes.FlowQueryOrderOldest:
		desc = ""
	case apitypes.FlowQueryOrderLargest:
		value = "toInt64(bytes)"
	case apitypes.FlowQueryOrderLongest:
		value = "to_ms - from_ms"
	}
	where := []string{"time >= " + a.seconds(begun.from/1000) + " AND time < " + a.seconds((begun.to+999)/1000), "from_ms >= " + a.number(begun.from) + " AND from_ms < " + a.number(begun.to),
		b.during(span{l.p.from, l.p.to}), b.marks()}
	with := []string{value + " AS c_v", "cityHash64(router, domain, batch, src_addr, dst_addr, src_port, dst_port, protocol, start, end, bytes, packets, in_if, out_if) AS c_h", "intDiv(from_ms, 1000) AS c_t"}
	side, chosen := b.side()
	with, where = append(with, side...), append(where, chosen)
	where = append(where, l.qu.sizeTests(map[string]string{"bytes": "bytes", "packets": "packets", "seconds": "intDiv(to_ms - from_ms, 1000)"})...)
	page := ""
	if m := l.mark; m != nil {
		sign := map[string]string{" DESC": " < ", "": " > "}[desc]
		v, h := a.number(m.value), a.add("UInt64", strconv.FormatUint(m.hash, 10))
		where = append(where, "(c_v"+sign+v+" OR (c_v = "+v+" AND c_h >= "+h+"))")
		page = " OFFSET " + strconv.Itoa(m.skip)
	}
	sql := b.frame(with, recordColumns+", c_v, c_h", and(where...)) + " ORDER BY c_v" + desc + ", c_h"
	if limit > 0 {
		sql += " LIMIT " + strconv.Itoa(limit) + page
	}
	c := new(columns)
	return q.ask(ctx, sql, a, c.result(), func(n int) error {
		for i := range n {
			if err := each(c.row(i)); err != nil {
				return err
			}
		}
		return nil
	})
}

// side gives the names and the condition for the view interface of a list, which has each record once, also when it arrived
// and left by chosen interfaces. It then stands under in, or under the direction that the list is held to.
func (b *builder) side() (with []string, where string) {
	if b.q.view != apitypes.QueryViewInterface {
		return nil, ""
	}
	in, out := "("+b.chosenAt("in_if")+")", "("+b.chosenAt("out_if")+")"
	dir := b.q.dir
	if b.q.both {
		dir = 0 // it is that of the row, and not of the interface
	}
	switch dir {
	case model.In:
		return []string{"1 AS c_side", "in_if AS c_if"}, in
	case model.Out:
		return []string{"2 AS c_side", "out_if AS c_if"}, out
	}
	return []string{in + " AS c_in", "if(c_in, 1, 2) AS c_side", "if(c_in, in_if, out_if) AS c_if"}, "(c_in OR " + out + ")"
}

// named turns records into those of the API. The names of all addresses are looked up at once.
func (q *Querier) named(ctx context.Context, qu *question, rows []stored) []apitypes.FlowRecord {
	var addrs []netip.Addr
	var as []uint32
	for i := range rows {
		addrs, as = append(addrs, rows[i].Src, rows[i].Dst), append(as, rows[i].SrcFacts.AS, rows[i].DstFacts.AS)
	}
	hosts, numbers := q.lookup(ctx, addrs, as)
	out := make([]apitypes.FlowRecord, len(rows))
	for i := range rows {
		out[i] = qu.record(&rows[i], hosts, numbers)
	}
	return out
}

func (q *Querier) lookup(ctx context.Context, addrs []netip.Addr, as []uint32) (map[netip.Addr]string, map[uint32]string) {
	slices.SortFunc(addrs, netip.Addr.Compare)
	slices.Sort(as)
	as = slices.DeleteFunc(slices.Compact(as), func(n uint32) bool { return n == 0 })
	return q.names(ctx, slices.Compact(addrs), as)
}
