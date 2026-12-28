// Package counting decides from one record alone whether it counts: each packet once, where it enters the
// monitored network (D-04). docs/design/counting.md has the rule, and contract/flows.md shows it at work.
package counting

import (
	"math"
	"net/netip"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// Rules are the interfaces of one version of the settings, made ready for fast lookup. They never change, so every
// worker may use them at once.
type Rules struct {
	routers map[uint32]*router
	sites   map[uint32]*site
}

type site struct {
	kind   model.SiteKind
	behind uint32   // the site whose firewall it lies behind. 0: none
	others []uint32 // those that lie behind its own firewall
	entry  []period // when its own accepted routers count what arrives, whatever its source
}

type router struct {
	site       uint32
	retired    bool
	interfaces map[uint32][]period // by index
	entries    []*model.Interface  // where traffic enters the network, also those without an index
	peers      map[netip.Addr]link // addresses of the other accepted routers of the site
}

// period is the time in which an index meant one interface, in ms. to is not part of it.
type period struct {
	from, to int64
	is       *model.Interface
}

// link says what kinds of interface have an address.
type link uint8

const (
	entryLink link = 1 << iota // hosts or cloud: that router counts what arrives there
	otherLink
)

// New makes the rules for the routers of some settings.
func New(s *model.Settings) *Rules {
	c := &Rules{routers: make(map[uint32]*router, len(s.Routers)), sites: make(map[uint32]*site, len(s.Sites))}
	for _, x := range s.Sites {
		c.sites[x.ID] = &site{kind: x.Kind, behind: x.Behind}
	}
	for _, x := range s.Sites {
		if gateway := c.sites[x.Behind]; gateway != nil {
			gateway.others = append(gateway.others, x.ID)
		}
	}
	bySite := map[uint32][]*router{}
	for _, r := range s.Routers {
		own := &router{site: r.Site, retired: r.Retired, interfaces: map[uint32][]period{}, peers: map[netip.Addr]link{}}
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
		if at := c.sites[own.site]; at != nil && meets(x.Role) {
			at.entry = append(at.entry, periods(x)...)
		}
		for _, peer := range bySite[own.site] {
			if peer != own {
				peer.addPeer(x)
			}
		}
	}
	return c
}

func (r *router) addIndexes(x *model.Interface) {
	for i, p := range periods(x) {
		index := x.Indexes[i].Index
		r.interfaces[index] = append(r.interfaces[index], p)
	}
}

func periods(x *model.Interface) (out []period) {
	for _, p := range x.Indexes {
		to := int64(math.MaxInt64)
		if p.To != nil {
			to = p.To.UnixMilli()
		}
		out = append(out, period{p.From.UnixMilli(), to, x})
	}
	return out
}

func (p period) holds(at int64) bool { return at >= p.from && at < p.to }

func (r *router) addPeer(x *model.Interface) {
	kind := otherLink
	if meets(x.Role) {
		kind = entryLink
	}
	for _, a := range x.Addresses {
		r.peers[model.PlainAddress(a)] |= kind
	}
}

// meets says that a router counts what arrives on such an interface, whatever its source.
func meets(r model.Role) bool { return r == model.RoleHosts || r == model.RoleCloud }

// Interface gives the interface that an index of a router meant at a time, in ms. nil: the settings do not have it.
func (c *Rules) Interface(routerID, index uint32, at int64) *model.Interface {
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
func (c *Rules) Input(r *model.Record) (*model.Interface, model.Role) {
	if r.InIf == 0 {
		return nil, model.RoleUnused // the router itself
	}
	if in := c.Interface(r.Router, r.InIf, r.Sent()); in != nil {
		return in, in.Role
	}
	return nil, model.RoleNotSet
}

// Mark says how a record counts. role is that of its input interface, and src what flo knows of its source.
func (c *Rules) Mark(r *model.Record, role model.Role, src model.Facts) model.Mark {
	switch {
	case r.Leaving || r.Impossible():
		return model.Extra
	case role == model.RoleOutside:
		return model.Outside
	case (meets(role) || role == model.RoleFirewall && (src.Scope.Outside() || c.entersFrom(src.Site, r))) && !c.peerCounts(r):
		return model.Counted
	}
	return model.Kept
}

// entersFrom says that a record from the firewall enters the network here: its source is at a site that lies behind the firewall of the
// site of this router (D-64). Any other enterprise address there is traffic that the firewall turned back. It has counted at its entry.
// So has what crossed a router of the site itself, such as one in a DMZ, where people or servers are on its far side.
func (c *Rules) entersFrom(source uint32, r *model.Record) bool {
	from, own := c.sites[source], c.routers[r.Router]
	return from != nil && from.behind != 0 && own != nil && own.site == from.behind && !from.counts(r.Sent())
}

// counts says that a router of the site itself counted what the site sent at a time, in ms.
func (s *site) counts(at int64) bool {
	for _, p := range s.entry {
		if p.holds(at) {
			return true
		}
	}
	return false
}

// peerCounts is the peer router rule: the next hop is another accepted router of the site, on an interface where that
// router counts what arrives. So it, and not this one, counts the packet.
//
// A link-local address means something only on the link that the record leaves by: the provider's router on the WAN can have the
// one that the peer has on the LAN. Any other address can be on two kinds of interface, too. Both ends of a link have one
// kind, so the interface that the record leaves by decides then.
func (c *Rules) peerCounts(r *model.Record) bool {
	own := c.routers[r.Router]
	if own == nil || !r.NextHop.IsValid() {
		return false
	}
	next := r.NextHop.Unmap()
	link := own.peers[next]
	if link == entryLink && !next.IsLinkLocalUnicast() {
		return true
	}
	out := c.Interface(r.Router, r.OutIf, r.Sent())
	return link&entryLink != 0 && out != nil && meets(out.Role)
}
