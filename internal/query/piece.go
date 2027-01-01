package query

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// shape says what a query gives for each row that it reads.
type shape struct {
	keys  []column
	cells cells
	which int      // 0: the period asked for. 1: the one to compare with
	more  []string // extra columns, for conversations
}

// selects gives one SELECT for each stretch of a period: k0, k1 ... are the columns of group_by, d the direction, c the
// cell, w the period, and b, p, f the bytes, packets and flows. h is the host at the far end.
func (q *question) selects(a *args, p *period, s shape) []string {
	if at := gatewayAt(s.keys); at >= 0 && !q.exits {
		return []string{q.byGateway(a, p, s, at)}
	}
	var out []string
	for _, x := range p.pieces {
		b := &builder{q: q, a: a, t: x.t, p: p, late: x.late, once: q.once || q.both && !q.hosts}
		switch {
		case x.t.ofServers():
			out = append(out, b.byServer(x.spans, s)...)
			continue
		case x.t.ofPairs():
			out = append(out, b.byPair(x.spans, s)...)
			continue
		case x.t != flow:
			out = append(out, b.summary(x.spans, s, ""))
			continue
		}
		for _, whole := range x.spans {
			for _, sp := range s.cells.split(whole) {
				for _, y := range b.stretches(sp, s) {
					out = append(out, b.records(sp, y, s))
				}
			}
		}
	}
	return out
}

// columns are the same for each table, so that the parts of a period fit together.
func (b *builder) columns(s shape, bytes, packets, flows string) string {
	var list []string
	for i, c := range s.keys {
		k, _ := b.key(c)
		list = append(list, fmt.Sprintf("%s AS k%d", k, i))
	}
	list = append(list, "c_d AS d", itoa(s.which)+" AS w", bytes+" AS b", packets+" AS p", flows+" AS f")
	if b.q.whole {
		list = append(list, "if("+cmp.Or(b.onlyHosts(), "1")+", 1, 2) AS r")
	}
	if s.cells.step > 0 {
		list = append(list, s.cells.number(b.a, "c_t")+" AS c")
	}
	if b.q.hosts {
		list = append(list, "if(c_o, dst_addr, src_addr) AS h")
	}
	return strings.Join(append(list, s.more...), ", ")
}

// frame puts the parts of one SELECT together. with has the names that orient does not need.
func (b *builder) frame(with []string, columns, where string) string {
	with, keep := b.ends(with)
	with = append(with, "toUInt8("+b.direction()+") AS c_d")
	conds := append([]string{where, keep}, b.conditions()...)
	if b.q.dir != 0 && (len(b.q.sizes) == 0 || b.once) { // a size tests both directions of a conversation: having
		conds = append(conds, "c_d = "+itoa(b.q.dir))
		if b.t.hosts() && b.q.view == apitypes.QueryViewCounted && !b.q.pairs && !b.q.centers {
			conds = append(conds, b.nearIs(map[model.Direction]string{model.In: "dst", model.Out: "src"}[b.q.dir]))
		}
	}
	if b.t == hosts5m[0] {
		conds = append(conds, "(direction = 2) = c_o") // a flow between two hosts has two rows: the one of the near end
	}
	return "WITH " + strings.Join(append(with, b.names()...), ", ") + " SELECT " + columns + " FROM " + b.from() + " WHERE " + and(conds...)
}

// ends adds the names that say which end of a record is the near one. keep is the condition of the records that have one.
func (b *builder) ends(with []string) (names []string, keep string) {
	if b.ranged() {
		with = append(with, b.number("src")+" AS c_range_src", b.number("dst")+" AS c_range_dst")
	}
	near, tie, keep := b.orient()
	return append(with, "("+near+") AS c_o", "("+tie+") AS c_tie"), keep
}

// nearIs is what the selection says of a side when that side is the near end. It follows from orient, and only makes the read shorter: the
// table is sorted by the site of the source, and has an index for each address.
func (b *builder) nearIs(side string) string {
	if b.long() {
		return ""
	}
	other := map[string]string{"src": "dst", "dst": "src"}[side]
	var any []string
	for _, t := range b.q.anchors() {
		any = append(any, "("+b.end(t, side)+")")
	}
	all := []string{or(any...)}
	for _, t := range b.q.terms {
		switch {
		case t.not || t.narrows:
		case t.end == "near":
			all = append(all, "("+b.end(t, side)+")")
		case t.end == "far":
			all = append(all, "("+b.end(t, other)+")")
		}
	}
	return and(all...)
}

func (b *builder) direction() string {
	if b.q.view != apitypes.QueryViewInterface || b.q.centers || b.q.both || b.q.ranksEnds() {
		if b.q.pairs {
			return "if(if(c_tie, src_addr <= dst_addr, c_o), 2, 1)"
		}
		return "if(c_o, 2, 1)"
	}
	if b.t == flow {
		return "c_side"
	}
	return "direction"
}

func (b *builder) from() string {
	if b.t == flow && b.q.view == apitypes.QueryViewInterface && !b.once {
		return "flow ARRAY JOIN [in_if, out_if] AS c_if, [1, 2] AS c_side"
	}
	if b.t.ofPairs() {
		return pairsHere
	}
	return b.t.name
}

// summary reads whole steps. also is one more condition, or "".
func (b *builder) summary(spans []span, s shape, also string) string {
	where := []string{b.steps(spans), also}
	switch b.t {
	case outside[0], outside[1]:
		mark := model.Counted
		if b.q.view == apitypes.QueryViewOutside {
			mark = model.Outside
		}
		where = append(where, "mark = "+itoa(mark))
	case lines[0], lines[1]:
		where = append(where, b.chosen())
	}
	with := []string{"toInt64(toUnixTimestamp(time)) AS c_t"}
	if b.twice {
		with = append(with, "arrayJoin([0, 1]) AS c_none")
	}
	return b.frame(with, b.columns(s, b.added("bytes"), b.added("packets"), b.added("flows")), and(where...))
}

// steps is the condition that a row of a summary is in one of some stretches of time.
func (b *builder) steps(spans []span) string {
	low, high := spans[0].from, spans[0].to
	var any []string
	for _, x := range spans {
		low, high = min(low, x.from), max(high, x.to)
		any = append(any, "(time >= "+b.a.seconds(x.from/1000)+" AND time < "+b.a.seconds(x.to/1000)+")")
	}
	where := "time >= " + b.a.seconds(low/1000) + " AND time < " + b.a.seconds(high/1000)
	if len(any) > 1 {
		where += " AND " + or(any...)
	}
	return where
}

// seconds is a stretch of the column time. inner: every record that begins in it lies whole in the period.
type seconds struct {
	from, to int64
	inner    bool
}

// secondsOf is where the records of a stretch of time begin: in it, or up to an hour before.
func secondsOf(x span) seconds {
	return seconds{from: (x.from - longest) / 1000, to: (x.to + 999) / 1000}
}

// stretches cuts a long period in three: its first and its last hour, in which a record can be cut, and the time between them. There,
// flo needs no exact time of a record, and those columns are a third of what it would read.
func (b *builder) stretches(x span, s shape) []seconds {
	all := secondsOf(x)
	low, high := (x.from+999)/1000, (x.to-longest)/1000 // time is the full second: a record lasts up to a second more than an hour from it
	if s.cells.step > 0 || b.q.parts > 0 || b.q.joined || x.from < 0 || high-low < 2*longest/1000 || b.long() {
		return []seconds{all}
	}
	return []seconds{{from: all.from, to: low}, {from: low, to: high, inner: true}, {from: high, to: all.to}}
}

// longSelection is from how many characters on flo writes the conditions of a selection only once: three times such as 2,000 prefixes make a
// statement that the database refuses.
const longSelection = 8 << 10

func (b *builder) long() bool {
	near, tie, keep := b.orient()
	return len(near)+len(tie)+len(keep)+len(strings.Join(append(b.conditions(), b.named...), "")) > longSelection
}

// records reads the part of each record that is in a stretch of time. The amounts are the difference of two running
// totals, as in the summaries, so both add up to the same bytes. at says which of these records.
func (b *builder) records(x span, at seconds, s shape) string {
	from, to := b.a.number(x.from), b.a.number(x.to)
	where := []string{b.beginning(at), b.lasting(x), b.marks()}
	bytes, packets, flows := part("bytes"), part("packets"), "toUInt64(from_ms >= c_lo AND from_ms < c_hi)"
	if at.inner {
		where[1], bytes, packets, flows = "", "bytes", "packets", "toUInt64(1)"
	}
	var side []string
	if b.once {
		var chosen string
		side, chosen = b.side()
		where = append(where, chosen)
	} else if b.q.view == apitypes.QueryViewInterface {
		where = append(where, b.chosen())
	}
	if b.late {
		where = append(where, b.uncounted())
	}
	if len(b.q.tunnels) > 0 {
		where = append(where, not(b.packed()))
	}
	if b.q.joined {
		where = append(where, b.best())
	}
	where = append(where, b.rows())
	step, origin := s.cells.step, int64(0)
	if b.q.parts > 0 && (step == 0 || step > b.q.parts) {
		step = b.q.parts
	} else if step > 0 {
		origin = s.cells.at(x.from).origin
	}
	with := []string{from + " AS c_lo", to + " AS c_hi"}
	if step > 0 {
		o, n := b.a.number(origin), b.a.number(step)
		first := "intDiv(greatest(from_ms, " + from + ") - " + o + ", " + n + ")"
		last := "intDiv(least(greatest(to_ms, from_ms + 1), " + to + ") - 1 - " + o + ", " + n + ")"
		with = []string{
			"arrayJoin(range(toUInt32(" + first + "), toUInt32(" + last + ") + 1)) AS c_i",
			"greatest(" + from + ", " + o + " + c_i * " + n + ") AS c_lo",
			"least(" + to + ", " + o + " + (c_i + 1) * " + n + ") AS c_hi"}
	}
	with = append(append(with, "intDiv(c_lo, 1000) AS c_t"), side...)
	return b.frame(with, b.columns(s, bytes, packets, flows), and(where...))
}

// rows is the condition that a flow is in a row, where the read is not for the total too.
func (b *builder) rows() string {
	if b.q.whole {
		return ""
	}
	return b.onlyHosts()
}

// onlyHosts is the condition that the near end is a host, where each row is one. "": there is none.
func (b *builder) onlyHosts() string {
	switch near := "if(c_o, src_scope, dst_scope)"; {
	case b.q.both && b.q.has("host") && b.q.view == apitypes.QueryViewCounted:
		return near + " BETWEEN 1 AND 3"
	case b.q.hostTerm():
	case b.q.family[0] == hosts5m[0]:
		return near + " BETWEEN 1 AND 3" // as host_5m, which has enterprise hosts only
	case b.q.view == apitypes.QueryViewCounted && b.q.ranksEnds() && b.q.has("host"):
		return near + " != " + itoa(model.ScopeFirewallNAT) // the firewall is no host, and the server behind has a row
	}
	return ""
}

// during is the condition that a record has a part in a stretch of time. The time comes first: the table is sorted by it.
func (b *builder) during(x span) string { return b.beginning(secondsOf(x)) + " AND " + b.lasting(x) }

func (b *builder) beginning(at seconds) string {
	return "time >= " + b.a.seconds(at.from) + " AND time < " + b.a.seconds(at.to)
}

func (b *builder) lasting(x span) string {
	from, to := b.a.number(x.from), b.a.number(x.to)
	return "from_ms < " + to + " AND (to_ms > " + from + " OR from_ms >= " + from + ")"
}

// part is the share of an amount that falls between c_lo and c_hi. Multiplied in 128 bits: 64 overflow without an error.
func part(amount string) string {
	upTo := func(at string) string {
		return "multiIf(" + at + " <= from_ms, toUInt64(0), " + at + " >= to_ms, " + amount + ", toUInt64(intDiv(toUInt128(" + amount + ") * toUInt128(greatest(" + at + " - from_ms, 0)), toUInt128(greatest(to_ms - from_ms, 1)))))"
	}
	return "if(from_ms >= c_lo AND to_ms <= c_hi, " + amount + ", toUInt64(" + upTo("c_hi") + " - " + upTo("c_lo") + "))"
}

func (b *builder) marks() string {
	switch {
	case b.q.every:
		return ""
	case b.q.exits:
		return "mark IN (1, 2) AND (mark = 1 OR " + b.leftByFirewall() + ")"
	case b.q.view == apitypes.QueryViewInterface:
		return "mark != 4"
	case b.q.view == apitypes.QueryViewOutside:
		return "mark = 3"
	}
	return "mark = 1"
}

// chosen is the condition that a row is about one of the chosen interfaces.
func (b *builder) chosen() string { return b.ofChosen(b.line()) }

// chosenAt is the same for one of the two interfaces of a record.
func (b *builder) chosenAt(index string) string { return b.ofChosen(b.lineAt(index)) }

func (b *builder) ofChosen(line string) string {
	c := b.q.chosen
	any := line + " != 0"
	if len(c.whole) > 0 {
		any = or(any, in("router", b.a.ids(c.whole)))
	}
	return and(in("router", b.a.ids(sorted(c.routers))), any)
}

// best keeps of each direction of a conversation the records of one router: the one that saw the most of it in the period.
// For the same amount, the one at the site with the higher rank, then the older one.
func (b *builder) best() string {
	inner := *b.q
	inner.joined = false
	ib := &builder{q: &inner, a: b.a, t: flow, p: b.p}
	const key = "src_addr, dst_addr, src_port, dst_port, protocol"
	site := b.lead("router", b.q.ix.routerSites())
	return "(" + key + ", router) IN (SELECT " + key + ", argMax(router, (c_sum, c_field, -toInt64(router))) FROM (WITH " + b.a.number(b.p.from) + " AS c_lo, " + b.a.number(b.p.to) + " AS c_hi SELECT " + key + ", router, sum(" + part("bytes") + ") AS c_sum, any(" + site + " NOT IN " + b.a.ids(b.q.ix.centers) + ") AS c_field FROM " + ib.from() +
		" WHERE " + and(b.during(span{b.p.from, b.p.to}), b.marks(), ib.chosen()) +
		" GROUP BY " + key + ", router) GROUP BY " + key + ")"
}
