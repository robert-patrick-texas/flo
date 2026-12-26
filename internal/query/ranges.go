package query

import (
	"net/netip"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// renumber finds the new ranges that change the answer, and the moment up to which records carry the number of a larger
// range. from is the start of the oldest period, or of the oldest data.
func (q *question) renumber(from int64) {
	if !q.need["range"] {
		return
	}
	for i := range q.ix.s.Ranges {
		r := &q.ix.s.Ranges[i]
		if r.Since.UnixMilli() <= from+hour || r.Ended != nil || !q.matters(r) {
			continue
		}
		q.fresh = append(q.fresh, r)
		q.until = max(q.until, r.Since.UnixMilli())
	}
	if len(q.fresh) > maxFresh {
		q.notes = append(q.notes, itoa(len(q.fresh))+" ranges are newer than the start of this period. Older flows are counted in the ranges around them.")
		q.fresh, q.until = nil, 0
		return
	}
	slices.SortStableFunc(q.fresh, func(a, b *model.Range) int { return b.Prefix.Bits() - a.Prefix.Bits() })
	if q.until > 0 {
		// The collector takes new settings within seconds. Whole hours let the summary go on without an edge.
		q.until = (q.until + 5*minute + hour - 1) / hour * hour
	}
}

// maxFresh is how many new ranges one question looks up by address in the records. Beyond it the summaries answer with
// the numbers that they have, and a note says so.
const maxFresh = 300

// matters says that a new range gives another answer to this question than the range around it.
func (q *question) matters(r *model.Range) bool {
	around := q.ix.around(r)
	if q.has("range") {
		return true
	}
	if q.has("label") && r.Label != around.Label || q.has("organization") && r.Organization != around.Organization {
		return true
	}
	for _, t := range q.terms {
		switch t.field {
		case "label":
			if r.Label != around.Label && (slices.Contains(t.ids, r.Label) != slices.Contains(t.ids, around.Label)) {
				return true
			}
		case "organization":
			if r.Organization != around.Organization {
				return true
			}
		case "range":
			if q.ix.named(t.ids, r.Prefix) && !q.ix.named(t.ids, around.Prefix) {
				return true
			}
		case "provider":
			if q.ix.listed(r.Prefix) {
				return true
			}
		case "group":
			if slices.ContainsFunc(t.ids, func(id uint32) bool { return q.ix.regrouped(id, r, around, 0) }) {
				return true
			}
		}
	}
	if q.has("provider") && q.ix.listed(r.Prefix) {
		return true
	}
	return q.has("group") && slices.ContainsFunc(q.ix.s.Groups, func(g model.Group) bool { return q.ix.regrouped(g.ID, r, around, 0) })
}

// listed says that a published list holds a part of a prefix.
func (ix *index) listed(p netip.Prefix) bool {
	return slices.ContainsFunc(ix.s.Providers, func(x model.Provider) bool { return slices.ContainsFunc(x.Prefixes, p.Overlaps) })
}

// regrouped says that a group holds a range and not the one around it, or the other way, by what a range number tells.
func (ix *index) regrouped(id uint32, r, around *model.Range, depth int) bool {
	g := ix.groups[id]
	if g == nil || depth > maxGroupDepth {
		return false
	}
	for _, m := range []*model.Members{&g.Includes, &g.Excludes} {
		held := func(x *model.Range) bool {
			return slices.Contains(m.Labels, x.Label) || slices.ContainsFunc(m.Prefixes, func(p netip.Prefix) bool { return x.Prefix.IsValid() && holds(p.Masked(), x.Prefix) })
		}
		if held(r) != held(around) || (len(m.Providers) > 0 && ix.listed(r.Prefix)) {
			return true
		}
		if slices.ContainsFunc(m.Groups, func(id uint32) bool { return ix.regrouped(id, r, around, depth+1) }) {
			return true
		}
	}
	return false
}

// around gives the range around one, or a row without facts.
func (ix *index) around(r *model.Range) *model.Range {
	if p := ix.ranges[r.Parent]; p != nil {
		return p
	}
	return &model.Range{}
}

// named says that a prefix is in one of the ranges that a term names.
func (ix *index) named(ids []uint32, p netip.Prefix) bool {
	return p.IsValid() && slices.ContainsFunc(ids, func(id uint32) bool { return ix.ranges[id] != nil && holds(ix.ranges[id].Prefix, p) })
}

// number gives the range number of one side of a record. A record from before a new range carries the number of a larger
// one. Its address says that it belongs to the new one, unless its number is of a range inside that.
func (b *builder) number(side string) string {
	stored := side + "_range"
	address := side + "_addr"
	if len(b.q.fresh) == 0 {
		return stored
	}
	out := "multiIf("
	for _, r := range b.q.fresh {
		low, high := bounds(r.Prefix)
		out += address + " BETWEEN " + b.a.address(low) + " AND " + b.a.address(high) + " AND " + stored + " NOT IN " + b.a.ids(b.q.ix.inside(r.Prefix)) + ", toUInt32(" + b.a.number(int64(r.Number)) + "), "
	}
	return out + stored + ")"
}

// bounds gives the first and the last address of a prefix, as the table holds them.
func bounds(p netip.Prefix) (low, high netip.Addr) {
	a, ones := p.Masked().Addr().As16(), p.Bits()
	if p.Addr().Is4() {
		ones += 96
	}
	z := a
	for i := ones; i < 128; i++ {
		z[i/8] |= 1 << (7 - i%8)
	}
	return netip.AddrFrom16(a), netip.AddrFrom16(z)
}

// visible gives for each restricted range the first range around it that a reader may know.
func (ix *index) visible() pairs {
	var p pairs
	for i := range ix.s.Ranges {
		if r := &ix.s.Ranges[i]; r.Class.Restricted() {
			p.add(r.Number, ix.shown(r.Number))
		}
	}
	return p
}

func (ix *index) shown(number uint32) uint32 {
	for range 128 {
		r := ix.ranges[number]
		if r == nil || !r.Class.Restricted() {
			return number
		}
		number = r.Parent
	}
	return model.RangeUnassigned
}
