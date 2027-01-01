package counting

import (
	"maps"
	"net/netip"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// Here stands the rule of the counting from before a site could have several gateways and an interface could name sites, word for word but for its
// names. TestNothingChangesWithoutTheNewSettings holds the rule of now against it.

func first(gateways []uint32) uint32 {
	if len(gateways) == 0 {
		return 0
	}
	return gateways[0]
}

// Rules are the interfaces of one version of the settings, made ready for fast lookup. They never change, so every
// worker may use them at once.
type olderRules struct {
	routers map[uint32]*olderRouter
	sites   map[uint32]*olderSite
}

type olderSite struct {
	kind   model.SiteKind
	behind uint32   // the site whose firewall it lies behind. 0: none
	others []uint32 // those that lie behind its own firewall
}

type olderRouter struct {
	site       uint32
	retired    bool
	interfaces map[uint32][]period      // by index
	entries    []*model.Interface       // where traffic enters the network, also those without an index
	peers      map[netip.Addr]olderLink // addresses of the other accepted routers of the site
}

// olderLink says what kinds of interface have an address.
type olderLink uint8

const (
	olderEntry olderLink = 1 << iota // hosts or cloud: that router counts what arrives there
	olderOther
)

// New makes the rules for the routers of some settings.
func newOlder(s *model.Settings) *olderRules {
	c := &olderRules{routers: make(map[uint32]*olderRouter, len(s.Routers)), sites: make(map[uint32]*olderSite, len(s.Sites))}
	for _, x := range s.Sites {
		c.sites[x.ID] = &olderSite{kind: x.Kind, behind: first(x.Gateways)}
	}
	for _, x := range s.Sites {
		if gateway := c.sites[first(x.Gateways)]; gateway != nil {
			gateway.others = append(gateway.others, x.ID)
		}
	}
	bySite := map[uint32][]*olderRouter{}
	for _, r := range s.Routers {
		own := &olderRouter{site: r.Site, retired: r.Retired, interfaces: map[uint32][]period{}, peers: map[netip.Addr]olderLink{}}
		c.routers[r.ID] = own
		bySite[r.Site] = append(bySite[r.Site], own)
	}
	for i := range s.Interfaces {
		x := &s.Interfaces[i]
		own := c.routers[x.Router]
		if own == nil {
			continue // of a router that is gone
		}
		own.addIndexes(x)
		if x.Role.Entry() {
			own.entries = append(own.entries, x)
		}
		if own.retired {
			continue // it forwards nothing, so it counts nothing
		}
		for _, peer := range bySite[own.site] {
			if peer != own {
				peer.addPeer(x)
			}
		}
	}
	return c
}

func (r *olderRouter) addIndexes(x *model.Interface) {
	for _, p := range x.Indexes {
		r.interfaces[p.Index] = append(r.interfaces[p.Index], periodOf(p, x))
	}
}

func (r *olderRouter) addPeer(x *model.Interface) {
	kind := olderOther
	if Meets(x.Role) {
		kind = olderEntry
	}
	for _, a := range x.Addresses {
		r.peers[model.PlainAddress(a)] |= kind
	}
}

// Interface gives the interface that an index of a router meant at a time, in ms. nil: the settings do not have it.
func (c *olderRules) Interface(routerID, index uint32, at int64) *model.Interface {
	r := c.routers[routerID]
	if r == nil {
		return nil
	}
	for _, p := range r.interfaces[index] {
		if p.holds(at) {
			return p.is
		}
	}
	return nil
}

// Input gives the interface that a record arrived on, and its role. The time is that at which the router sent it.
func (c *olderRules) Input(r *model.Record) (*model.Interface, model.Role) {
	if r.InIf == 0 {
		return nil, model.RoleUnused // the router itself
	}
	if in := c.Interface(r.Router, r.InIf, r.Sent()); in != nil {
		return in, in.Role
	}
	return nil, model.RoleNotSet
}

// Mark says how a record counts. in and role are what Input says of it, and src is what flo knows of its source. It follows from the record and
// the settings alone, so a rebuild gives the same mark as a new record gets.
func (c *olderRules) Mark(r *model.Record, in *model.Interface, role model.Role, src model.Facts) model.Mark {
	switch {
	case r.Leaving != in.Leaving() || r.Impossible():
		return model.Extra // a router can make a record of a packet as it arrives and one as it leaves. One of the two counts (D-66)
	case r.Leaving && r.Dst.IsMulticast():
		return model.Extra // it can leave by several interfaces, with a record for each
	case role == model.RoleOutside:
		return model.Outside
	}
	// What a site behind a firewall sends enters where it arrives from that firewall, and nowhere else (D-64): not on hosts, whichever router
	// has them, or a router in the DMZ would count the same packet too. The peer router rule says nothing of it: the peer counts on hosts and
	// cloud only.
	enters := role == model.RoleFirewall && c.Enters(r.Router, src)
	if from := c.sites[src.Site]; from != nil && from.behind != 0 {
		if enters {
			return model.Counted
		}
		return model.Kept
	}
	if (Meets(role) || enters) && !c.peerCounts(r) {
		return model.Counted
	}
	return model.Kept
}

// siteOf gives the site of a router. 0: the settings do not have it.
func (c *olderRules) siteOf(id uint32) uint32 {
	if r := c.routers[id]; r != nil {
		return r.site
	}
	return 0
}

// peerCounts is the peer router rule: the next hop is another accepted router of the site, on an interface where that
// router counts what arrives. So it, and not this one, counts the packet.
//
// A link-local address means something only on the olderLink that the record leaves by: the provider's router on the WAN can have the
// one that the peer has on the LAN. Any other address can be on two kinds of interface, too. Both ends of a olderLink have one
// kind, so the interface that the record leaves by decides then.
func (c *olderRules) peerCounts(r *model.Record) bool {
	own := c.routers[r.Router]
	if own == nil || !r.NextHop.IsValid() {
		return false
	}
	next := r.NextHop.Unmap()
	link := own.peers[next]
	if link == olderEntry && !next.IsLinkLocalUnicast() {
		return true
	}
	out := c.Interface(r.Router, r.OutIf, r.Sent())
	return link&olderEntry != 0 && out != nil && Meets(out.Role)
}

// Enters says whether what a source sends counts where it arrives from the firewall at a router: it is outside, or at a site that lies behind the
// firewall of the site of that router (D-64).
func (c *olderRules) Enters(router uint32, src model.Facts) bool {
	if from := c.sites[src.Site]; from != nil && from.behind != 0 {
		return c.siteOf(router) == from.behind
	}
	return src.Scope.Outside()
}

// Part gives what a router at a site counts in a minute, since 1970, for the coverage of the sites. It follows the same rules as Mark. An
// interface whose index nobody knows yet is there too: its records come without a role, and the coverage must say so. at is the site of the
// router in that minute, which can be another one than now.
func (c *olderRules) Part(id, at uint32, m int64) model.RouterPart {
	return c.part(id, at, func(x *model.Interface) bool {
		return len(x.Indexes) == 0 || slices.ContainsFunc(x.Indexes, func(i model.IndexPeriod) bool {
			p := periodOf(i, x)
			return p.holds(m*minute) || p.holds((m+1)*minute-1)
		})
	})
}

// part takes the interfaces that were there. The routers of a site behind a firewall count nothing of what it sends, and it is no data center
// that others send to, whatever its kind. The sites behind a firewall are those of the site that the router has now: Mark goes by that.
func (c *olderRules) part(id, at uint32, there func(*model.Interface) bool) model.RouterPart {
	own, place := c.routers[id], c.sites[at]
	if own == nil {
		return model.RouterPart{Site: at}
	}
	if place == nil {
		place = new(olderSite)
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
func olderCounters(s *model.Settings) map[uint32][]uint32 {
	c, out := newOlder(s), map[uint32][]uint32{}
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
