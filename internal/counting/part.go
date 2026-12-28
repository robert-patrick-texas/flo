package counting

import "github.com/robert-patrick-texas/flo/internal/model"

const minute = 60_000 // ms

// Part gives what a router at a site counts in a minute, since 1970, for the coverage of the sites. It follows the same rules as Mark. An
// interface whose index nobody knows yet is there too: its records come without a role, and the coverage must say so. at is the site of the
// router in that minute, which can be another one than now.
func (c *Rules) Part(id, at uint32, m int64) model.RouterPart {
	own, place := c.routers[id], c.sites[at]
	if own == nil {
		return model.RouterPart{Site: at}
	}
	if place == nil {
		place = new(site)
	}
	counts, firewall := false, false
	for _, x := range own.entries {
		if len(x.Indexes) == 0 || touches(periods(x), m) {
			counts, firewall = true, firewall || x.Role == model.RoleFirewall
		}
	}
	p := model.PartOf(at, place.kind, counts, firewall)
	if !firewall {
		return p
	}
	for _, id := range place.others {
		if !touches(c.sites[id].entry, m) {
			p.Behind = append(p.Behind, id)
		}
	}
	return p
}

// touches says that a period holds the first or the last moment of a minute.
func touches(all []period, m int64) bool {
	for _, p := range all {
		if p.holds(m*minute) || p.holds((m+1)*minute-1) {
			return true
		}
	}
	return false
}
