package query

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// mostTouched is how many pairs of a host and an address one answer has.
const mostTouched = 1000

// Touch is what the routers saw between a host and an address in one of some ranges. A router that counts traffic, or that only
// stands inside, saw it inside the firewall. What only routers outside saw is one Touch for each address: the firewall translates
// the other end, and a scan goes to many.
type Touch struct {
	Far, Host apitypes.FlowEnd
	Inside    bool
	Hosts     int64 // outside: the different public addresses at the other end
	Out, In   Way   // from the host, and from the range
	Answered  bool  // something other than a refusal came from the range
}

// Way is one direction of a Touch.
type Way struct {
	Flows       int64 // 0: nothing went this way
	Bytes       float64
	First, Last time.Time
	Routers     []uint32 // out: those that sent it on to a firewall. In, from outside: those that got it there
}

// Passage is what crossed the firewall between everybody and one address, whatever the selection says.
type Passage struct {
	OutOutside, InOutside bool // routers outside the firewall saw it leave, or come
	InInside              bool // it arrived inside, and was no refusal
	Senders               int64
}

// Touches are the contacts with some ranges.
type Touches struct {
	List []Touch
	By   map[string]Passage // by the address in the range
	Info model.Info
}

// touch is a row of the database.
type touch struct {
	Far, Host        netip.Addr
	Inside, Answered bool
	Hosts            int64
	Fo, Fi           int64 // flows out and in
	Bo, Bi           float64
	So, Eo, Si, Ei   int64 // ms
	Exits, Entries   []uint32
	one              // the address in the range
	two              // the host
}

// Touches finds who had to do with the prefixes. The viewer may see watched ranges: the caller has checked that.
func (q *Querier) Touches(ctx context.Context, v model.Viewer, in apitypes.Focus, prefixes []netip.Prefix) (*Touches, error) {
	out := &Touches{By: map[string]Passage{}}
	var err error
	out.Info, err = q.look(ctx, v, in, sighting{toNow: true}, func(ctx context.Context, s *sight) error {
		if len(prefixes) == 0 {
			return nil
		}
		a := &args{}
		rows, err := rowsBy[touch](ctx, q, s.touchSQL(a, prefixes, directionOf(string(in.Direction))), a)
		if err != nil || len(rows) == 0 {
			return err
		}
		if len(rows) > mostTouched {
			rows = rows[:mostTouched]
			s.note("There are more than " + itoa(mostTouched) + " contacts. These are the ones that a router inside saw, then the newest. Choose a shorter period, or select less.")
		}
		var ends []place
		for _, r := range rows {
			ends = append(ends, r.one.at(r.Far, 0), r.two.at(r.Host, 0))
		}
		named := s.named(ctx, ends)
		for i, r := range rows {
			way := func(flows int64, bytes float64, from, to int64, routers []uint32) Way {
				slices.Sort(routers)
				w := Way{Flows: flows, Bytes: bytes, Routers: routers}
				if flows > 0 {
					w.First, w.Last = time.UnixMilli(from).UTC(), time.UnixMilli(to).UTC()
				}
				return w
			}
			out.List = append(out.List, Touch{Far: named[2*i], Host: named[2*i+1], Inside: r.Inside, Hosts: r.Hosts, Answered: r.Answered,
				Out: way(r.Fo, r.Bo, r.So, r.Eo, r.Exits), In: way(r.Fi, r.Bi, r.Si, r.Ei, r.Entries)})
		}
		return s.passages(ctx, rows, out.By)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// inside is SQL that is true for a record from inside the firewall. A second router outside, in a row with the first, keeps its
// records without the mark outside (contract/flows.md, number 19), so its place decides.
func (b *builder) inside() string {
	edge := map[uint32]bool{}
	for _, x := range b.q.ix.s.Interfaces {
		if x.Role == model.RoleOutside {
			edge[x.Router] = true
		}
	}
	return "(mark = " + itoa(model.Counted) + " OR mark = " + itoa(model.Kept) + " AND router NOT IN " + b.a.ids(sorted(edge)) + ")"
}

// touchSQL adds up each host, address and router. Then a direction has the amount of the records that count, which are there once.
// Without one, as for a site that no router of flo counts, it has that of the router that saw the most.
func (s *sight) touchSQL(a *args, prefixes []netip.Prefix, way model.Direction) string {
	b := s.builder(a, s.qu, s.p.from, s.p.to)
	far := func(src, dst string) string { return "if(c_from, " + src + ", " + dst + ")" }
	host := func(src, dst string) string { return far(dst, src) }
	with := append(b.span(), b.inPrefixes("src_addr", prefixes)+" AS c_from")
	columns := append([]string{far("src_addr", "dst_addr") + " AS f", host("src_addr", "dst_addr") + " AS h", "c_from AS w", b.inside() + " AS ins", "mark IN (1, 3) AS cou", "router AS ro",
		"NOT c_from AND " + b.lead(b.lineAt("out_if"), s.qu.ix.interfaceOf("role")) + " = " + itoa(uint8(model.RoleFirewall)) + " AS wall", refusal + " AS no",
		"greatest(from_ms, c_lo) AS s", "least(to_ms, c_hi) AS e", part("bytes") + " AS b"}, slices.Concat(b.facts("1", far), b.facts("2", host))...)
	where := and(b.during(span{s.p.from, s.p.to}), "mark != "+itoa(model.Extra), or("c_from", b.inPrefixes("dst_addr", prefixes)))
	switch way {
	case model.Out:
		where = and(where, "NOT c_from")
	case model.In:
		where = and(where, "c_from")
	}
	routers := slices.Concat([]string{"f", "h", "w", "ins", "cou", "ro", "max(wall) AS wal", "min(no) AS nos", "min(s) AS s1", "max(e) AS e1", "sum(b) AS b1", "count() AS n1"}, choose("1", "b"), choose("2", "b"))
	amount := func(what, side string) string {
		return "if(countIf(" + side + " AND cou) > 0, sumIf(" + what + ", " + side + " AND cou), maxIf(" + what + ", " + side + "))"
	}
	// What only routers outside saw is one row for each address in the range: the key of its host is ::.
	pairs := slices.Concat([]string{"f", "ins", "if(ins, h, toIPv6('::')) AS hk", "argMax(h, b1) AS ho", "toInt64(uniqExact(h)) AS hosts", "toUInt8(countIf(w AND NOT nos) > 0) AS ans",
		"toInt64(" + amount("n1", "NOT w") + ") AS f_out", "toInt64(" + amount("n1", "w") + ") AS f_in", "toFloat64(" + amount("b1", "NOT w") + ") AS bo", "toFloat64(" + amount("b1", "w") + ") AS bi",
		"toInt64(minIf(s1, NOT w)) AS so", "toInt64(maxIf(e1, NOT w)) AS eo", "toInt64(minIf(s1, w)) AS si", "toInt64(maxIf(e1, w)) AS ei",
		"groupUniqArrayIf(20)(ro, wal AND NOT w) AS exits", "groupUniqArrayIf(20)(ro, w AND NOT ins) AS entries"}, again("1", "b1"), again("2", "b1"))
	outer := []string{"f AS far", "ho AS host", "toBool(ins) AS inside", "toBool(ans) AS answered", "hosts", "if(ins OR NOT sent, f_out, 0) AS fo", "if(ins OR NOT came, f_in, 0) AS fi", "bo", "bi", "so", "eo", "si", "ei", "exits", "entries",
		"range_1 AS range1", "site_1 AS site1", "scope_1 AS scope1", "class_1 AS class1", "as_1 AS as1", "range_2 AS range2", "site_2 AS site2", "scope_2 AS scope2", "class_2 AS class2", "as_2 AS as2"}
	return "SELECT " + strings.Join(outer, ", ") + " FROM (SELECT *, max(ins AND f_out > 0) OVER (PARTITION BY f) AS sent, max(ins AND f_in > 0) OVER (PARTITION BY f) AS came FROM (SELECT " + strings.Join(pairs, ", ") +
		" FROM (SELECT " + strings.Join(routers, ", ") + " FROM (" + b.frame(with, strings.Join(columns, ", "), where) + ") GROUP BY f, h, w, ins, cou, ro) GROUP BY f, ins, hk))" +
		" WHERE ins OR f_out > 0 AND NOT sent OR f_in > 0 AND NOT came ORDER BY inside DESC, greatest(eo, ei) DESC, far, host LIMIT " + itoa(mostTouched+1)
}

// again takes the facts of choose one level up, back to the names of facts.
func again(n, by string) (out []string) {
	for _, f := range []string{"range", "site", "scope", "class", "as"} {
		out = append(out, "argMax("+f+n+", "+by+") AS "+f+"_"+n)
	}
	return out
}

func (s *sight) passages(ctx context.Context, rows []touch, by map[string]Passage) error {
	var list []netip.Addr
	for _, r := range rows {
		list = append(list, r.Far)
	}
	slices.SortFunc(list, netip.Addr.Compare)
	a := &args{}
	b := s.builder(a, s.qu, s.p.from, s.p.to)
	fars := a.addresses(slices.Compact(list))
	sql := "SELECT f AS far, toBool(countIf(NOT w AND NOT ins) > 0) AS outoutside, toBool(countIf(w AND NOT ins) > 0) AS inoutside, toBool(countIf(w AND ins AND NOT no) > 0) AS ininside, toInt64(uniqExactIf(h, NOT w AND ins)) AS senders FROM (SELECT src_addr IN " + fars +
		" AS w, if(w, src_addr, dst_addr) AS f, if(w, dst_addr, src_addr) AS h, " + b.inside() + " AS ins, " + refusal + " AS no FROM flow WHERE " + and(b.during(span{s.p.from, s.p.to}), "mark != "+itoa(model.Extra), or("src_addr IN "+fars, "dst_addr IN "+fars)) + ") GROUP BY f"
	found, err := rowsBy[struct {
		Far netip.Addr
		Passage
	}](ctx, s.q, sql, a)
	for _, r := range found {
		by[r.Far.Unmap().String()] = r.Passage
	}
	return err
}

// Run is a time in which a router missed nothing.
type Run struct{ From, To time.Time }

// mostRuns is how many pieces of time are read. A router that is cut into more has no verdict for the rest.
const mostRuns = 100_000

// Whole gives the times in which each router sent everything that it saw, so that "it saw nothing" means that nothing was there.
func (q *Querier) Whole(ctx context.Context, v model.Viewer, routers []uint32, from, to time.Time) (map[uint32][]Run, error) {
	out := map[uint32][]Run{}
	if len(routers) == 0 || !from.Before(to) {
		return out, nil
	}
	err := q.gated(ctx, v, 0, func(ctx context.Context) error {
		a := &args{}
		p := &period{from: from.UnixMilli(), to: to.UnixMilli()}
		rows, err := rowsBy[struct {
			Router uint32
			A, Z   int64
		}](ctx, q, "SELECT router, min(t) AS a, max(t) + 60 AS z FROM (SELECT router, t, t - 60 * row_number() OVER (PARTITION BY router ORDER BY t) AS g FROM (SELECT router, toInt64(toUnixTimestamp(time)) AS t FROM router_1m FINAL WHERE "+
			p.minutes(a)+" AND router IN "+a.ids(routers)+" GROUP BY router, time HAVING "+routerShare+" = 1)) GROUP BY router, g ORDER BY router, a LIMIT "+itoa(mostRuns), a)
		for _, r := range rows {
			out[r.Router] = append(out[r.Router], Run{time.Unix(r.A, 0).UTC(), time.Unix(r.Z, 0).UTC()})
		}
		return err
	})
	return out, err
}

// Last is when an address was seen last, and in how many records.
type Last struct {
	Records int64
	At      time.Time
}

// mostSeen is how many addresses LastSeen reads.
const mostSeen = 100_000

// LastSeen gives each address of the prefixes that a record since a time has. Where routers on both sides of the firewall saw it, it has the
// records of the side with more. nil: there are too many addresses.
func (q *Querier) LastSeen(ctx context.Context, v model.Viewer, prefixes []netip.Prefix, since time.Time) (map[netip.Addr]Last, error) {
	out := map[netip.Addr]Last{}
	if len(prefixes) == 0 {
		return out, nil
	}
	err := q.gated(ctx, v, 0, func(ctx context.Context) error {
		a := &args{}
		b := &builder{q: &question{ix: q.current()}, a: a, t: flow}
		rows, err := rowsBy[struct {
			X    netip.Addr
			N, T int64
		}](ctx, q, "SELECT x, toInt64(greatest(countIf(mark = 1), countIf(mark = 3), countIf(mark = 2) > 0)) AS n, max(toInt64(toUnixTimestamp(time))) AS t FROM (SELECT time, mark, if(c_from, src_addr, dst_addr) AS x, "+
			b.inPrefixes("src_addr", prefixes)+" AS c_from FROM flow WHERE time >= "+a.seconds(since.Unix())+" AND mark != "+itoa(model.Extra)+" AND "+or("c_from", b.inPrefixes("dst_addr", prefixes))+") GROUP BY x LIMIT "+itoa(mostSeen+1), a)
		for _, r := range rows {
			out[r.X.Unmap()] = Last{r.N, time.Unix(r.T, 0).UTC()}
		}
		return err
	})
	if len(out) > mostSeen {
		return nil, err
	}
	return out, err
}
