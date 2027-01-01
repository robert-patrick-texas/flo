package flogen

import (
	"net/netip"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/truth"
)

// Hop is what one router sees of a flow, and what the plan of the network intends for it. The mark is said here, at the
// place in the path, and never worked out from the roles of the interfaces: so the tests can hold the two against each
// other.
type Hop struct {
	In, Out  *Interface // Out nil: the router itself
	Next     netip.Addr
	Src, Dst *End // as this router sees them: the firewall translates
	Before   *End // the destination in a record of the arrival, where this router itself translates it before the packet leaves. nil: the same
	Mark     model.Mark
	Outer    bool        // the outer packet of a tunnel
	header   outerHeader // of that packet
}

// Via chooses between the ways that a flow can take.
type Via struct {
	Second bool     // by the second router of the field site at either end
	OverIt bool     // to the second router first, which passes it over the user LAN to the first one
	Backup bool     // through the backup tunnel over the Internet
	Inet2  bool     // by the second Internet edge router
	Across bool     // in by one Internet edge router and out by the other
	Direct bool     // from a site with a line of its own to the Internet by that line
	Public *End     // the public address of a published server
	Server *End     // the server behind it
	NAT    int      // which address of the firewall's pool a flow to the Internet gets
	Route  []string // over these data centers, with the network between each two: across.go. Empty: the usual way
}

const tunnelBytes = 56 // what the encryption adds to each packet: ESP over IPv4

type walk struct {
	n     *Network
	hops  []Hop
	via   Via
	f     int  // 0: IPv4, 1: IPv6
	later bool // the packet counts when a firewall has turned it back
	src   *End // both as seen now
	dst   *End
}

// unspecified is the next hop that a router sends when there is none.
var unspecified = [2]netip.Addr{netip.IPv4Unspecified(), netip.IPv6Unspecified()}

// enter begins a hop, and leave ends it. The mark Counted says that this is where the traffic enters the network.
func (w *walk) enter(f *Interface, mark model.Mark) {
	w.hops = append(w.hops, Hop{In: f, Src: w.src, Dst: w.dst, Mark: mark})
}

func (w *walk) leave(f, next *Interface) {
	h := &w.hops[len(w.hops)-1]
	h.Out = f
	switch {
	case next == nil: // the destination is on the network itself
		h.Next = unspecified[w.f]
	case w.f == 1 && (next.r.Site == f.r.Site || len(f.Only) > 0 && len(next.Only) > 0): // on one link
		h.Next = next.local
	default:
		h.Next = next.addr[w.f]
	}
}

// path gives the routers that a flow from src to dst crosses, in order.
func (n *Network) path(src, dst *End, via Via) []Hop {
	w := &walk{n: n, via: via, src: src, dst: dst, hops: make([]Hop, 0, 5)}
	if dst.Address.Is6() {
		w.f = 1
	}
	from, to := src.at, dst.at
	if len(via.Route) > 0 {
		return w.across(from, to)
	}
	switch {
	case from == nil && via.Direct: // the router of the site translates, and meters before that
		public := n.end(to.zones["public"][w.f], 0)
		if w.dst = public; to.edge.ifs["line"].Leaving() {
			w.dst = dst
		}
		w.enter(to.edge.ifs["line"], model.Counted)
		w.hops[0].Before = public
		w.leave(to.edge.lan(dst), nil)
		return w.hops
	case from == nil:
		w.fromOutside(to)
		if to.walled() {
			return w.hops
		}
		from = to.home
	case from.walled():
		if via.Public != nil && to.home == from.home { // its own firewall translates
			w.dst = via.Server
		}
		w.enter(from.home.inside.ifs["firewall"], from.arrives())
		if to == nil { // the gateway of the VPN gives it to the inside router, which sends it on to the Internet
			w.toInternet(from.home)
			return w.hops
		}
		w.leave(from.home.inside.ifs["hub"], from.home.hub.ifs["inside"])
		w.enter(from.home.hub.ifs["inside"], model.Kept)
		from = from.home
	case from.Kind == model.FieldSite:
		if done := w.fromField(from, to); done {
			return w.hops
		}
	case from.cloudEdge != nil:
		w.enter(from.cloudEdge.ifs["cloud"], model.Counted)
		w.leave(from.cloudEdge.ifs["hub"], from.home.hub.ifs["cloud"])
		w.enter(from.home.hub.ifs["cloud"], model.Kept)
		from = from.home
	default:
		w.enter(from.hub.ifs["hosts"], model.Counted)
	}
	w.onward(from, to)
	return w.hops
}

// arrives is the mark of what a site behind a firewall sends, at the gateway by which it comes in. Where the settings do not name that gateway, it does not count.
func (s *Site) arrives() model.Mark {
	if slices.Contains(s.Gateways, s.home.ID) {
		return model.Counted
	}
	return model.Kept
}

// onward goes on from the hub of a center, whose hop is open, or from the edge of a field site.
func (w *walk) onward(from, to *Site) {
	target := to // the site whose hub or edge comes next
	switch {
	case to == nil && w.dst.Scope == model.ScopeNone:
		target = from.home // multicast goes to the servers of the gateway
	case to == nil:
		target = from.home
	case to.cloudEdge != nil, to.walled():
		target = to.home
	}
	exit := w.hops[len(w.hops)-1].In.r
	if from.Kind == model.FieldSite && target.hub != nil && w.tunnel(from, target, exit) {
		w.finish(target, to)
		return
	}
	if target.Kind == model.FieldSite {
		if w.fromHubByTunnel(from, target, exit) {
			return
		}
		w.toField(exit, target)
		return
	}
	if target != from {
		w.leave(exit.ifs["wan"], target.hub.ifs["wan"])
		w.enter(target.hub.ifs["wan"], model.Kept)
	}
	w.finish(target, to)
}

// finish goes from the hub of a center to the servers, the cloud or the Internet.
func (w *walk) finish(at, to *Site) {
	hub := at.hub
	switch {
	case to == nil && w.dst.Scope != model.ScopeNone:
		w.toOutside(at)
	case to.walled():
		w.leave(hub.ifs["inside"], at.inside.ifs["hub"])
		w.enter(at.inside.ifs["hub"], model.Kept)
		w.leave(at.inside.ifs["firewall"], nil)
	case to != nil && to.cloudEdge != nil:
		w.leave(hub.ifs["cloud"], to.cloudEdge.ifs["hub"])
		w.enter(to.cloudEdge.ifs["hub"], model.Kept)
		w.leave(to.cloudEdge.ifs["cloud"], nil)
	case w.via.Public != nil && w.dst == w.via.Public: // turned back at the firewall
		w.leave(hub.ifs["inside"], at.inside.ifs["hub"])
		w.enter(at.inside.ifs["hub"], model.Kept)
		w.leave(at.inside.ifs["firewall"], nil)
		w.dst = w.via.Server
		w.enter(at.inside.ifs["firewall"], map[bool]model.Mark{false: model.Kept, true: model.Counted}[w.later])
		w.leave(at.inside.ifs["hub"], hub.ifs["inside"])
		w.enter(hub.ifs["inside"], model.Kept)
		w.leave(hub.ifs["hosts"], nil)
	default:
		w.leave(hub.ifs["hosts"], nil)
	}
}

// fromField goes through the routers of a field site up to its open exit. done: the flow stays in the site, or
// leaves by the site's own line.
func (w *walk) fromField(s, to *Site) (done bool) {
	switch {
	case s.edge == nil: // a site without a router: the hub sees it first
		target := to
		if to == nil || to.cloudEdge != nil {
			target = s.home
		} else if to.walled() {
			target = to.home
		}
		if target.Kind == model.FieldSite {
			w.arrive(target)
			return true
		}
		w.enter(target.hub.ifs["wan"], model.Kept)
		w.finish(target, to)
		return true
	case s.core != nil:
		w.enter(s.core.ifs["hosts"], model.Counted)
		if to == s {
			w.leave(s.core.ifs["hosts"], nil)
			return true
		}
		w.leave(s.core.ifs["up"], s.edge.ifs["down"])
		w.enter(s.edge.ifs["down"], model.Kept)
		return false
	case s.second != nil && w.via.OverIt:
		w.enter(s.second.ifs["hosts"], model.Kept)
		w.leave(s.second.ifs["hosts"], s.edge.ifs["hosts"])
		w.enter(s.edge.ifs["hosts"], model.Counted)
	case s.second != nil && w.via.Second:
		w.enter(s.second.ifs["hosts"], model.Counted)
	default:
		w.enter(s.edge.lan(w.src), model.Counted)
	}
	r := w.hops[len(w.hops)-1].In.r
	if to == s {
		w.leave(r.lan(w.dst), nil)
		return true
	}
	if to == nil && w.via.Direct && r.ifs["line"] != nil {
		w.leave(r.ifs["line"], nil)
		return true
	}
	return false
}

// entry is the interface by which traffic from the WAN reaches a field site.
func (s *Site) entry(via Via) *Interface {
	if s.second != nil && via.Second {
		return s.second.ifs["wan"]
	}
	return s.edge.ifs["wan"]
}

func (w *walk) toField(exit *Router, s *Site) {
	if s.edge == nil {
		w.leave(exit.ifs["wan"], nil)
		return
	}
	w.leave(exit.ifs["wan"], s.entry(w.via))
	w.arrive(s)
}

// arrive goes from the WAN to the hosts of a field site.
func (w *walk) arrive(s *Site) {
	in := s.entry(w.via)
	w.enter(in, model.Kept)
	if s.core != nil {
		w.leave(in.r.ifs["down"], s.core.ifs["up"])
		w.enter(s.core.ifs["up"], model.Kept)
		w.leave(s.core.ifs["hosts"], nil)
		return
	}
	w.leave(in.r.lan(w.dst), nil)
}

// clock gives each router its own view of the time: a bit later than the one before it.
func (h *Hop) clock(place int) truth.Clock {
	c := h.In.r.clock
	c.Delay += int64(3 * place)
	return c
}
