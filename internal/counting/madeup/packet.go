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
	Seen  bool // a router that faces hosts, or the firewall with a source outside, saw it enter
	hops  []hop
	addr  netip.Addr
	from  *place // for one of a site behind a firewall
}

// hop is a packet at one router: the role of the side on which it arrives, and of the one by which it leaves.
type hop struct {
	router  uint32
	in, out model.Role
	next    netip.Addr
}

// Records are what the routers send of it, at a time in ms. Its number is in the bytes.
func (p *Packet) Records(number int, at int64) (out []model.Record) {
	for _, h := range p.hops {
		out = append(out, model.Record{Router: h.router, InIf: uint32(h.in), OutIf: uint32(h.out), NextHop: h.next, Start: at, End: at + 1000, Exported: at + 1000, Received: at + 1000,
			Src: p.addr, Dst: netip.AddrFrom4([4]byte{198, 18, 0, 9}), Protocol: 6, SrcPort: 50000, DstPort: 443, Bytes: uint64(1000 + number), Packets: 1})
	}
	return out
}

// arrive takes a packet through the firewall of a gateway, toward the inside. A field site can pass it over the LAN to a second router, but no
// packet that a router faced before: without a gateway in the settings that counts twice, as any traffic does that comes in over a LAN again.
func (w *World) arrive(hops []hop, p *place) []hop {
	switch {
	case w.inside[p] != 0:
		return append(hops, hop{w.inside[p], model.RoleFirewall, model.RoleRouter, address(p.routers[0], model.RoleRouter)}, hop{p.routers[0], model.RoleRouter, model.RoleWAN, netip.Addr{}})
	case len(p.routers) > 1 && len(hops) == 0 && w.r.IntN(2) == 0:
		return append(hops, hop{p.routers[0], model.RoleFirewall, model.RoleHosts, address(p.routers[1], model.RoleHosts)}, hop{p.routers[1], model.RoleHosts, model.RoleWAN, netip.Addr{}})
	}
	return append(hops, hop{p.routers[0], model.RoleFirewall, model.RoleWAN, netip.Addr{}})
}

// Packet makes one packet.
func (w *World) Packet() (x Packet) {
	switch kind := w.r.IntN(4); {
	case kind == 0 && len(w.behind) > 0:
		x = w.fromBehind(w.behind[w.r.IntN(len(w.behind))])
	case kind == 1:
		p := w.centers[w.r.IntN(len(w.centers))]
		if f := w.fields[w.r.IntN(len(w.fields))]; f.line && w.r.IntN(2) == 0 {
			p = f
		}
		x = Packet{About: "the Internet", Src: model.Facts{Site: model.SiteOutside, Scope: model.ScopeInternet}, Seen: true, addr: netip.MustParseAddr("203.0.113.9"), hops: w.arrive(nil, p)}
	case kind == 2:
		p := w.centers[w.r.IntN(len(w.centers))]
		x = Packet{About: fmt.Sprintf("servers of %d", p.id), hops: []hop{{p.routers[0], model.RoleHosts, model.RoleWAN, netip.Addr{}}}}
		x.at(p)
	default:
		p := w.fields[w.r.IntN(len(w.fields))]
		x.About = fmt.Sprintf("people of %d", p.id)
		x.at(p)
		if len(p.routers) > 1 && w.r.IntN(2) == 0 { // over the LAN to the other router
			x.hops = append(x.hops, hop{p.routers[1], model.RoleHosts, model.RoleHosts, address(p.routers[0], model.RoleHosts)})
		}
		x.hops = append(x.hops, hop{p.routers[0], model.RoleHosts, model.RoleWAN, netip.Addr{}})
	}
	w.turnBack(&x)
	x.Seen = x.Seen || slices.ContainsFunc(x.hops, func(h hop) bool { return h.in == model.RoleHosts })
	to := w.fields[w.r.IntN(len(w.fields))]
	x.hops = append(x.hops, hop{to.routers[0], model.RoleWAN, model.RoleHosts, netip.Addr{}})
	return x
}

func (p *Packet) at(x *place) {
	p.Src, p.addr = model.Facts{Site: x.id, Scope: model.ScopePrivate}, host(x.id)
}

func (w *World) fromBehind(p *place) (x Packet) {
	x.from, x.Told, x.About = p, p.told, fmt.Sprintf("site %d behind %d (told: %t)", p.id, p.gateway.id, p.told)
	x.at(p)
	if p.beside && len(p.routers) == 0 && w.inside[p.gateway] != 0 && w.r.IntN(2) == 0 {
		x.About += ", past the firewall"
		x.hops = []hop{{p.gateway.routers[0], model.RoleHosts, model.RoleWAN, netip.Addr{}}}
		return x
	}
	if len(p.routers) > 0 {
		x.hops = []hop{{p.routers[0], model.RoleHosts, model.RoleRouter, netip.Addr{}}}
	}
	x.hops = w.arrive(x.hops, p.gateway)
	return x
}

// turnBack sends a packet to the firewalls of some gateways, which send it back.
func (w *World) turnBack(x *Packet) {
	for _, p := range w.centers {
		if w.r.IntN(3) > 0 || x.Src.Scope.Outside() || x.from != nil && x.from.gateway == p {
			continue // it came in there already. Only a loop of the routes sends it there again, and then it counts again: contract/flows.md
		}
		x.About += fmt.Sprintf(", turned back at %d", p.id)
		x.hops = append(x.hops, hop{p.routers[0], model.RoleWAN, model.RoleRouter, address(w.inside[p], model.RoleRouter)}, hop{w.inside[p], model.RoleRouter, model.RoleFirewall, netip.Addr{}})
		x.hops = w.arrive(x.hops, p)
	}
}

// Arrived says how often a packet came from the firewall of the gateway that some settings name for a site. lies is false when they name none.
func (p *Packet) Arrived(s *model.Settings, site uint32) (n int, lies bool) {
	i := slices.IndexFunc(s.Sites, func(x model.Site) bool { return x.ID == site })
	if i < 0 || s.Sites[i].Behind == 0 {
		return 0, false
	}
	for _, h := range p.hops {
		at := slices.IndexFunc(s.Routers, func(x model.Router) bool { return x.ID == h.router })
		by := slices.IndexFunc(s.Interfaces, func(x model.Interface) bool { return x.ID == h.router*roles+uint32(h.in) })
		if s.Routers[at].Site == s.Sites[i].Behind && s.Interfaces[by].Role == model.RoleFirewall {
			n++
		}
	}
	return n, true
}
