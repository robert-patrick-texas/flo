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
		for _, peer := range bySite[own.site] {
			if peer != own {
				peer.addPeer(x)
			}
		}
	}
	return c
}

func (r *router) addIndexes(x *model.Interface) {
	for _, p := range x.Indexes {
		r.interfaces[p.Index] = append(r.interfaces[p.Index], periodOf(p, x))
	}
}

func periodOf(p model.IndexPeriod, x *model.Interface) period {
	to := int64(math.MaxInt64)
	if p.To != nil {
		to = p.To.UnixMilli()
	}
	return period{p.From.UnixMilli(), to, x}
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

// Mark says how a record counts. in and role are what Input says of it, and src is what flo knows of its source. It follows from the record and
// the settings alone, so a rebuild gives the same mark as a new record gets.
func (c *Rules) Mark(r *model.Record, in *model.Interface, role model.Role, src model.Facts) model.Mark {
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
	if from := c.sites[src.Site]; from != nil && from.behind != 0 {
		if role == model.RoleFirewall && c.siteOf(r.Router) == from.behind {
			return model.Counted
		}
		return model.Kept
	}
	if (meets(role) || role == model.RoleFirewall && src.Scope.Outside()) && !c.peerCounts(r) {
		return model.Counted
	}
	return model.Kept
}

// siteOf gives the site of a router. 0: the settings do not have it.
func (c *Rules) siteOf(id uint32) uint32 {
	if r := c.routers[id]; r != nil {
		return r.site
	}
	return 0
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
