package query

import (
	"net/netip"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

// table finds what an address is by the settings in force, as the collector does. It is made when the first question needs it.
func (ix *index) table() *ranges.Table {
	ix.once.Do(func() { ix.addresses = ranges.TableOf(ix.s) })
	return ix.addresses
}

// listOf gives the published list that holds all of a range outside the enterprise. 0: none. Its flows carry the number of the
// range, and are in the list too. A list that holds only a part of a range cannot be seen from that number.
func (ix *index) listOf(r *model.Range) uint32 {
	if !r.Scope.Outside() {
		return 0
	}
	return ix.table().ListOf(r.Prefix)
}

// inLists says that a known range lies whole inside a published list.
func (ix *index) inLists() bool {
	for i := range ix.s.Ranges {
		if ix.listOf(&ix.s.Ranges[i]) != 0 {
			return true
		}
	}
	return false
}

// factsOf says what an address is by the settings in force, and which published list holds it. nil: none.
func (ix *index) factsOf(a netip.Addr) (model.Facts, *model.Provider) {
	e := ix.table().Find(a.Unmap())
	return e.Facts, ix.providers[e.Provider]
}

// enterprise says what the collector says of an address that arrives now.
func (ix *index) enterprise(a netip.Addr) bool {
	f, _ := ix.factsOf(a)
	return f.Scope.Enterprise()
}

// enterpriseSince is the moment, in ms, from which an address of the enterprise surely was one on arrival: host_5m has
// nothing of it from before. 0: always. The settings do not say what a range was before it ended.
func (ix *index) enterpriseSince(a netip.Addr) int64 {
	moments := []int64{0}
	var around []*model.Range
	for i := range ix.s.Ranges {
		r := &ix.s.Ranges[i]
		if !r.Prefix.Contains(a) {
			continue
		}
		around, moments = append(around, r), append(moments, r.Since.UnixMilli())
		if r.Ended != nil {
			moments = append(moments, r.Ended.UnixMilli())
		}
	}
	ours := func(at int64) bool {
		var best *model.Range
		for _, r := range around {
			if r.Since.UnixMilli() <= at && (r.Ended == nil || at < r.Ended.UnixMilli()) && (best == nil || r.Prefix.Bits() > best.Prefix.Bits()) {
				best = r
			}
		}
		if best == nil || best.Ended != nil {
			return ranges.Private(a)
		}
		return best.Scope.Enterprise()
	}
	slices.Sort(moments)
	since := int64(0)
	for i := range len(moments) - 1 {
		if !ours(moments[i]) {
			since = moments[i+1]
		}
	}
	return since
}

// memberOf is builder.member for one address and not for a table.
func (ix *index) memberOf(g *model.Group, f model.Facts, depth int) bool {
	if g == nil || depth > maxGroupDepth {
		return false
	}
	r := ix.ranges[f.Range]
	any := func(m *model.Members) bool {
		return m.Enterprise && !f.Scope.Outside() || slices.Contains(m.Sites, f.Site) || m.Classes&f.Class != 0 ||
			slices.Contains(m.Providers, f.Range) ||
			r != nil && len(m.Providers) > 0 && slices.Contains(m.Providers, ix.listOf(r)) ||
			r != nil && r.Label != 0 && slices.Contains(m.Labels, r.Label) ||
			r != nil && slices.ContainsFunc(m.Prefixes, func(x netip.Prefix) bool { return ranges.Holds(x.Masked(), r.Prefix) }) ||
			slices.ContainsFunc(m.Groups, func(id uint32) bool { return ix.memberOf(ix.groups[id], f, depth+1) })
	}
	return (g.Rest || any(&g.Includes)) && !any(&g.Excludes)
}
