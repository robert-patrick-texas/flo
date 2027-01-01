package madeup

import (
	"fmt"
	"net/netip"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// Packet is what a packet does: the routers that it crosses, and where it comes from.
type Packet struct {
	About string
	Src   model.Facts
	Told  bool // it comes from a site behind a firewall, and the first settings say so
	Seen  bool // a router that faces hosts, or the firewall with a source outside, saw it enter. Many leaves several times
	Many  bool // it is multicast
	Often int  // how often it counts by the settings of Several, for one of Trip
	hops  []hop
	addr  netip.Addr
	to    netip.Addr
	from  *place // for one of a site behind a firewall
	in    *World
}

// hop is a packet at one router: the role of the side on which it arrives, and of the one by which it leaves. The router makes a record of
// each of the two that it has a monitor for.
type hop struct {
	router  uint32
	in, out model.Role
	next    netip.Addr
	made    meter
	again   bool       // the same packet leaves by one more interface
	dst     netip.Addr // the destination that it has here. Not valid: that of the packet, or public at a firewall
}

// public is the address of a site on the Internet: what arrives on its line has it, before the router puts that of the person in its place.
var public = netip.AddrFrom4([4]byte{198, 18, 0, 9})

// Records are what the routers send of it, at a time in ms. Its number is in the bytes.
func (p *Packet) Records(number int, at int64) (out []model.Record) {
	for _, h := range p.hops {
		r := model.Record{Router: h.router, InIf: p.in.index(h.router, h.in, at+1000), OutIf: p.in.index(h.router, h.out, at+1000), NextHop: h.next, Start: at, End: at + 1000, Exported: at + 1000, Received: at + 1000,
			Src: p.addr, Dst: p.to, Protocol: 6, SrcPort: 50000, DstPort: 443, Bytes: uint64(1000 + number), Packets: 1}
		if h.dst.IsValid() {
			r.Dst = h.dst
		}
		if h.made.leaving {
			left := r
			left.Leaving = true
			out = append(out, left)
		}
		if h.made.arriving && !h.again {
			if h.in == model.RoleFirewall && !p.Many && !h.dst.IsValid() {
				r.Dst = public
			}
			out = append(out, r)
		}
	}
	return out
}

// ready says what each router makes of the packet, by the monitors that it has now.
func (w *World) ready(x *Packet) {
	x.in = w
	for i := range x.hops {
		h := &x.hops[i]
		h.made = meter{w.meters[h.router*roles+uint32(h.in)].arriving, w.meters[h.router*roles+uint32(h.out)].leaving}
	}
}

// Measured says whether the router at which the packet counts, by the first roles, made the record that some settings ask for: the one of its
// arrival, or the one of its leaving where the interface says so.
func (p *Packet) Measured(s *model.Settings) bool {
	i := slices.IndexFunc(p.hops, func(h hop) bool { return h.in == model.RoleFirewall })
	if lan := slices.IndexFunc(p.hops, func(h hop) bool { return h.in == model.RoleHosts || h.in == secondLAN }); !p.Told && lan >= 0 {
		i = lan
		for i+1 < len(p.hops) && p.hops[i+1].in == model.RoleHosts && !p.hops[i+1].again { // over the LAN to the other router, and that one counts it
			i++
		}
	}
	return p.hops[i].measured(s, p.Many)
}

func (h *hop) measured(s *model.Settings, many bool) bool {
	if x := s.Interfaces[h.is(s)]; x.Leaving() {
		return h.made.leaving && !many
	}
	return h.made.arriving
}

// is finds the interface that the packet arrived on.
func (h *hop) is(s *model.Settings) int {
	return slices.IndexFunc(s.Interfaces, func(x model.Interface) bool { return x.ID == h.router*roles+uint32(h.in) })
}

// arrive takes a packet through the firewall of a gateway, toward the inside. A field site can pass it over the LAN to a second router, but no
// packet that a router faced before: without a gateway in the settings that counts twice, as any traffic does that comes in over a LAN again.
func (w *World) arrive(hops []hop, p *place) []hop {
	switch {
	case w.inside[p] != 0:
		return append(hops, via(w.inside[p], model.RoleFirewall, model.RoleRouter, address(p.routers[0], model.RoleRouter)), way(p.routers[0], model.RoleRouter, model.RoleWAN))
	case len(p.routers) > 1 && len(hops) == 0 && w.r.IntN(2) == 0:
		return append(hops, via(p.routers[0], model.RoleFirewall, model.RoleHosts, address(p.routers[1], model.RoleHosts)), way(p.routers[1], model.RoleHosts, model.RoleWAN))
	}
	return append(hops, way(p.routers[0], model.RoleFirewall, model.RoleWAN))
}

func way(router uint32, in, out model.Role) hop { return hop{router: router, in: in, out: out} }

func via(router uint32, in, out model.Role, next netip.Addr) hop {
	return hop{router: router, in: in, out: out, next: next}
}

// Packet makes one packet.
func (w *World) Packet() (x Packet) {
	defer func() { w.ready(&x) }()
	switch kind := w.r.IntN(6); {
	case kind == 0 && len(w.behind) > 0:
		x = w.fromBehind(w.behind[w.r.IntN(len(w.behind))])
	case kind == 1:
		p := w.centers[w.r.IntN(len(w.centers))]
		if f := w.fields[w.r.IntN(len(w.fields))]; f.line && w.r.IntN(2) == 0 {
			p = f
		}
		if p.line && w.r.IntN(2) == 0 {
			return w.answer(p)
		}
		x = Packet{About: "the Internet", Src: model.Facts{Site: model.SiteOutside, Scope: model.ScopeInternet}, Seen: true, addr: netip.MustParseAddr("203.0.113.9"), hops: w.arrive(nil, p)}
	case kind == 2:
		p := w.centers[w.r.IntN(len(w.centers))]
		x = Packet{About: fmt.Sprintf("servers of %d", p.id), hops: []hop{way(p.routers[0], model.RoleHosts, model.RoleWAN)}}
		x.at(p)
	case kind == 3:
		return w.within(w.fields[w.r.IntN(len(w.fields))])
	default:
		p := w.fields[w.r.IntN(len(w.fields))]
		x.About = fmt.Sprintf("people of %d", p.id)
		x.at(p)
		if len(p.routers) > 1 && w.r.IntN(2) == 0 { // over the LAN to the other router
			x.hops = append(x.hops, via(p.routers[1], model.RoleHosts, model.RoleHosts, address(p.routers[0], model.RoleHosts)))
		}
		x.hops = append(x.hops, way(p.routers[0], model.RoleHosts, model.RoleWAN))
	}
	w.turnBack(&x)
	x.Seen = x.Seen || slices.ContainsFunc(x.hops, func(h hop) bool { return h.in == model.RoleHosts })
	to := w.fields[w.r.IntN(len(w.fields))]
	x.hops, x.to = append(x.hops, way(to.routers[0], model.RoleWAN, model.RoleHosts)), host(to.id)
	return x
}

// answer comes from the Internet by the line of a site itself, to a person there or to a group of several LANs.
func (w *World) answer(p *place) Packet {
	x := Packet{About: fmt.Sprintf("the Internet, by the line of %d", p.id), Src: model.Facts{Site: model.SiteOutside, Scope: model.ScopeInternet}, Seen: true, addr: netip.MustParseAddr("203.0.113.9"), to: host(p.id),
		hops: []hop{way(p.routers[0], model.RoleFirewall, []model.Role{model.RoleHosts, secondLAN}[w.r.IntN(2)])}}
	if w.r.IntN(4) == 0 {
		x.toMany(p)
	}
	return x
}

// within goes from one LAN of a site to the other one, or to a group.
func (w *World) within(p *place) Packet {
	x := Packet{About: fmt.Sprintf("people of %d to each other", p.id), Seen: true, to: host(p.id), hops: []hop{way(p.routers[0], secondLAN, model.RoleHosts)}}
	x.at(p)
	if w.r.IntN(4) == 0 {
		x.toMany(p)
	}
	return x
}

func (p *Packet) toMany(at *place) {
	last := way(at.routers[0], p.hops[0].in, model.RoleWAN)
	last.again = true
	p.About, p.Many, p.to, p.hops = p.About+", multicast", true, netip.MustParseAddr("239.1.1.1"), append(p.hops, last)
}

func (p *Packet) at(x *place) {
	p.Src, p.addr = model.Facts{Site: x.id, Scope: model.ScopePrivate}, host(x.id)
}

func (w *World) fromBehind(p *place) (x Packet) {
	x.from, x.Told, x.About = p, p.told, fmt.Sprintf("site %d behind %d (told: %t)", p.id, p.gateway.id, p.told)
	x.at(p)
	if p.beside && len(p.routers) == 0 && w.inside[p.gateway] != 0 && w.r.IntN(2) == 0 {
		x.About += ", past the firewall"
		x.hops = []hop{way(p.gateway.routers[0], model.RoleHosts, model.RoleWAN)}
		return x
	}
	if len(p.routers) > 0 {
		x.hops = []hop{way(p.routers[0], model.RoleHosts, model.RoleRouter)}
	}
	x.hops = w.arrive(x.hops, p.gateway)
	return x
}

// turnBack sends a packet to the firewalls of some gateways, which send it back.
func (w *World) turnBack(x *Packet) {
	for _, p := range w.centers {
		if w.r.IntN(3) > 0 || x.Src.Scope.Outside() || x.from != nil && (x.from.gateway == p || slices.Contains(x.from.gateways, p)) {
			continue // it came in there already. Only a loop of the routes sends it there again, and then it counts again: contract/flows.md
		}
		x.About += fmt.Sprintf(", turned back at %d", p.id)
		x.hops = append(x.hops, via(p.routers[0], model.RoleWAN, model.RoleRouter, address(w.inside[p], model.RoleRouter)), way(w.inside[p], model.RoleRouter, model.RoleFirewall))
		x.hops = w.arrive(x.hops, p)
	}
}

// goesBack says that a packet at a gateway is on its way to a public address of another one of these gateways: that one turns it back.
func (p *Packet) goesBack(h *hop, gateways []uint32, at uint32) bool {
	to := p.in.Facts(h.dst)
	return to.Scope == model.ScopeFirewallNAT && to.Site != at && slices.Contains(gateways, to.Site)
}

// To says what the settings say of the destination of one of its records.
func (p *Packet) To(r *model.Record) model.Facts { return p.in.Facts(r.Dst) }

// Arrived says how often a packet came from the firewall of a gateway that some settings name for a site, with a record as they ask for it. lies
// is false when they name none.
func (p *Packet) Arrived(s *model.Settings, site uint32) (n int, lies bool) {
	i := slices.IndexFunc(s.Sites, func(x model.Site) bool { return x.ID == site })
	if i < 0 || !s.Sites[i].Walled() {
		return 0, false
	}
	for _, h := range p.hops {
		at := slices.IndexFunc(s.Routers, func(x model.Router) bool { return x.ID == h.router })
		if slices.Contains(s.Sites[i].Gateways, s.Routers[at].Site) && s.Interfaces[h.is(s)].Role == model.RoleFirewall && h.measured(s, p.Many) && !p.goesBack(&h, s.Sites[i].Gateways, s.Routers[at].Site) {
			n++
		}
	}
	return n, true
}
