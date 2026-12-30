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
// the other end, and a scan goes to many. Its figures are those of the selection. What it says for the verdict is not.
type Touch struct {
	Far, Host apitypes.FlowEnd
	Inside    bool
	Hosts     int64 // outside: the different public addresses at the other end
	Out, In   Way   // from the host, and from the range
	Answered  bool  // something other than a refusal came from the range to this host
	Passage
}

// Way is one direction of a Touch.
type Way struct {
	Flows       int64 // 0: nothing went this way
	Bytes       float64
	First, Last time.Time
	Refused     bool     // it was only refusals
	Routers     []uint32 // those that saw it at a firewall. Inside, only those that sent it on to one
}

// Passage is what crossed the firewall between everybody and the address, whatever the selection says of the place and the direction.
// Of the service and the protocol, which are the same on both sides, it has what the selection has.
type Passage struct {
	OutOutside     bool  // routers outside the firewall saw something other than a refusal leave
	RefusedOutside bool  // they saw a refusal come
	InInside       bool  // something other than a refusal arrived inside
	Senders        int64 // hosts inside that sent something other than a refusal
}

// Touches are the contacts with some ranges.
type Touches struct {
	List []Touch
	// Part: the selection holds back traffic by more than its place, its service and its protocol. What crossed can be the rest.
	Part bool
	Info model.Info
}

// touch is a row of the database.
type touch struct {
	Far, Host             netip.Addr
	Inside, Answered      bool
	Hosts                 int64
	Fo, Fi                int64 // flows out and in
	Bo, Bi                float64
	So, Eo, Si, Ei        int64 // ms
	Outrefused, Inrefused bool
	Exits, Entries        []uint32
	Passage
	one // the address in the range
	two // the host
}

func (r *touch) ways() (out, in Way) {
	way := func(flows int64, bytes float64, from, to int64, refused bool, routers []uint32) Way {
		slices.Sort(routers)
		w := Way{Flows: flows, Bytes: bytes, Refused: refused && flows > 0, Routers: routers}
		if flows > 0 {
			w.First, w.Last = time.UnixMilli(from).UTC(), time.UnixMilli(to).UTC()
		}
		return w
	}
	return way(r.Fo, r.Bo, r.So, r.Eo, r.Outrefused, r.Exits), way(r.Fi, r.Bi, r.Si, r.Ei, r.Inrefused, r.Entries)
}

// Touches finds who had to do with the prefixes. Some of them are threats: those come first where there are too many. The viewer may see
// watched ranges: the caller has checked that.
func (q *Querier) Touches(ctx context.Context, v model.Viewer, in apitypes.Focus, prefixes, threats []netip.Prefix) (*Touches, error) {
	out := &Touches{}
	var err error
	out.Info, err = q.look(ctx, v, in, sighting{toNow: true, outside: true}, func(ctx context.Context, s *sight) error {
		if len(prefixes) == 0 {
			return nil
		}
		out.Part = slices.ContainsFunc(s.qu.terms, func(t term) bool { return !samePlace[t.field] && !sameOutside[t.field] })
		a := &args{}
		rows, err := rowsBy[touch](ctx, q, s.touchSQL(a, prefixes, threats, directionOf(string(in.Direction))), a)
		if err != nil || len(rows) == 0 {
			return err
		}
		if len(rows) > mostTouched {
			rows = rows[:mostTouched]
			s.note("There are more than " + itoa(mostTouched) + " contacts. These are the ones with threats, then those that got through, then the newest. Choose a shorter period, or select less.")
		}
		var ends []place
		for _, r := range rows {
			ends = append(ends, r.one.at(r.Far, 0), r.two.at(r.Host, 0))
		}
		named := s.named(ctx, ends)
		for i, r := range rows {
			t := Touch{Far: named[2*i], Host: named[2*i+1], Inside: r.Inside, Hosts: r.Hosts, Answered: r.Answered, Passage: r.Passage}
			t.Out, t.In = r.ways()
			out.List = append(out.List, t)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// samePlace are the fields that say who talks and which router saw it. The other side of the firewall is another place, so they never
// hold back what a verdict needs.
var samePlace = map[string]bool{"site": true, "region": true, "site_kind": true, "host": true, "address": true, "label": true, "organization": true, "range": true, "provider": true, "as": true, "scope": true, "class": true, "group": true,
	"router": true, "interface": true, "role": true, "circuit": true, "carrier": true, "data_center": true}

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

// fromRanges is SQL that gives 1 for a record from one of the prefixes and 0 for one to them. A record with both ends in them is there
// twice: a threat stays one when somebody watches the host too.
func (b *builder) fromRanges(prefixes []netip.Prefix) (sql, where string) {
	src, dst := b.inPrefixes("src_addr", prefixes), b.inPrefixes("dst_addr", prefixes)
	return "arrayJoin(if((" + src + ") AND (" + dst + "), [1, 0], [toUInt8(" + src + ")]))", or(src, dst)
}

// touchSQL reads all that the routers saw of the ranges, and adds up each host, address and router. Refusals stand apart until the end: a
// firewall sends them in the name of the other end, so they prove nothing. Then a direction has the amount of the records that
// count, which are there once. Without one, as for a site that no router of flo counts, it has that of the router that saw the most.
func (s *sight) touchSQL(a *args, prefixes, threats []netip.Prefix, way model.Direction) string {
	b := s.builder(a, s.qu, s.p.from, s.p.to)
	far := func(src, dst string) string { return "if(c_from, " + src + ", " + dst + ")" }
	host := func(src, dst string) string { return far(dst, src) }
	from, where := b.fromRanges(prefixes)
	columns := append([]string{far("src_addr", "dst_addr") + " AS f", host("src_addr", "dst_addr") + " AS h", "c_from AS w", b.inside() + " AS ins", "mark IN (1, 3) AS cou", "router AS ro",
		"NOT c_from AND " + b.lead(b.lineAt("out_if"), s.qu.ix.interfaceOf("role")) + " = " + itoa(uint8(model.RoleFirewall)) + " AS wall", refusal + " AS no",
		"greatest(from_ms, c_lo) AS s", "least(to_ms, c_hi) AS e", part("bytes") + " AS b"}, slices.Concat(b.facts("1", far), b.facts("2", host))...)
	records := b.marked(append(b.span(), from+" AS c_from"), columns, and(b.during(span{s.p.from, s.p.to}), "mark != "+itoa(model.Extra), where))
	routers := slices.Concat([]string{"f", "h", "w", "ins", "cou", "ro", "no", "max(wall) AS wal", "minIf(s, sel) AS s1", "maxIf(e, sel) AS e1", "sumIf(b, sel) AS b1", "countIf(sel) AS n1"}, choose("1", "b"), choose("2", "b"))
	amount := func(what, side string) string {
		return "if(sumIf(n1, " + side + " AND cou) > 0, sumIf(" + what + ", " + side + " AND cou), maxIf(" + what + ", " + side + "))"
	}
	// What only routers outside saw is one row for each address in the range: the key of its host is ::.
	pairs := slices.Concat([]string{"f", "ins", "no", "if(ins, h, toIPv6('::')) AS hk", "argMax(h, b1) AS ho", "uniqExactIf(h, n1 > 0) AS hs", "countIf(NOT w) > 0 AS a_out", "countIf(w) > 0 AS a_in",
		amount("n1", "NOT w") + " AS f_out", amount("n1", "w") + " AS f_in", amount("b1", "NOT w") + " AS b_out", amount("b1", "w") + " AS b_in",
		"minIf(s1, NOT w AND n1 > 0) AS s_out", "maxIf(e1, NOT w) AS e_out", "minIf(s1, w AND n1 > 0) AS s_in", "maxIf(e1, w) AS e_in",
		"groupUniqArrayIf(20)(ro, NOT w AND (wal OR NOT ins)) AS ex", "groupUniqArrayIf(20)(ro, w AND NOT ins) AS en"}, again("1", "b1"), again("2", "b1"))
	of := func(condition, by string) string { return "max(" + condition + ") OVER (PARTITION BY f" + by + ")" }
	seen := []string{"*", of("ins AND NOT no AND a_in", ", ins, hk") + " AS ans", of("NOT ins AND NOT no AND a_out", "") + " AS p_out", of("NOT ins AND no AND a_in", "") + " AS p_no",
		of("ins AND NOT no AND a_in", "") + " AS p_ins", "countIf(ins AND NOT no AND a_out) OVER (PARTITION BY f) AS p_all",
		of("ins AND NOT no AND f_in > 0", "") + " AS back", of("ins AND f_out > 0", ", no") + " AS sent", of("ins AND f_in > 0", ", no") + " AS came",
		"ins OR NOT sent AND NOT (no AND back) AS u_out", "ins OR NOT came AND NOT (no AND back) AS u_in"}
	outer := slices.Concat([]string{"f AS far", "argMax(ho, b_out + b_in) AS host", "toBool(ins) AS inside", "toBool(max(ans)) AS answered", "toInt64(max(hs)) AS hosts",
		"toInt64(sumIf(f_out, u_out)) AS fo", "toInt64(sumIf(f_in, u_in)) AS fi", "toFloat64(sumIf(b_out, u_out)) AS bo", "toFloat64(sumIf(b_in, u_in)) AS bi",
		"toInt64(minIf(s_out, u_out AND f_out > 0)) AS so", "toInt64(maxIf(e_out, u_out)) AS eo", "toInt64(minIf(s_in, u_in AND f_in > 0)) AS si", "toInt64(maxIf(e_in, u_in)) AS ei",
		"toBool(countIf(u_out AND f_out > 0 AND NOT no) = 0) AS outrefused", "toBool(countIf(u_in AND f_in > 0 AND NOT no) = 0) AS inrefused",
		"groupUniqArrayArray(20)(ex) AS exits", "groupUniqArrayArray(20)(en) AS entries",
		"toBool(max(p_out)) AS outoutside", "toBool(max(p_no)) AS refusedoutside", "toBool(max(p_ins)) AS ininside", "toInt64(max(p_all)) AS senders"}, choose("1", "b_out + b_in"), choose("2", "b_out + b_in"))
	shown := map[model.Direction]string{0: "fo + fi > 0", model.Out: "fo > 0", model.In: "fi > 0"}[way]
	order := []string{"if(inside, answered OR outoutside, fo > 0 AND NOT outrefused) DESC", "inside DESC", "greatest(eo, ei) DESC", "far", "host"}
	if len(threats) > 0 {
		order = append([]string{b.inPrefixes("far", threats) + " DESC"}, order...)
	}
	return "SELECT " + strings.Join(outer, ", ") + " FROM (SELECT " + strings.Join(seen, ", ") + " FROM (SELECT " + strings.Join(pairs, ", ") + " FROM (SELECT " + strings.Join(routers, ", ") +
		" FROM (" + records + ") GROUP BY f, h, w, ins, cou, ro, no) GROUP BY f, ins, no, hk)) GROUP BY f, ins, hk HAVING " + shown +
		" ORDER BY " + strings.Join(order, ", ") + " LIMIT " + itoa(mostTouched+1)
}

// again takes the facts of choose one level up, back to the names of facts.
func again(n, by string) (out []string) {
	for _, f := range endFacts {
		out = append(out, "argMax("+f+n+", "+by+") AS "+f+"_"+n)
	}
	return out
}

// Run is a time in which a router missed nothing.
type Run struct{ From, To time.Time }

// mostRuns is how many pieces of time are read. A router that is cut into more has no verdict for the rest.
const mostRuns = 100_000

// Whole gives the times in which each router sent everything that it saw, so that "it saw nothing" means that nothing was there. Of the
// newest minutes those count in which the router sent, and in which no part of it is silent that had flows in the hour before: a part that
// sends only templates is silent as a rule. late is how much longer than others a router takes to report a long transfer, by its timeouts:
// so much more after the end is read.
func (q *Querier) Whole(ctx context.Context, v model.Viewer, routers []uint32, from, to time.Time) (out map[uint32][]Run, late map[uint32]time.Duration, err error) {
	out, late = map[uint32][]Run{}, map[uint32]time.Duration{}
	if len(routers) == 0 || !from.Before(to) {
		return out, late, nil
	}
	err = q.gated(ctx, v, 0, func(ctx context.Context) error {
		a := &args{}
		p := &period{from: from.UnixMilli(), to: to.UnixMilli()}
		all, err := q.timeouts(ctx, routers)
		if err != nil {
			return err
		}
		for id, t := range all {
			more := max(0, reach(t)-reach(timeouts{active: onTime}))
			late[id], p.to = time.Duration(more)*time.Millisecond, max(p.to, to.UnixMilli()+more)
		}
		known := model.Known(q.o.Clock.Now())
		silent := "packets + records = 0 AND (router, domain) IN (SELECT router, domain FROM router_1m WHERE time >= " + a.seconds(known.Add(-time.Hour).Unix()) + " AND time < " + a.seconds(known.Unix()) +
			" AND records > 0 AND router IN " + a.ids(routers) + ")"
		rows, err := rowsBy[struct {
			Router uint32
			A, Z   int64
		}](ctx, q, "SELECT router, min(t) AS a, max(t) + 60 AS z FROM (SELECT router, t, t - 60 * row_number() OVER (PARTITION BY router ORDER BY t) AS g FROM (SELECT router, toInt64(toUnixTimestamp(time)) AS t FROM router_1m FINAL WHERE "+
			p.minutes(a)+" AND router IN "+a.ids(routers)+" GROUP BY router, time HAVING "+routerShare+" = 1 AND (sum(packets + records) > 0 AND countIf("+silent+") = 0 OR time < "+a.seconds(known.Unix())+"))) GROUP BY router, g ORDER BY router, a LIMIT "+itoa(mostRuns), a)
		for _, r := range rows {
			out[r.Router] = append(out[r.Router], Run{time.Unix(r.A, 0).UTC(), time.Unix(r.Z, 0).UTC()})
		}
		return err
	})
	return out, late, err
}

// Last is when an address was seen last, and in how many records.
type Last struct {
	Records int64
	At      time.Time
}

// mostSeen is how many addresses LastSeen reads.
const mostSeen = 100_000

// LastSeen gives each address of the prefixes that a record since a time has. Where routers on both sides of the firewall saw it, it has the
// records of the side with more, and where nobody counts it, those of the router that saw the most. nil: there are too many addresses.
func (q *Querier) LastSeen(ctx context.Context, v model.Viewer, prefixes []netip.Prefix, since time.Time) (map[netip.Addr]Last, error) {
	out := map[netip.Addr]Last{}
	if len(prefixes) == 0 {
		return out, nil
	}
	err := q.gated(ctx, v, 0, func(ctx context.Context) error {
		a := &args{}
		b := &builder{q: &question{ix: q.current()}, a: a, t: flow}
		from, where := b.fromRanges(prefixes)
		rows, err := rowsBy[struct {
			X    netip.Addr
			N, T int64
		}](ctx, q, "SELECT x, toInt64(greatest(sumIf(n1, mark = 1), sumIf(n1, mark = 3), maxIf(n1, mark = 2))) AS n, toInt64(max(t1)) AS t FROM (SELECT x, mark, router, count() AS n1, max(toUnixTimestamp(time)) AS t1 FROM (SELECT "+from+
			" AS c_from, time, mark, router, if(c_from, src_addr, dst_addr) AS x FROM flow WHERE time >= "+a.seconds(since.Unix())+" AND mark != "+itoa(model.Extra)+" AND "+where+") GROUP BY x, mark, router) GROUP BY x LIMIT "+itoa(mostSeen+1), a)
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
