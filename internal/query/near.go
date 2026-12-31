package query

import (
	"slices"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// orient says which end is near: contract/query.md, "Near, far, in and out". keep is the condition that an end fits.
//
// Where near. and far. fit both ways, and where nothing is selected, the site with the higher rank is near. Where the
// selection names one end and both fit it, or the ranks are equal, the source is near.
func (b *builder) orient() (near, tie, keep string) {
	if b.q.both || b.q.eachEnd() {
		return b.eachOfBoth()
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

// eachOfBoth has a flow stand at both of its ends, so far as they are in the enterprise.
func (b *builder) eachOfBoth() (near, tie, keep string) {
	if b.t == hosts5m[0] {
		return "direction = 2", "0", "" // it has a row for each end already
	}
	inside := func(side string) string { return b.col("site", side) + " NOT IN (1, 3)" }
	if b.q.has("server") {
		inside = func(side string) string { return b.col("server", side) + " != 0" }
	}
	near = map[model.Direction]string{0: "arrayJoin([1, 0])", model.In: "0", model.Out: "1"}[b.q.dir] // out of a row is what its end sent
	src, dst := inside("src"), inside("dst")
	if b.q.both && !b.q.oneRead() { // what stays inside one row counts once for it
		dst += " AND " + b.endKey(b.q.by[0].field, "src") + " != " + b.endKey(b.q.by[0].field, "dst")
	} else {
		src += " OR NOT " + dst
	}
	return near, "0", "if(c_o, " + src + ", " + dst + ")"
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
