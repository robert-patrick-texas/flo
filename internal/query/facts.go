package query

import (
	"cmp"
	"net/netip"
	"slices"

	"github.com/gaissmai/bart"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// prefixes are the trees that say what an address is, by the settings in force. The rules are those of internal/ranges,
// which decides what the collector stores.
type prefixes struct {
	ranges    bart.Table[uint32] // the number of a range, or RangeUnassigned and RangeNone for address space that flo knows
	providers bart.Table[uint32]
}

// Address space that is nobody's on the Internet, and address space that no site can hold.
var (
	privateSpace = parsed("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7", "100.64.0.0/10", "198.18.0.0/15")
	noSiteSpace  = parsed("224.0.0.0/4", "255.255.255.255/32", "169.254.0.0/16", "0.0.0.0/8", "127.0.0.0/8", "ff00::/8", "fe80::/10", "::/128", "::1/128")
)

func parsed(texts ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(texts))
	for i, t := range texts {
		out[i] = netip.MustParsePrefix(t)
	}
	return out
}

// trees gives the prefixes. They are made when the first question needs them.
func (ix *index) trees() *prefixes {
	ix.once.Do(func() {
		t := &ix.prefixes
		for i := range ix.s.Ranges {
			if r := &ix.s.Ranges[i]; r.Ended == nil {
				t.ranges.Insert(r.Prefix.Masked(), r.Number)
			}
		}
		// A range for all of the Internet does not speak of private addresses, and gives no multicast address a site.
		for _, p := range privateSpace {
			_, own := t.ranges.Get(p)
			if n, held := t.ranges.LookupPrefix(p); !own && (!held || ix.ranges[n] != nil && ix.ranges[n].Scope.Outside()) {
				t.ranges.Insert(p, model.RangeUnassigned)
			}
		}
		for _, p := range noSiteSpace {
			if n, own := t.ranges.Get(p); !own || ix.ranges[n].Scope != model.ScopeNone {
				t.ranges.Insert(p, model.RangeNone)
			}
		}
		// Two lists can hold the same prefix: the one with the lowest order is put in last.
		lists := slices.SortedStableFunc(slices.Values(ix.s.Providers), func(a, b model.Provider) int { return cmp.Compare(b.Order, a.Order) })
		for _, l := range lists {
			for _, p := range l.Prefixes {
				t.providers.Insert(p.Masked(), l.Number)
			}
		}
	})
	return &ix.prefixes
}

// lookup gives the smallest range in force that holds an address, or nil.
func (ix *index) lookup(a netip.Addr) *model.Range {
	n, _ := ix.trees().ranges.Lookup(a.Unmap())
	return ix.ranges[n]
}

// listed says that a published list holds a part of a prefix.
func (ix *index) listed(p netip.Prefix) bool { return ix.trees().providers.OverlapsPrefix(p.Masked()) }

// listOf gives the published list that holds all of a range outside the enterprise. 0: none. Its flows carry the number of the
// range, and are in the list too. A list that holds only a part of a range cannot be seen from that number.
func (ix *index) listOf(r *model.Range) uint32 {
	if !r.Scope.Outside() {
		return 0
	}
	n, _ := ix.trees().providers.LookupPrefix(r.Prefix.Masked())
	return n
}

// factsOf says what an address is by the settings in force, and which published list holds it. nil: none.
func (ix *index) factsOf(a netip.Addr) (model.Facts, *model.Provider) {
	f := model.Facts{Range: model.RangeInternet, Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassInternet}
	switch n, _ := ix.trees().ranges.Lookup(a.Unmap()); n {
	case 0: // in no range
	case model.RangeUnassigned:
		return model.Facts{Range: n, Site: model.SiteUnknown, Scope: model.ScopePrivate, Class: model.ClassInternal}, nil
	case model.RangeNone:
		return model.Facts{Range: n, Site: model.SiteNone, Scope: model.ScopeNone, Class: model.ClassInternal}, nil
	default:
		r := ix.ranges[n]
		f = model.Facts{Range: n, Site: r.Site, Scope: r.Scope, Class: r.Class}
	}
	if !f.Scope.Outside() {
		return f, nil // a list never says that an enterprise address is on the Internet
	}
	n, held := ix.trees().providers.Lookup(a.Unmap())
	if held && f.Range < model.FirstNumber {
		f.Range = n
	}
	return f, ix.providers[n]
}

// enterprise says what the collector says of an address that arrives now.
func (ix *index) enterprise(a netip.Addr) bool {
	f, _ := ix.factsOf(a)
	return f.Scope.Enterprise()
}

// enterpriseSince is the moment, in ms, from which an address of the enterprise surely was one on arrival: host_5m has
// nothing of it from before. 0: always. The settings do not say what a range was before it ended.
func (ix *index) enterpriseSince(a netip.Addr) int64 {
	private := slices.ContainsFunc(privateSpace, func(p netip.Prefix) bool { return p.Contains(a) })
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
			return private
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
			r != nil && slices.ContainsFunc(m.Prefixes, func(x netip.Prefix) bool { return holds(x.Masked(), r.Prefix) }) ||
			slices.ContainsFunc(m.Groups, func(id uint32) bool { return ix.memberOf(ix.groups[id], f, depth+1) })
	}
	return (g.Rest || any(&g.Includes)) && !any(&g.Excludes)
}
