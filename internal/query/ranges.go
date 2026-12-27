package query

import (
	"cmp"
	"maps"
	"net/netip"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

// renumber finds the new ranges that change the answer, and the moment up to which records carry the number of a larger
// range. from is the start of the oldest period, or of the oldest data.
func (q *question) renumber(from int64) {
	if q.family[0] == hosts5m[0] && q.hostTerm() {
		q.sinceHost(from)
		return
	}
	if !q.need["range"] {
		return
	}
	for i := range q.ix.s.Ranges {
		r := &q.ix.s.Ranges[i]
		if r.Since.UnixMilli() <= from || r.Ended != nil || q.reader && q.ix.hides(r) || !q.matters(r) {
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
		q.until = settledIn(q.until)
	}
}

// settledIn is when the summaries surely have what a new range changed. The collector takes new settings within seconds.
// Whole hours let the summary go on without an edge.
func settledIn(ms int64) int64 { return (ms + 5*minute + hour - 1) / hour * hour }

// sinceHost finds up to when host_5m has nothing of the host that is named, because it was no address of the enterprise.
func (q *question) sinceHost(from int64) {
	for _, t := range q.terms {
		if t.field != "host" {
			continue
		}
		if since := q.ix.enterpriseSince(t.addrs[0]); since > from {
			q.until = settledIn(since)
		}
	}
}

// maxFresh is how many new ranges one question looks up by address in the records. Beyond it the summaries answer with
// the numbers that they have, and a note says so.
const maxFresh = 300

// matters says that a new range gives another answer to this question than the range around it.
func (q *question) matters(r *model.Range) bool {
	around := q.around(r)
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
			selected := func(number uint32, p netip.Prefix) bool {
				return slices.Contains(t.ids, number) || q.ix.named(t.ids, p)
			}
			if selected(r.Number, r.Prefix) != selected(q.before(r), around.Prefix) {
				return true
			}
		case "provider":
			if q.ix.table().Listed(r.Prefix) {
				return true
			}
		case "group":
			if slices.ContainsFunc(t.ids, func(id uint32) bool { return q.ix.regrouped(id, r, around, 0) }) {
				return true
			}
		}
	}
	if q.has("provider") && q.ix.table().Listed(r.Prefix) {
		return true
	}
	return q.has("group") && slices.ContainsFunc(q.ix.s.Groups, func(g model.Group) bool { return q.ix.regrouped(g.ID, r, around, 0) })
}

// regrouped says that a group holds a range and not the one around it, or the other way, by what a range number tells.
func (ix *index) regrouped(id uint32, r, around *model.Range, depth int) bool {
	g := ix.groups[id]
	if g == nil || depth > maxGroupDepth {
		return false
	}
	for _, m := range []*model.Members{&g.Includes, &g.Excludes} {
		held := func(x *model.Range) bool {
			return slices.Contains(m.Labels, x.Label) || slices.ContainsFunc(m.Prefixes, func(p netip.Prefix) bool { return x.Prefix.IsValid() && ranges.Holds(p.Masked(), x.Prefix) })
		}
		if held(r) != held(around) || (len(m.Providers) > 0 && ix.table().Listed(r.Prefix)) {
			return true
		}
		if slices.ContainsFunc(m.Groups, func(id uint32) bool { return ix.regrouped(id, r, around, depth+1) }) {
			return true
		}
	}
	return false
}

// around gives the range around one, or a row without facts.
func (q *question) around(r *model.Range) *model.Range {
	if p := q.ix.ranges[r.Parent]; p != nil {
		return p
	}
	return &model.Range{}
}

// before gives the number that a flow of a new range carries from the time before it: a published list has its own.
func (q *question) before(r *model.Range) uint32 {
	n := r.Parent
	if q.reader {
		n = q.ix.shown(n)
	}
	return q.ix.listed(n, r.Prefix)
}

func (ix *index) listed(number uint32, p netip.Prefix) uint32 {
	if number == model.RangeInternet {
		return cmp.Or(ix.table().ListOf(p), number)
	}
	return number
}

// named says that a prefix is in one of the ranges that a term names.
func (ix *index) named(ids []uint32, p netip.Prefix) bool {
	return p.IsValid() && slices.ContainsFunc(ids, func(id uint32) bool { return ix.ranges[id] != nil && ranges.Holds(ix.ranges[id].Prefix, p) })
}

// ranged says that the range numbers of a row are worked out, and not used as they are stored.
func (b *builder) ranged() bool { return b.t == flow && len(b.q.fresh) > 0 }

// number gives the range number of one side of a record. One from before a new range carries the number of a larger range. Its
// address says that it belongs to the new one, unless its number is of a range inside that.
func (b *builder) number(side string) string {
	stored := side + "_range"
	address := side + "_addr"
	out := "multiIf("
	for _, r := range b.q.fresh {
		low, high := r.Prefix.Masked().Addr(), ranges.Last(r.Prefix)
		out += address + " BETWEEN " + b.a.address(low) + " AND " + b.a.address(high) + " AND " + stored + " NOT IN " + b.a.ids(b.q.ix.inside(r.Prefix)) + ", toUInt32(" + b.a.number(int64(r.Number)) + "), "
	}
	return out + stored + ")"
}

// nothing has the facts of address space that no range holds.
var nothing = ranges.TableOf(new(model.Settings))

// hides says that a read-only account sees the range around this one in its place (P-17). That is so for a range that only the
// list of watched and threat ranges names: it has every fact of the one around it. One with a fact of its own is known from
// elsewhere, such as the page of its label. It shows as any other range, without that class: to hide it would tell. A
// range that has ended may have been watched, and the settings do not say so.
func (ix *index) hides(r *model.Range) bool {
	if r.Ended != nil || !r.Class.Restricted() {
		return r.Ended != nil
	}
	around := ix.ranges[r.Parent]
	if around == nil {
		f := nothing.Find(r.Prefix.Addr())
		around = &model.Range{Site: f.Site, Scope: f.Scope, Class: f.Class}
	}
	return r.Site == around.Site && r.Scope == around.Scope && r.Class.ForReader() == around.Class.ForReader() && r.ClassGiven == around.ClassGiven &&
		r.Organization == around.Organization && r.Label == around.Label && r.Function == around.Function && maps.Equal(r.Tags, around.Tags)
}

// visible gives for each range that a reader does not see the one that shows in its place.
func (ix *index) visible() pairs {
	var p pairs
	for i := range ix.s.Ranges {
		if r := &ix.s.Ranges[i]; ix.hides(r) {
			p.add(r.Number, ix.shown(r.Number))
		}
	}
	return p
}

// shown gives the number that a reader sees for a range: its own, or that of the first range or list around it that he sees.
func (ix *index) shown(number uint32) uint32 {
	inside := ix.ranges[number]
	for range 128 {
		r := ix.ranges[number]
		if r == nil || !ix.hides(r) {
			break
		}
		number = cmp.Or(r.Parent, model.RangeUnassigned)
	}
	if inside == nil {
		return number
	}
	return ix.listed(number, inside.Prefix)
}
