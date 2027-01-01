package api

import (
	"fmt"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/counting"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// lostWhy says why nobody counted what a site sent.
type lostWhy int

const (
	otherGateway lostWhy = iota + 1 // it came from a firewall that is none of its own
	noGateway                       // it came from a firewall, and the site says nothing of one
	neverBack                       // it went to a public address, and that firewall never turned it back
	notNamed                        // the interface counts only other sites
	around                          // it lies behind a firewall, and came another way
	handedOn                        // the next router should count it
	atHome                          // its own routers did not say so
	noRange                         // it is outside by its address, and came in where only some sites count
)

// nowhere puts what nobody counted together by the interface where it could count. What a site without any router sends is no fault of these routers: the
// coverage says it.
func (f *finder) nowhere() (out []*miscount) {
	type key struct {
		at   seat
		why  lostWhy
		site uint32
	}
	by := map[key]*miscount{}
	for _, g := range f.lost {
		at, why := f.place(g)
		if why == 0 {
			continue
		}
		k := key{at: at, why: why}
		if why == otherGateway || why == noGateway || why == around {
			k.site = g.Site // each site has gateways of its own
		}
		x := by[k]
		if x == nil {
			x = &miscount{kind: "nowhere", at: at, site: k.site, why: why, from: map[uint32]amount{}}
			by[k], out = x, append(out, x)
		}
		x.add(g.Site, g.amount())
	}
	return out
}

// place finds the interface where a conversation could have counted, and why it did not. 0: that is no finding.
func (f *finder) place(g *onceGroup) (seat, lostWhy) {
	first := func(roles ...model.Role) (seat, *model.Interface) {
		for _, role := range roles {
			for _, x := range g.Kept {
				if port := f.interfaceOf(x); port != nil && port.Role == role {
					return x, port
				}
			}
		}
		return 0, nil
	}
	site := f.ours(g.Site)
	if site == nil {
		if at, port := first(model.RoleHosts, model.RoleCloud); g.Site == model.SiteOutside && port != nil && len(port.Only) > 0 && !f.cameByWAN(g) {
			return at, noRange
		}
		return 0, 0
	}
	if at, port := first(model.RoleFirewall); port != nil {
		switch {
		case site.Walled() && !slices.Contains(site.Gateways, f.siteOf(at)):
			return at, otherGateway
		case site.Walled() && g.Public:
			return at, neverBack
		case !site.Walled() && (len(f.counters[g.Site]) == 0 || f.whole[g.Site] && !f.cameByWAN(g) && !g.Back):
			return at, noGateway
		case site.Walled() || !f.cameByWAN(g):
			return 0, 0 // the settings changed in this hour, its own routers did not report all, or the firewall turned it back
		}
	}
	if at, port := first(model.RoleHosts, model.RoleCloud); port != nil {
		switch {
		case site.Walled():
			return at, around
		case counting.Takes(port, g.Site):
			return at, handedOn
		case !f.cameByWAN(g):
			return at, notNamed
		}
	}
	if at, port := first(model.RoleWAN, model.RoleTunnel, model.RoleRouter); port != nil && !site.Walled() && len(f.counters[g.Site]) > 0 && f.whole[g.Site] {
		return at, atHome
	}
	return 0, 0
}

// cameByWAN says that a conversation came to the interface from far away: a router on the way, and not the one of its destination, had it from the WAN.
func (f *finder) cameByWAN(g *onceGroup) bool {
	return slices.ContainsFunc(g.Kept, func(x seat) bool {
		port := f.interfaceOf(x)
		return port != nil && (port.Role == model.RoleWAN || port.Role == model.RoleTunnel) && f.siteOf(x) != g.Far
	})
}

// canMend says that one more gateway for its site mends a miscount. A first one takes away what counts of the site elsewhere: so where something does, flo
// proposes none.
func (f *finder) canMend(x *miscount, gateway uint32) bool {
	at := f.sites[gateway]
	return at != nil && !at.Walled() && (x.why == otherGateway || x.why == noGateway && !f.elsewhere(x.site))
}

// elsewhere says that something of a site without a gateway counts, or that it has routers that would count it.
func (f *finder) elsewhere(site uint32) bool { return f.counts[site] || len(f.counters[site]) > 0 }

func (f *finder) sayNowhere(y *apitypes.CountedOnceFinding, x *miscount, port *model.Interface, names []string, ref func(string, uint32) apitypes.Ref) {
	y.Text = fmt.Sprintf("About %s from %s count nowhere.", format.Amount(y.Bytes*8/3600, apitypes.MeasureBitsPerSecond), format.Some(names, 3))
	here := y.Site.Name
	switch x.why {
	case otherGateway, noGateway:
		switch {
		case x.mend != nil:
			y.Mend = mendOf("behind_ids", x.mend, ref)
			y.Mend.Site = ref("site", x.site)
			y.Next = fmt.Sprintf("%s comes in at the firewall of %s. Let it lie behind the firewall of %s.", names[0], here, format.Some(namesOf(y.Mend.Sites), mostBehind))
		case x.why == noGateway && f.elsewhere(x.site):
			y.Next = fmt.Sprintf("It comes in at the firewall of %s, but %s counts elsewhere too. Give what comes in there a site of its own. Or, if all of %[2]s comes in there, let it lie behind that firewall.", here, names[0])
		default:
			y.Next = "It comes in at the firewall of " + here + ", which is none of those of " + names[0] + ". Give what comes in there a site of its own."
		}
	case neverBack:
		y.Next = "It goes to a public address, and never came back from the firewall there. Give the public addresses of a DMZ the site of the DMZ."
	case notNamed:
		if x.mend == nil {
			y.Next = "This interface counts only some sites, and these are not among them. It has too many for one more."
			return
		}
		y.Mend = mendOf("only_sites", x.mend, ref)
		y.Next = fmt.Sprintf("This interface counts only some sites. Let it count sources at %s too.", format.Some(names, 5))
	case around:
		var gateways []string
		for _, id := range f.sites[x.site].Gateways {
			gateways = append(gateways, ref("site", id).Name)
		}
		y.Next = counting.OnlyFrom(names[0], gateways...)
	case noRange:
		y.Next = "This interface counts only some sites, and no firewall counted it. Are these public addresses yours? Give them a range. Else look at the monitor of the firewall."
	case handedOn:
		y.Next = "This router hands it on to another one that should count it, and that one did not say so. Look at the monitor there."
	case atHome:
		y.Next = fmt.Sprintf("The routers of %s did not say where it entered. Each interface toward hosts needs a monitor and the role Users and servers (hosts).", format.Some(names, 5))
	}
}
