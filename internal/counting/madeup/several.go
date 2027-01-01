package madeup

import (
	"fmt"
	"math/rand/v2"
	"net/netip"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// Several makes a network with several ways in, and settings that say so (D-85, D-86): data centers whose server networks are one, a cloud with
// an edge router at some of them, and pools and DMZs behind the firewalls of several.
func Several(r *rand.Rand) *World {
	w := New(r)
	for len(w.centers) < 2 {
		w = New(r)
	}
	for _, i := range r.Perm(len(w.centers))[:2+r.IntN(len(w.centers)-1)] {
		w.joined = append(w.joined, w.centers[i])
	}
	w.cloud = w.place(model.DataCenter, 0)
	w.edges = map[*place]uint32{}
	for _, i := range r.Perm(len(w.centers))[:1+r.IntN(len(w.centers))] {
		w.edges[w.centers[i]] = w.router(w.cloud.id, model.RoleCloud, model.RoleRouter)
		w.port(w.edges[w.centers[i]], model.RoleCloud).Only = []uint32{w.cloud.id}
	}
	for _, p := range w.joined {
		hub := w.port(p.routers[0], model.RoleHosts)
		for _, other := range w.joined {
			hub.Only = append(hub.Only, other.id)
		}
	}
	for _, x := range w.Settings.Routers { // a link-local address is on many links
		w.port(x.ID, 0).Addresses = append(w.port(x.ID, 0).Addresses, local(x.ID))
	}
	for _, p := range w.behind {
		if w.inside[p.gateway] == 0 || !p.told || len(p.routers) > 0 || p.beside {
			continue // it stays as it is
		}
		for _, other := range w.centers {
			if other != p.gateway && r.IntN(2) == 0 {
				p.gateways = append(p.gateways, other)
				w.Settings.Sites[p.id-firstSite].Gateways = append(w.Settings.Sites[p.id-firstSite].Gateways, other.id)
			}
		}
	}
	for i := range w.Settings.Sites { // the public addresses that a firewall translates: of servers, and of a DMZ with the site of the DMZ
		x := w.Settings.Sites[i]
		w.Settings.Ranges = append(w.Settings.Ranges, model.Range{Number: 2000 + x.ID, Prefix: netip.PrefixFrom(published(x.ID), 32), Parent: model.RangeInternet, Site: x.ID, Scope: model.ScopeFirewallNAT, Class: model.ClassInternal})
	}
	return w
}

func published(site uint32) netip.Addr { return netip.AddrFrom4([4]byte{192, 0, 2, byte(site)}) }

func local(router uint32) netip.Addr {
	return netip.AddrFrom16([16]byte{0: 0xfe, 1: 0x80, 15: byte(1 + router%5)})
}

// port gives the interface of a router with a first role. 0: that toward its hosts, or the first one.
func (w *World) port(router uint32, first model.Role) *model.Interface {
	own := func(is func(*model.Interface) bool) int {
		return slices.IndexFunc(w.Settings.Interfaces, func(x model.Interface) bool { return x.Router == router && is(&x) })
	}
	i := own(func(x *model.Interface) bool {
		return x.ID == router*roles+uint32(first) || first == 0 && x.Role == model.RoleHosts
	})
	if i < 0 {
		i = own(func(*model.Interface) bool { return true })
	}
	return &w.Settings.Interfaces[i]
}

// Plain takes away what the settings say of several ways, so that they are those of a flo that knows none.
func (w *World) Plain() {
	for i := range w.Settings.Interfaces {
		w.Settings.Interfaces[i].Only = nil
	}
	for i := range w.Settings.Sites {
		if x := &w.Settings.Sites[i]; len(x.Gateways) > 1 {
			x.Gateways = x.Gateways[:1]
		}
	}
}

// ChangeWays does to the settings what people do later to the ways in: a site gets a gateway more or loses one, and an interface names other sites, or
// none, or gets another role.
func (w *World) ChangeWays() {
	r := w.r
	some := func(from []*place) (out []uint32) {
		for _, i := range r.Perm(len(from))[:r.IntN(len(from)+1)] {
			out = append(out, from[i].id)
		}
		return out
	}
	for range 1 + r.IntN(3) {
		switch p := w.joined[r.IntN(len(w.joined))]; r.IntN(4) {
		case 0:
			if len(w.behind) > 0 {
				w.Settings.Sites[w.behind[r.IntN(len(w.behind))].id-firstSite].Gateways = some(w.centers)
			}
		case 1:
			w.port(p.routers[0], model.RoleHosts).Only = some(append(slices.Clone(w.joined), w.cloud))
		case 2:
			for _, center := range w.centers { // in their order: a map has none, and a seed would give another network each time
				if router := w.edges[center]; router != 0 {
					w.port(router, model.RoleCloud).Only = some([]*place{w.cloud, p})
				}
			}
		case 3:
			w.role(model.RoleHosts, p.routers[0], model.RoleHosts, model.RoleHosts, model.RoleRouter)
		}
	}
}

// Facts says what the settings say of an address.
func (w *World) Facts(a netip.Addr) model.Facts {
	for _, x := range w.Settings.Ranges {
		if x.Prefix.Contains(a) {
			return model.Facts{Range: x.Number, Site: x.Site, Scope: x.Scope, Class: x.Class}
		}
	}
	return model.Facts{Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassInternet}
}

// trip takes a packet on its way through the data centers. dst is what the packet is addressed to at the moment: a firewall changes it.
type trip struct {
	w     *World
	x     *Packet
	dst   netip.Addr
	onNet bool // it is on the joined server network now
}

// start is the first router that sees the packet.
func (t *trip) start(router uint32, in model.Role) {
	t.x.hops = append(t.x.hops, hop{router: router, in: in, out: model.RoleNotSet, dst: t.dst})
}

// to goes on to a router: out is the side by which the packet leaves the one before, and in the side on which it arrives.
func (t *trip) to(router uint32, out, in model.Role) {
	last := &t.x.hops[len(t.x.hops)-1]
	last.out, last.next = out, address(router, in)
	if t.w.r.IntN(3) == 0 && (in == model.RoleHosts || out == model.RoleWAN) {
		last.next = local(router) // on the WAN it can be that of a carrier's router, and still be the one of a router on another link
	}
	t.start(router, in)
}

func (t *trip) end(out model.Role) { t.x.hops[len(t.x.hops)-1].out = out }

// enters says that the packet comes onto the server network from a source there. The settings count it each time: once is right.
func (t *trip) enters(ours bool) {
	if ours && !t.onNet {
		t.x.Often++
	}
	t.onNet = true
}

// between goes from one data center to another one, by one of the ways between the two.
func (t *trip) between(from, to *place, ours, cloud bool) {
	w := t.w
	how := w.r.IntN(5)
	switch joined := slices.Contains(w.joined, from) && slices.Contains(w.joined, to); {
	case how < 2 && joined:
		t.to(to.routers[0], model.RoleHosts, model.RoleHosts)
		t.enters(ours)
		return
	case how == 2 && w.edges[from] != 0 && w.edges[to] != 0 && !cloud: // the cloud itself would have delivered it
		t.to(w.edges[from], model.RoleRouter, model.RoleRouter)
		t.end(model.RoleCloud)
		t.start(w.edges[to], model.RoleCloud)
		t.to(to.routers[0], model.RoleRouter, model.RoleRouter)
	case how == 3:
		t.to(to.routers[0], model.RoleRouter, model.RoleRouter)
	default:
		t.to(to.routers[0], model.RoleWAN, model.RoleWAN)
	}
	t.onNet = false
}

// Trip makes one packet that crosses the data centers, as try as the routes may. Often is how often it counts by the settings of Several: once, but for
// what a server sends when it leaves its network and comes onto it again at another data center (contract/flows.md, "What counts twice").
func (w *World) Trip() (x Packet) {
	r := w.r
	t := &trip{w: w, x: &x}
	at := w.centers[r.IntN(len(w.centers))] // where it is
	target := w.centers[r.IntN(len(w.centers))]
	field := w.fields[r.IntN(len(w.fields))]
	goal := r.IntN(5)
	x.Seen, x.Often = true, 1
	var gateways []*place // of a source behind a firewall
	t.dst = []netip.Addr{host(field.id), host(target.id), host(w.cloud.id), netip.MustParseAddr("203.0.113.9"), published(target.id)}[goal]
	if goal == 2 && w.edges[at] == 0 && w.edges[target] == 0 {
		goal, t.dst = 0, host(field.id)
	}
	ours, cloud := false, false
	switch source := r.IntN(5); {
	case source == 0:
		from := w.fields[r.IntN(len(w.fields))]
		x.About = fmt.Sprintf("people of %d", from.id)
		x.at(from)
		t.start(from.routers[0], model.RoleHosts)
		t.to(at.routers[0], model.RoleWAN, model.RoleWAN)
	case source == 1:
		from := at
		if slices.Contains(w.joined, at) { // the way out of a server can be the hub of another data center
			from, ours, t.onNet = w.joined[r.IntN(len(w.joined))], true, true
		}
		x.About = fmt.Sprintf("servers of %d", from.id)
		x.at(from)
		t.start(at.routers[0], model.RoleHosts)
	case source == 2 && w.edges[at] != 0 && goal != 2:
		x.About, cloud = "the cloud", true
		x.at(w.cloud)
		t.start(w.edges[at], model.RoleCloud)
		t.to(at.routers[0], model.RoleRouter, model.RoleRouter)
	case source == 3 && w.pool() != nil:
		p := w.pool()
		gateways = append([]*place{p.gateway}, p.gateways...)
		at = gateways[r.IntN(len(gateways))]
		x.About, x.Told, x.from = fmt.Sprintf("site %d behind %d", p.id, w.Settings.Sites[p.id-firstSite].Gateways), true, p
		x.at(p)
		if goal == 4 && target == at { // this firewall translates it at once
			goal, t.dst = 1, host(target.id)
		}
		t.fromFirewall(at)
	default:
		x.About, x.Src, x.addr = "the Internet", model.Facts{Site: model.SiteOutside, Scope: model.ScopeInternet}, netip.MustParseAddr("203.0.113.9")
		if goal > 2 { // the Internet to a published server is translated by the firewall as it comes in
			goal, t.dst = 1, host(target.id)
		}
		t.fromFirewall(at)
	}
	x.About += fmt.Sprintf(" to %d by %d", []uint32{field.id, target.id, w.cloud.id, 0, target.id}[goal], at.id)
	t.onward(at, target, field, goal, ours, cloud)
	x.to, x.hops[len(x.hops)-1].next = t.dst, netip.Addr{}
	w.ready(&x)
	return x
}

// pool gives a site that says of all its firewalls that it lies behind them.
func (w *World) pool() *place {
	for _, i := range w.r.Perm(len(w.behind)) {
		if p := w.behind[i]; p.told && len(p.routers) == 0 && w.inside[p.gateway] != 0 {
			return p
		}
	}
	return nil
}

func (t *trip) fromFirewall(at *place) {
	t.start(t.w.inside[at], model.RoleFirewall)
	t.to(at.routers[0], model.RoleRouter, model.RoleRouter)
}

// onward goes over some data centers to where the packet is to go.
func (t *trip) onward(at, target, field *place, goal int, ours, cloud bool) {
	w := t.w
	move := func(to *place) {
		if to != at {
			t.between(at, to, ours, cloud)
			at = to
		}
	}
	for range w.r.IntN(3) {
		move(w.centers[w.r.IntN(len(w.centers))])
	}
	if goal == 1 || goal == 4 {
		move(target)
	}
	switch goal {
	case 0:
		t.to(field.routers[0], model.RoleWAN, model.RoleWAN)
		t.end(model.RoleHosts)
	case 2:
		if w.edges[at] == 0 {
			move(target)
		}
		if w.edges[at] == 0 {
			t.end(model.RoleHosts) // it goes no further
			return
		}
		t.to(w.edges[at], model.RoleRouter, model.RoleRouter)
		t.end(model.RoleCloud)
	case 3:
		t.to(w.inside[at], model.RoleRouter, model.RoleRouter)
		t.end(model.RoleFirewall)
	case 4: // the firewall there translates it and turns it back
		t.to(w.inside[at], model.RoleRouter, model.RoleRouter)
		t.end(model.RoleFirewall)
		t.dst = host(at.id)
		t.fromFirewall(at)
		t.end(model.RoleHosts)
	default:
		t.end(model.RoleHosts)
	}
}
