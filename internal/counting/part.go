package counting

import (
	"maps"
	"slices"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/model"
)

const minute = 60_000 // ms

// Part gives what a router at a site counts in a minute, since 1970, for the coverage of the sites. It follows the same rules as Mark. An
// interface whose index nobody knows yet is there too: its records come without a role, and the coverage must say so. at is the site of the
// router in that minute, which can be another one than now.
func (c *Rules) Part(id, at uint32, m int64) model.RouterPart {
	return c.part(id, at, func(x *model.Interface) bool {
		return len(x.Indexes) == 0 || slices.ContainsFunc(x.Indexes, func(i model.IndexPeriod) bool {
			p := periodOf(i, x)
			return p.holds(m*minute) || p.holds((m+1)*minute-1)
		})
	})
}

// part takes the interfaces that were there. The routers of a site behind a firewall count nothing of what it sends, and it is no data center
// that others send to, whatever its kind. The sites behind a firewall are those of the site that the router has now: Mark goes by that.
//
// What a site sends is complete only when every router reports where it can enter: those of all its gateways, and each one with an interface
// that names it (D-85, D-86). So such a router is one of theirs too.
func (c *Rules) part(id, at uint32, there func(*model.Interface) bool) model.RouterPart {
	own, place := c.routers[id], c.sites[at]
	if own == nil {
		return model.RouterPart{Site: at}
	}
	if place == nil {
		place = new(site)
	}
	counts, firewall, any := false, false, false // any: it counts what every source sends, and so what its own site does
	var named []uint32
	for _, x := range own.entries {
		if !there(x) {
			continue
		}
		counts, firewall = true, firewall || x.Role == model.RoleFirewall
		if Meets(x.Role) && len(x.Only) > 0 {
			named = append(named, x.Only...)
		} else {
			any = true
		}
	}
	kind := place.kind
	if place.walled() {
		kind = model.FieldSite
	}
	p := model.PartOf(at, kind, counts, firewall)
	p.Out = p.Out && !place.walled() && (any || slices.Contains(named, at))
	if now := c.sites[own.site]; firewall && now != nil {
		p.Behind = now.others
	}
	return c.withNamed(p, named)
}

// withNamed adds the sites that the interfaces of a router name. One behind a firewall counts only as it comes from there.
func (c *Rules) withNamed(p model.RouterPart, named []uint32) model.RouterPart {
	slices.Sort(named)
	for _, id := range slices.Compact(named) {
		if x := c.sites[id]; x != nil && !x.walled() && id != p.Site {
			p.Behind = append(slices.Clip(p.Behind), id)
		}
	}
	return p
}

// Counters gives for each site the routers that count what it sends, or what it gets by a line of its own, by the roles of now.
func Counters(s *model.Settings) map[uint32][]uint32 {
	c, out := New(s), map[uint32][]uint32{}
	for _, id := range slices.Sorted(maps.Keys(c.routers)) {
		r := c.routers[id]
		if r.retired {
			continue
		}
		p := c.part(id, r.site, func(*model.Interface) bool { return true })
		if p.Out || p.Line {
			out[r.site] = append(out[r.site], id)
		}
		for _, site := range p.Behind {
			out[site] = append(out[site], id)
		}
	}
	return out
}

// OnlyFrom says what the rule of a site behind a firewall means for it. site is its code, or "It", and gateways are the codes of those sites.
func OnlyFrom(site string, gateways ...string) string {
	return site + " lies behind the firewall of " + strings.Join(gateways, " or ") + ", so it counts only as it arrives from there. If it reaches your routers another way, take the firewall away from the site."
}
