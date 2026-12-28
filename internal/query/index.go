package query

import (
	"net/netip"
	"slices"
	"strconv"
	"sync"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

// index has the lookups that a question needs of one version of the settings. Nobody changes it after newIndex.
type index struct {
	s *model.Settings

	sites      map[uint32]*model.Site
	regions    map[uint32]*model.Region
	routers    map[uint32]*model.Router
	interfaces map[uint32]*model.Interface
	circuits   map[uint32]*model.Circuit
	orgs       map[uint32]*model.Organization
	labels     map[uint32]*model.Label
	ranges     map[uint32]*model.Range
	providers  map[uint32]*model.Provider
	groups     map[uint32]*model.Group
	categories map[uint32]*model.Category
	tags       map[uint32]*model.Tag
	rules      map[uint32]ruleOf

	circuitOf map[uint32]*model.Circuit // by interface
	centers   []uint32                  // data centers and gateways
	counters  map[uint32][]uint32       // by site: the routers that count what it sends
	carriers  []string                  // each one once; a carrier's number is its place, from 1
	entries   []entry

	once      sync.Once
	addresses *ranges.Table // table gives it
}

// ruleOf is a rule with the category or the tag that it belongs to.
type ruleOf struct {
	rule *model.Rule
	name string
}

// pairs lead from one number to another one, such as from a range to its label. What is not in it leads to 0.
type pairs struct{ from, to []uint32 }

func (p *pairs) add(from, to uint32) {
	if to != 0 {
		p.from, p.to = append(p.from, from), append(p.to, to)
	}
}

func byID[T any](list []T, id func(*T) uint32) map[uint32]*T {
	m := make(map[uint32]*T, len(list))
	for i := range list {
		m[id(&list[i])] = &list[i]
	}
	return m
}

func newIndex(s *model.Settings) *index {
	ix := &index{s: s,
		sites:      byID(s.Sites, func(x *model.Site) uint32 { return x.ID }),
		regions:    byID(s.Regions, func(x *model.Region) uint32 { return x.ID }),
		routers:    byID(s.Routers, func(x *model.Router) uint32 { return x.ID }),
		interfaces: byID(s.Interfaces, func(x *model.Interface) uint32 { return x.ID }),
		circuits:   byID(s.Circuits, func(x *model.Circuit) uint32 { return x.ID }),
		orgs:       byID(s.Organizations, func(x *model.Organization) uint32 { return x.ID }),
		labels:     byID(s.Labels, func(x *model.Label) uint32 { return x.ID }),
		ranges:     byID(s.Ranges, func(x *model.Range) uint32 { return x.Number }),
		providers:  byID(s.Providers, func(x *model.Provider) uint32 { return x.Number }),
		groups:     byID(s.Groups, func(x *model.Group) uint32 { return x.ID }),
		categories: byID(s.Categories, func(x *model.Category) uint32 { return uint32(x.ID) }),
		tags:       byID(s.Tags, func(x *model.Tag) uint32 { return x.ID }),
		rules:      map[uint32]ruleOf{},
		circuitOf:  map[uint32]*model.Circuit{},
	}
	for i := range s.Sites {
		if s.Sites[i].Kind != model.FieldSite {
			ix.centers = append(ix.centers, s.Sites[i].ID)
		}
	}
	seen := map[string]bool{}
	for i := range s.Circuits {
		c := &s.Circuits[i]
		if ix.circuitOf[c.Interface] == nil {
			ix.circuitOf[c.Interface] = c
		}
		if c.Carrier != "" && !seen[c.Carrier] {
			seen[c.Carrier] = true
			ix.carriers = append(ix.carriers, c.Carrier)
		}
	}
	for i := range s.Categories {
		for j := range s.Categories[i].Rules {
			ix.rules[s.Categories[i].Rules[j].Number] = ruleOf{&s.Categories[i].Rules[j], s.Categories[i].Name}
		}
	}
	ix.entries = entriesOf(s)
	ix.counters = countersOf(s)
	return ix
}

// countersOf gives the routers that count what each site sends: its own, and for a site behind the firewall of another one those there
// that face it, as long as none of its own has hosts on its far side. It is the rule of package counting, by the roles of now.
func countersOf(s *model.Settings) map[uint32][]uint32 {
	entry, wall, at := map[uint32]bool{}, map[uint32]bool{}, map[uint32]uint32{}
	for i := range s.Routers {
		if r := &s.Routers[i]; !r.Retired {
			at[r.ID] = r.Site
		}
	}
	hosts := map[uint32]bool{} // by site
	for i := range s.Interfaces {
		x := &s.Interfaces[i]
		entry[x.Router] = entry[x.Router] || x.Role.Entry()
		wall[x.Router] = wall[x.Router] || x.Role == model.RoleFirewall
		if x.Role == model.RoleHosts || x.Role == model.RoleCloud {
			hosts[at[x.Router]] = true
		}
	}
	out, walls := map[uint32][]uint32{}, map[uint32][]uint32{}
	for i := range s.Routers {
		id := s.Routers[i].ID
		if site, there := at[id]; there && entry[id] {
			out[site] = append(out[site], id)
			if wall[id] {
				walls[site] = append(walls[site], id)
			}
		}
	}
	for i := range s.Sites {
		if x := &s.Sites[i]; x.Behind != 0 && !hosts[x.ID] {
			out[x.ID] = append(out[x.ID], walls[x.Behind]...)
		}
	}
	return out
}

// siteOf leads from a site to its region or its kind.
func (ix *index) siteOf(what string) pairs {
	var p pairs
	for i := range ix.s.Sites {
		s := &ix.s.Sites[i]
		if what == "region" {
			p.add(s.ID, s.Region)
		} else {
			p.add(s.ID, uint32(s.Kind))
		}
	}
	if what == "site_kind" {
		p.add(model.SiteOutside, kindOutside)
		p.add(model.SiteNone, kindNone)
	}
	return p
}

// rangeOf leads from a range number to its label, organization or provider.
func (ix *index) rangeOf(what string) pairs {
	var p pairs
	switch what {
	case "provider":
		for i := range ix.s.Providers {
			p.add(ix.s.Providers[i].Number, ix.s.Providers[i].Number)
		}
		for i := range ix.s.Ranges {
			if r := &ix.s.Ranges[i]; ix.listOf(r) != 0 {
				p.add(r.Number, ix.listOf(r))
			}
		}
	case "label":
		for i := range ix.s.Ranges {
			p.add(ix.s.Ranges[i].Number, ix.s.Ranges[i].Label)
		}
	case "organization":
		for i := range ix.s.Ranges {
			p.add(ix.s.Ranges[i].Number, ix.s.Ranges[i].Organization)
		}
	}
	return p
}

// interfaceOf leads from an interface to its role, circuit or carrier, and routerSites from a router to its site.
func (ix *index) interfaceOf(what string) pairs {
	var p pairs
	for i := range ix.s.Interfaces {
		x := &ix.s.Interfaces[i]
		c := ix.circuitOf[x.ID]
		switch {
		case what == "role":
			p.add(x.ID, uint32(x.Role))
		case c != nil && what == "circuit":
			p.add(x.ID, c.ID)
		case c != nil && what == "carrier":
			p.add(x.ID, ix.carrier(c.Carrier))
		}
	}
	return p
}

func (ix *index) carrier(name string) uint32 {
	for i, c := range ix.carriers {
		if c == name {
			return uint32(i + 1)
		}
	}
	return 0
}

func (ix *index) routerSites() pairs {
	var p pairs
	for i := range ix.s.Routers {
		p.add(ix.s.Routers[i].ID, ix.s.Routers[i].Site)
	}
	return p
}

// inside gives the numbers of all ranges in a prefix, itself and ended ones too.
func (ix *index) inside(prefix netip.Prefix) []uint32 {
	var out []uint32
	for i := range ix.s.Ranges {
		if r := &ix.s.Ranges[i]; ranges.Holds(prefix, r.Prefix) {
			out = append(out, r.Number)
		}
	}
	return out
}

// family gives an organization and all below it.
func (ix *index) family(id uint32) []uint32 {
	out := []uint32{id}
	for i := 0; i < len(out) && len(out) <= len(ix.s.Organizations); i++ {
		for j := range ix.s.Organizations {
			if o := &ix.s.Organizations[j]; o.Parent == out[i] && o.ID != id {
				out = append(out, o.ID)
			}
		}
	}
	return out
}

// countingRouters gives the routers that count what some sites send. nil: of all sites.
func (ix *index) countingRouters(sites map[uint32]bool) []uint32 {
	var out []uint32
	for site, routers := range ix.counters {
		if sites == nil || sites[site] {
			out = append(out, routers...)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func itoa[T ~int | ~int64 | ~uint32 | ~uint16 | ~uint8 | ~uint64](n T) string {
	return strconv.FormatInt(int64(n), 10)
}
