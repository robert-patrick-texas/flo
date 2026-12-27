package query

import (
	"maps"
	"net/netip"
	"slices"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// builder writes the SQL that reads one table for one period. Its names in the SQL begin with c_:
//
//	c_o    the source is the near end
//	c_tie  both ends could be the near one
//	c_d    1 in, 2 out: model.Direction
//	c_lo, c_hi  the part of the period that a row of a record is for, in ms
//	c_t    the time of a row, in seconds
type builder struct {
	q *question
	a *args
	t *table
	p *period

	once bool // a list of records: each one once, also when it arrived and left by chosen interfaces
}

// lead gives what a number leads to, or 0.
func (b *builder) lead(column string, p pairs) string {
	return "transform(" + column + ", " + b.a.ids(p.from) + ", " + b.a.ids(p.to) + ", toUInt32(0))"
}

// col gives a fact of the source (side src) or of the destination (side dst).
func (b *builder) col(fact, side string) string {
	if fact == "range" && b.ranged() {
		return "c_range_" + side // frame gives it: the text is long
	}
	switch b.t {
	case flow:
		return b.recordCol(fact, side)
	case outside[0], outside[1]:
		// One row says where the enterprise end is, and what the other end is.
		mine := (side == "src")
		pick := func(ours, theirs string) string {
			if mine {
				return "if(direction = 2, " + ours + ", " + theirs + ")"
			}
			return "if(direction = 2, " + theirs + ", " + ours + ")"
		}
		switch fact {
		case "site":
			return pick("site", "toUInt32(1)")
		case "scope":
			return pick("toUInt8(0)", "toUInt8(5)")
		case "as":
			return pick("toUInt32(0)", "asn")
		}
		return pick("toUInt32(0)", "provider") // range
	case hosts5m[0]:
		if fact == "host" {
			return "host" // only the near end is asked for
		}
		if side == "src" {
			return "if(direction = 2, site, far_site)"
		}
		return "if(direction = 2, far_site, site)"
	}
	return side + "_" + fact
}

func (b *builder) recordCol(fact, side string) string {
	switch fact {
	case "host":
		return side + "_addr"
	case "site":
		if b.q.view != apitypes.QueryViewOutside {
			break
		}
		if side == "src" { // as in the summary: one end is the enterprise, and the other one is outside
			return "if(" + leaves + ", src_site, toUInt32(1))"
		}
		return "if(" + leaves + ", toUInt32(1), dst_site)"
	}
	return side + "_" + fact
}

// leaves says of a record that it goes out of the enterprise, by the rule of the summary outside.
const leaves = "(dst_scope = 5 OR src_scope != 5)"

// inMap is the condition that a number leads to one of the wanted ones. 0 is wanted where it leads to nothing.
func (b *builder) inMap(column string, p pairs, wanted []uint32) string {
	none := slices.Contains(wanted, 0)
	var list []uint32
	for i, to := range p.to {
		if slices.Contains(wanted, to) != none {
			list = append(list, p.from[i])
		}
	}
	if none {
		return column + " NOT IN " + b.a.ids(list)
	}
	return in(column, b.a.ids(list))
}

// end is the condition of a term for one side.
func (b *builder) end(t term, side string) string {
	ix := b.q.ix
	switch t.field {
	case "site":
		return in(b.col("site", side), b.a.ids(t.ids))
	case "region", "site_kind":
		return b.inMap(b.col("site", side), ix.siteOf(t.field), t.ids)
	case "label", "provider":
		return b.inMap(b.col("range", side), ix.rangeOf(t.field), t.ids)
	case "organization":
		var all []uint32
		for _, id := range t.ids {
			all = append(all, ix.family(id)...)
		}
		if slices.Contains(t.ids, 0) {
			all = []uint32{0}
			for _, id := range t.ids {
				if id != 0 {
					all = append(all, ix.family(id)...)
				}
			}
		}
		return b.inMap(b.col("range", side), ix.rangeOf(t.field), all)
	case "range":
		var all []uint32
		for _, id := range t.ids {
			if r := ix.ranges[id]; r != nil {
				all = append(all, ix.inside(r.Prefix)...)
			} else {
				all = append(all, id)
			}
		}
		for i, shown := range b.q.hidden.to {
			if slices.Contains(t.ids, shown) {
				all = append(all, b.q.hidden.from[i])
			}
		}
		return in(b.col("range", side), b.a.ids(all))
	case "scope", "as", "port":
		return in(b.col(t.field, side), b.a.ids(t.ids))
	case "class":
		mask := uint32(0)
		for _, c := range t.ids {
			mask |= c
		}
		return "bitAnd(" + b.col("class", side) + ", " + b.a.number(int64(mask)) + ") != 0"
	case "group":
		return b.grouped(t.ids, side)
	case "host":
		is := in(b.col("host", side), b.a.addresses(t.addrs))
		if b.t == hosts5m[0] { // a row knows one of the two hosts: the source of what goes out
			return "(direction = " + map[string]string{"src": "2", "dst": "1"}[side] + " AND " + is + ")"
		}
		return is
	}
	return b.inPrefixes(side+"_addr", t.prefixes)
}

// inPrefixes is the condition that an address is in one of some prefixes. It has one part for each length: with one for each
// prefix, a few hundred of them make a statement that ClickHouse refuses.
func (b *builder) inPrefixes(column string, prefixes []netip.Prefix) string {
	const v4 = 96 // bits6 of 0.0.0.0/0
	lengths := map[int][]netip.Addr{}
	for _, p := range prefixes {
		lengths[bits6(p)] = append(lengths[bits6(p)], p.Masked().Addr())
	}
	var any []string
	for _, n := range slices.Sorted(maps.Keys(lengths)) {
		is := in("tupleElement(IPv6CIDRToRange("+column+", "+itoa(n)+"), 1)", b.a.addresses(lengths[n]))
		if n < v4 {
			is = "(" + is + " AND tupleElement(IPv6CIDRToRange(" + column + ", 96), 1) != toIPv6('::ffff:0:0'))"
		}
		any = append(any, is)
	}
	return or(any...)
}

// grouped is true for an address in one of the groups. 0 is in no group at all.
func (b *builder) grouped(ids []uint32, side string) string {
	var any []string
	for _, id := range ids {
		if id != 0 {
			any = append(any, b.member(id, side, 0))
			continue
		}
		var all []string
		for _, g := range b.q.ix.ordered(b.q.reader) {
			all = append(all, b.member(g.ID, side, 0))
		}
		if len(all) == 0 {
			return "1"
		}
		any = append(any, not(or(all...)))
	}
	return or(any...)
}

// orient says which end is near: contract/query.md, "Near, far, in and out". keep is the condition that an end fits.
//
// Where near. and far. fit both ways, and where nothing is selected, the site with the higher rank is near. Where the
// selection names one end and both fit it, or the ranks are equal, the source is near.
func (b *builder) orient() (near, tie, keep string) {
	if b.q.eachEnd() {
		inside := func(side string) string { return b.col("site", side) + " NOT IN (1, 3)" }
		near := map[model.Direction]string{0: "arrayJoin([1, 0])", model.In: "0", model.Out: "1"}[b.q.dir] // out of a row is what its end sent
		return near, "0", "if(c_o, " + inside("src") + " OR NOT " + inside("dst") + ", " + inside("dst") + ")"
	}
	anchors := b.q.anchors()
	var fitS, fitD, scoreS, scoreD []string
	for _, t := range anchors {
		scoreS, scoreD = append(scoreS, "("+b.end(t, "src")+")"), append(scoreD, "("+b.end(t, "dst")+")")
	}
	s, d := strings.Join(scoreS, " + "), strings.Join(scoreD, " + ")
	if len(anchors) > 0 {
		fitS, fitD = append(fitS, "("+s+") > 0"), append(fitD, "("+d+") > 0")
	}
	for _, t := range b.q.terms {
		if t.not || t.narrows || (t.end != "near" && t.end != "far") {
			continue
		}
		one, other := "src", "dst"
		if t.end == "far" {
			one, other = other, one
		}
		fitS, fitD = append(fitS, "("+b.end(t, one)+")"), append(fitD, "("+b.end(t, other)+")")
	}
	fs, fd := and(fitS...), and(fitD...)
	if b.q.centers { // arriving from the WAN: out of its source. Leaving by it: in to its destination
		if fs == "" {
			return "c_side = 1", "0", ""
		}
		return "c_side = 1", "0", "if(c_side = 1, " + fs + ", " + fd + ")"
	}
	if len(anchors) == 0 {
		s, d = b.standing("src"), b.standing("dst")
	}
	if fs == "" {
		return s + " >= " + d, s + " = " + d, ""
	}
	return fs + " AND (NOT " + fd + " OR " + s + " >= " + d + ")", fs + " AND " + fd + " AND " + s + " = " + d, "(" + fs + " OR " + fd + ")"
}

// eachEnd says that a flow stands at both of its ends, so far as they are in the enterprise: different hosts are counted, and nothing
// says which end is near. With one end alone, a server that sends to all field sites would be the far end of each, and have no row.
// What came through a line has one other end, but for rows that are ends themselves.
func (q *question) eachEnd() bool {
	return q.hosts && (q.view == apitypes.QueryViewCounted || q.ranksEnds()) && !q.pairs && !q.centers && !q.namesEnd()
}

// ranksEnds says that each row is an end, such as a host, and has the number of hosts that it met: those that it sent to, and those
// that sent to it.
func (q *question) ranksEnds() bool {
	return q.hosts && slices.ContainsFunc(q.by, func(c column) bool { return c.end == "near" })
}

// namesEnd says that the selection is about one end.
func (q *question) namesEnd() bool {
	return len(q.anchors()) > 0 || slices.ContainsFunc(q.terms, func(t term) bool { return !t.not && !t.narrows && (t.end == "near" || t.end == "far") })
}

// standing ranks an end when nothing is selected: a field site, then a data center, then an enterprise address with no
// known site, then outside, then none.
func (b *builder) standing(side string) string {
	if b.q.view == apitypes.QueryViewOutside {
		if b.t == flow {
			return "toUInt8(" + leaves + " = " + map[string]string{"src": "1", "dst": "0"}[side] + ")"
		}
		return "toUInt8(direction = " + map[string]string{"src": "2", "dst": "1"}[side] + ")"
	}
	site := b.col("site", side)
	return "multiIf(" + site + " = 3, 1, " + site + " = 1, 2, " + site + " = 2, 3, " + in(site, b.a.ids(b.q.ix.centers)) + ", 4, 5)"
}

// anchors are the terms that say which end is near: those without an end, of the first kind that the selection has.
func (q *question) anchors() []term {
	best := 0
	for _, t := range q.terms {
		if t.end == "" && !t.not && t.rank > 0 && (best == 0 || t.rank < best) {
			best = t.rank
		}
	}
	var out []term
	for _, t := range q.terms {
		if t.end == "" && !t.not && best > 0 && t.rank == best {
			out = append(out, t)
		}
	}
	return out
}

// conditions are those of all terms, but for near. and far., which orient has. A group without an end stands here: the near end
// is chosen without it, so a row of a ranking by group and the page of that group are the same traffic.
func (b *builder) conditions() []string {
	var out []string
	for _, t := range b.q.terms {
		_, f, _ := model.FindField(t.field)
		var c string
		switch {
		case !f.Ends:
			c = b.plain(t)
		case t.end == "":
			c = or("("+b.end(t, "src")+")", "("+b.end(t, "dst")+")")
		case t.end == "src" || t.end == "dst":
			c = b.end(t, t.end)
		case !t.not && !t.narrows:
			continue
		case t.end == "near":
			c = "if(c_o, " + b.end(t, "src") + ", " + b.end(t, "dst") + ")"
		default:
			c = "if(c_o, " + b.end(t, "dst") + ", " + b.end(t, "src") + ")"
		}
		if t.not {
			c = not(c)
		}
		out = append(out, "("+c+")")
	}
	return out
}

// plain is the condition of a term that belongs to no end.
func (b *builder) plain(t term) string {
	switch t.field {
	case "tag":
		return "hasAny(tags, " + b.a.ids(t.ids) + ")"
	case "router_app":
		var list []string
		for _, w := range t.words {
			list = append(list, quote(w))
		}
		return in("CAST(router_app, 'String')", b.a.array("String", list))
	}
	return in(b.fact(t.field), b.a.ids(t.ids))
}

// fact gives a field that belongs to no end, as a number.
func (b *builder) fact(field string) string {
	ix := b.q.ix
	switch field {
	case "app":
		return "category"
	case "initiator":
		return "multiIf(initiator = 1, if(c_o, 1, 2), initiator = 2, if(c_o, 2, 1), 3)"
	case "service":
		server := "multiIf(initiator = 1, dst_port, initiator = 2, src_port, least(src_port, dst_port))"
		return "bitOr(bitShiftLeft(toUInt32(protocol), 16), if(protocol IN " + b.a.ids(portProtocols()) + ", toUInt32(" + server + "), toUInt32(0)))"
	case "hour":
		return "toHour(toDateTime(c_t), " + b.a.text(b.q.zone.String()) + ")"
	case "weekday":
		return "toDayOfWeek(toDateTime(c_t), 0, " + b.a.text(b.q.zone.String()) + ")"
	case "data_center":
		return b.lead("router", ix.routerSites())
	case "interface":
		return b.line()
	case "role":
		if b.q.view != apitypes.QueryViewInterface {
			return "in_role"
		}
		return b.lead(b.line(), ix.interfaceOf(field))
	case "circuit", "carrier":
		return b.lead(b.line(), ix.interfaceOf(field))
	}
	return field // protocol, dscp, vrf, router
}

// line is the ID of the interface that a row is about: in the view interface the chosen one, else where it arrived.
func (b *builder) line() string {
	switch {
	case b.t != flow:
		return b.interfaceID("router", "interface", "toInt64(toUnixTimestamp(time)) * 1000", b.t.step)
	case b.q.view == apitypes.QueryViewInterface:
		return b.interfaceID("router", "c_if", sent, 0)
	}
	return b.lineAt("in_if")
}

func (b *builder) lineAt(index string) string { return b.interfaceID("router", index, sent, 0) }

// sent is when a router sent a record, in ms by the collector's clock: it says what an interface index meant.
const sent = "(toUnixTimestamp64Milli(exported) + clock_shift)"
