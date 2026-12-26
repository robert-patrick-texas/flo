package query

import (
	"slices"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// covRows chooses the rows of coverage: those of the near sites and of the far ones, or of the routers.
func (qu *question) covRows() covRows {
	near, far := qu.sitesOf("near"), qu.sitesOf("far")
	switch {
	case qu.view == apitypes.QueryViewInterface:
		return covRows{routers: sorted(qu.chosen.routers)}
	case qu.view == apitypes.QueryViewOutside:
		return covRows{routers: qu.outsideRouters(near)}
	}
	r := covRows{near: near, far: far}
	for _, id := range near {
		r.centers = r.centers || slices.Contains(qu.ix.centers, id)
	}
	return r
}

// outsideRouters are those with an interface outside the firewall, at the near sites.
func (qu *question) outsideRouters(near []uint32) []uint32 {
	found := map[uint32]bool{}
	for i := range qu.ix.s.Interfaces {
		x := &qu.ix.s.Interfaces[i]
		r := qu.ix.routers[x.Router]
		if x.Role == model.RoleOutside && r != nil && !r.Retired && (near == nil || slices.Contains(near, r.Site)) {
			found[x.Router] = true
		}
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

// sitesOf gives the real sites that the terms name for an end. nil: none is named. Terms narrow each other. Two terms
// without an end can name the two ends of the traffic: then both sites are near.
func (qu *question) sitesOf(end string) []uint32 {
	var sets []map[uint32]bool
	terms := []term{}
	if end == "near" {
		terms = append(terms, qu.anchors()...)
	}
	for _, t := range qu.terms {
		if t.end == end && !t.not {
			terms = append(terms, t)
		}
	}
	for _, t := range terms {
		if set := qu.ix.sitesNamed(t); len(set) > 0 {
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

// sitesNamed gives the sites of a term: itself, those of a region, or those of the ranges of a host, a label or an
// organization.
func (ix *index) sitesNamed(t term) map[uint32]bool {
	out := map[uint32]bool{}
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
	case "host":
		for _, a := range t.addrs {
			if r := ix.lookup(a); r != nil {
				add(r.Site)
			}
		}
	case "address":
		for i := range ix.s.Ranges {
			r := &ix.s.Ranges[i]
			if slices.ContainsFunc(t.prefixes, r.Prefix.Overlaps) && r.Ended == nil {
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
			if r.Ended != nil {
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
	var names []string
	for i := range qu.ix.s.Sites {
		s := &qu.ix.s.Sites[i]
		if len(facing[s.ID]) > 1 && blind[s.ID] && (r.near == nil || slices.Contains(r.near, s.ID)) {
			names = append(names, s.Code)
		}
	}
	if len(names) == 0 {
		return nil
	}
	return []string{"Two routers face the hosts of " + some(names) + ", and flo does not know the addresses of all their interfaces. Traffic between them can count twice."}
}

// some names the first three of a list, and says how many more there are.
func some(names []string) string {
	const few = 3
	out := ""
	for i, n := range names[:min(len(names), few)] {
		if i > 0 {
			out += ", "
		}
		out += n
	}
	if len(names) > few {
		out += " and " + itoa(len(names)-few) + " more"
	}
	return out
}
