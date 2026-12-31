package query

import (
	"slices"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// covRows are the rows of coverage that a question reads.
type covRows struct {
	sites   [3]ends  // by model.Direction
	centers bool     // a data center or gateway is selected that does not lie behind a firewall itself
	routers []uint32 // of the views interface and outside. nil: the view is counted
}

// ends are the sites at both ends of the traffic. nil: no term names one, so it can be any.
type ends struct{ near, far []uint32 }

// covRows chooses the rows of coverage: those of the near sites and of the far ones, or of the routers.
func (qu *question) covRows() covRows {
	switch qu.view {
	case apitypes.QueryViewInterface:
		return covRows{routers: sorted(qu.chosen.routers)}
	case apitypes.QueryViewOutside:
		return covRows{routers: qu.outsideRouters(qu.sitesOf("near"))}
	}
	// The source is the near end of what goes out, and the far end of what comes in.
	r := covRows{sites: [3]ends{model.In: {qu.sitesOf("near", "dst"), qu.sitesOf("far", "src")}, model.Out: {qu.sitesOf("near", "src"), qu.sitesOf("far", "dst")}}}
	for _, id := range r.sites[model.In].near {
		r.centers = r.centers || slices.Contains(qu.ix.inlets, id)
	}
	return r
}

// senders gives the sites whose own traffic a direction is made of. nil: any site can have sent it.
func (r *covRows) senders(d model.Direction) []uint32 {
	if d == model.Out {
		return r.sites[d].near
	}
	return r.sites[d].far
}

// outsideRouters are those with an interface outside the firewall, at the near sites. A site without one whose
// addresses pass the firewall without NAT, such as the end of a tunnel, is seen at those of the others.
func (qu *question) outsideRouters(near []uint32) []uint32 {
	found := map[uint32]bool{}
	for i := range qu.ix.s.Interfaces {
		x := &qu.ix.s.Interfaces[i]
		r := qu.ix.routers[x.Router]
		if x.Role == model.RoleOutside && r != nil && !r.Retired && (near == nil || slices.Contains(near, r.Site)) {
			found[x.Router] = true
		}
	}
	if len(found) == 0 && slices.ContainsFunc(qu.ix.s.Ranges, func(r model.Range) bool {
		return r.Scope == model.ScopeRegisteredRaw && slices.Contains(near, r.Site)
	}) {
		return qu.outsideRouters(nil)
	}
	return sorted(found)
}

func sorted(set map[uint32]bool) []uint32 {
	out := make([]uint32, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// sitesOf gives the real sites that the terms name for an end, which has two names: near or far, and src or dst. nil: none
// is named. Terms narrow each other. Two terms
// without an end can name the two ends of the traffic: then both sites are near.
func (qu *question) sitesOf(names ...string) []uint32 {
	var sets []map[uint32]bool
	terms := []term{}
	if slices.Contains(names, "near") {
		terms = append(terms, qu.anchors()...)
	}
	for _, t := range qu.terms {
		if slices.Contains(names, t.end) && !t.not {
			terms = append(terms, t)
		}
	}
	for _, t := range terms {
		if set := qu.sitesNamed(t); len(set) > 0 {
			sets = append(sets, set)
		}
	}
	if len(sets) == 0 {
		return nil
	}
	common := sets[0]
	for _, set := range sets[1:] {
		both := map[uint32]bool{}
		for id := range set {
			if common[id] {
				both[id] = true
			}
		}
		if len(both) == 0 {
			for id := range common {
				both[id] = true
			}
			for id := range set {
				both[id] = true
			}
		}
		common = both
	}
	return sorted(common)
}

// sitesNamed gives the sites of a term: itself, those of a region, or those of the ranges of a host, a server, a label or
// an organization. For a reader, a range that he does not see names no site: it would tell that there is one.
func (qu *question) sitesNamed(t term) map[uint32]bool {
	ix, out := qu.ix, map[uint32]bool{}
	hidden := func(r *model.Range) bool { return r.Ended != nil || qu.reader && r.WatchOnly }
	add := func(id uint32) {
		if ix.sites[id] != nil {
			out[id] = true
		}
	}
	switch t.field {
	case "site":
		for _, id := range t.ids {
			add(id)
		}
	case "region", "site_kind":
		p := ix.siteOf(t.field)
		for i, to := range p.to {
			if slices.Contains(t.ids, to) {
				add(p.from[i])
			}
		}
	case "host", "address", "server":
		addrs, prefixes := t.addrs, t.prefixes
		for _, p := range t.pieces {
			if p.Range.IsSingleIP() {
				addrs = append(addrs, p.Range.Addr())
			} else {
				prefixes = append(prefixes, p.Range)
			}
		}
		for _, a := range addrs {
			f, _ := ix.factsOf(a)
			add(f.Site)
		}
		for i := range ix.s.Ranges {
			r := &ix.s.Ranges[i]
			if slices.ContainsFunc(prefixes, r.Prefix.Overlaps) && !hidden(r) {
				add(r.Site)
			}
		}
	case "label", "organization", "range":
		ids := t.ids
		if t.field == "organization" {
			for _, id := range t.ids {
				ids = append(ids, ix.family(id)...)
			}
		}
		for i := range ix.s.Ranges {
			r := &ix.s.Ranges[i]
			if hidden(r) {
				continue
			}
			if t.field == "label" && r.Label != 0 && slices.Contains(ids, r.Label) ||
				t.field == "organization" && r.Organization != 0 && slices.Contains(ids, r.Organization) ||
				t.field == "range" && ix.named(ids, r.Prefix) {
				add(r.Site)
			}
		}
	}
	return out
}

// doubles notes the sites where flo cannot tell whether two routers count the same packet: two of them face hosts, and
// an interface has no address in the settings.
func (qu *question) doubles(r covRows) []string {
	if r.routers != nil {
		return nil
	}
	facing := map[uint32]map[uint32]bool{} // site to its routers
	blind := map[uint32]bool{}
	for i := range qu.ix.s.Interfaces {
		x := &qu.ix.s.Interfaces[i]
		router := qu.ix.routers[x.Router]
		if (x.Role != model.RoleHosts && x.Role != model.RoleCloud) || router == nil || router.Retired {
			continue
		}
		if facing[router.Site] == nil {
			facing[router.Site] = map[uint32]bool{}
		}
		facing[router.Site][router.ID] = true
		blind[router.Site] = blind[router.Site] || len(x.Addresses) == 0
	}
	near := r.sites[model.Out].near
	var names []string
	for i := range qu.ix.s.Sites {
		s := &qu.ix.s.Sites[i]
		if len(facing[s.ID]) > 1 && blind[s.ID] && (near == nil || slices.Contains(near, s.ID)) {
			names = append(names, s.Code)
		}
	}
	if len(names) == 0 {
		return nil
	}
	return []string{"Two routers face the hosts of " + format.Some(names, few) + ", and flo does not know the addresses of all their interfaces. Traffic between them can count twice."}
}

// few is how many things of one kind a note names.
const few = 3
