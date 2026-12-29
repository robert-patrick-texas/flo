package counting

import (
	"maps"
	"slices"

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
func (c *Rules) part(id, at uint32, there func(*model.Interface) bool) model.RouterPart {
	own, place := c.routers[id], c.sites[at]
	if own == nil {
		return model.RouterPart{Site: at}
	}
	if place == nil {
		place = new(site)
	}
	counts, firewall := false, false
	for _, x := range own.entries {
		if there(x) {
			counts, firewall = true, firewall || x.Role == model.RoleFirewall
		}
	}
	kind := place.kind
	if place.behind != 0 {
		kind = model.FieldSite
	}
	p := model.PartOf(at, kind, counts, firewall)
	p.Out = p.Out && place.behind == 0
	if now := c.sites[own.site]; firewall && now != nil {
		p.Behind = now.others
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

// OnlyFrom says what the rule of a site behind a firewall means for it. site is its code, or "It".
func OnlyFrom(site, gateway string) string {
	return site + " lies behind the firewall of " + gateway + ", so it counts only as it arrives from there. If it reaches your routers another way, take the firewall away from the site."
}
