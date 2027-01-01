// Package counting decides from one record alone whether it counts: each packet once, where it enters the
// monitored network (D-04). docs/design/counting.md has the rule, and contract/flows.md shows it at work.
package counting

import (
	"math"
	"net/netip"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// Rules are the interfaces of one version of the settings, made ready for fast lookup. They never change, so every
// worker may use them at once.
type Rules struct {
	routers map[uint32]*router
	sites   map[uint32]*site
	picky   map[netip.Addr][]entry // the interfaces that count only what some sites send (D-86), by their addresses, at every site
}

// entry is an interface where traffic enters, and its router.
type entry struct {
	router uint32
	is     *model.Interface
}

type site struct {
	kind     model.SiteKind
	gateways []uint32 // the sites whose firewalls it lies behind
	others   []uint32 // those that lie behind its own firewall
}

// walled says that a site lies behind the firewall of another one. nil is a place that is no site.
func (x *site) walled() bool { return x != nil && len(x.gateways) > 0 }

type router struct {
	site       uint32
	retired    bool
	interfaces map[uint32][]period // by index
	entries    []*model.Interface  // where traffic enters the network, also those without an index
	peers      map[netip.Addr]link // addresses of the other accepted routers of the site, without those of Rules.picky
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
	c := &Rules{routers: make(map[uint32]*router, len(s.Routers)), sites: make(map[uint32]*site, len(s.Sites)), picky: map[netip.Addr][]entry{}}
	for _, x := range s.Sites {
		c.sites[x.ID] = &site{kind: x.Kind, gateways: x.Gateways}
	}
	for _, x := range s.Sites {
		for _, id := range x.Gateways {
			if gateway := c.sites[id]; gateway != nil {
				gateway.others = append(gateway.others, x.ID)
			}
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
		if Meets(x.Role) && len(x.Only) > 0 {
			for _, a := range x.Addresses {
				a = model.PlainAddress(a)
				c.picky[a] = append(c.picky[a], entry{x.Router, x})
			}
			continue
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
	if Meets(x.Role) {
		kind = entryLink
	}
	for _, a := range x.Addresses {
		r.peers[model.PlainAddress(a)] |= kind
	}
}

// Meets says that a router counts what arrives on such an interface, whatever its source, unless the interface names sites.
func Meets(r model.Role) bool { return r == model.RoleHosts || r == model.RoleCloud }

// Takes says whether what comes from a site enters at an interface with the role hosts or cloud: it names that site, or none at all (D-86).
func Takes(x *model.Interface, site uint32) bool {
	return x == nil || len(x.Only) == 0 || slices.Contains(x.Only, site)
}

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

// Mark says how a record counts. in and role are what Input says of it, and src and dst are what flo knows of its two ends. It follows from the
// record and the settings alone, so a rebuild gives the same mark as a new record gets.
func (c *Rules) Mark(r *model.Record, in *model.Interface, role model.Role, src, dst model.Facts) model.Mark {
	switch {
	case r.Leaving != in.Leaving() || r.Impossible():
		return model.Extra // a router can make a record of a packet as it arrives and one as it leaves. One of the two counts (D-66)
	case r.Leaving && r.Dst.IsMulticast():
		return model.Extra // it can leave by several interfaces, with a record for each
	case role == model.RoleOutside:
		return model.Outside
	}
	// What a site behind a firewall sends enters where it arrives from that firewall, and nowhere else (D-64): not on hosts, whichever router
	// has them, or a router in the DMZ would count the same packet too. The next router says nothing of it: it counts on hosts and cloud only.
	enters := role == model.RoleFirewall && c.Enters(r.Router, src, dst)
	if c.sites[src.Site].walled() {
		if enters {
			return model.Counted
		}
		return model.Kept
	}
	if (Meets(role) && Takes(in, src.Site) || enters) && !c.nextCounts(r, src.Site) {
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

// nextCounts is the peer router rule: the next hop is another accepted router, on an interface where that router counts what comes from this
// site. So it, and not this one, counts the packet. It is a router of the same site. Or it is one of any site, whose interface names the sites
// that enter there: data centers can share a network of servers, and traffic goes over it from one to the next (D-86).
//
// A link-local address means something only on the link that the record leaves by: the provider's router on the WAN can have the
// one that the peer has on the LAN. Any other address can be on two kinds of interface, too. Both ends of a link have one
// kind, so the interface that the record leaves by decides then. For a router at another site it always does: the next hop of a way
// over the WAN can be the address that this router has on its server network.
func (c *Rules) nextCounts(r *model.Record, source uint32) bool {
	own := c.routers[r.Router]
	if own == nil || !r.NextHop.IsValid() {
		return false
	}
	next := r.NextHop.Unmap()
	link, picky := own.peers[next], c.picky[next]
	if link&entryLink == 0 && len(picky) == 0 {
		return false
	}
	local, out := next.IsLinkLocalUnicast(), c.Interface(r.Router, r.OutIf, r.Sent())
	if (local || link&otherLink != 0) && (out == nil || !Meets(out.Role)) {
		return false
	}
	if link&entryLink != 0 {
		return true
	}
	return slices.ContainsFunc(picky, func(x entry) bool {
		// The link-local address of a router at another site can be on any link. It is on this one when that interface names the site of this router, or
		// when the interface here names the source too: each names the sites that are on its network.
		near := !local || c.siteOf(x.router) == own.site || slices.Contains(x.is.Only, own.site) || len(out.Only) > 0 && Takes(out, source)
		return x.router != r.Router && (out == nil || out.Role == x.is.Role) && near && Takes(x.is, source)
	})
}
