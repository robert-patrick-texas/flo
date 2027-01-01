package flogen

import "github.com/robert-patrick-texas/flo/internal/model"

// The ways through the firewall and through tunnels.

func (w *walk) fromOutside(to *Site) {
	g := to.home
	if w.src.Zone != w.n.partner[w.f] { // the VPN of a partner ends at the firewall
		first, second := g.inet1, g.inet2
		if w.via.Inet2 {
			first, second = second, first
		}
		real := w.dst
		switch {
		case w.via.Public != nil:
			w.dst = w.via.Public
		case real.Scope != model.ScopeRegisteredRaw: // an answer to someone behind the firewall's address
			w.dst = w.n.end(g.zones["nat"][w.f], w.via.NAT)
		}
		w.enter(first.ifs["internet"], model.Outside)
		if w.via.Across {
			w.leave(first.ifs["peer"], second.ifs["peer"])
			w.enter(second.ifs["peer"], model.Kept)
			first = second
		}
		w.leave(first.ifs["firewall"], nil)
		w.dst = real
	}
	w.enter(g.inside.ifs["firewall"], model.Counted)
	if to.walled() { // the inside router gives it to the gateway of the VPN, on the same side
		w.leave(g.inside.ifs["firewall"], nil)
		return
	}
	w.leave(g.inside.ifs["hub"], g.hub.ifs["inside"])
	w.enter(g.hub.ifs["inside"], model.Kept)
}

func (w *walk) toOutside(g *Site) {
	w.leave(g.hub.ifs["inside"], g.inside.ifs["hub"])
	w.enter(g.inside.ifs["hub"], model.Kept)
	w.toInternet(g)
}

// toInternet goes on from the inside router, whose hop is open.
func (w *walk) toInternet(g *Site) {
	w.leave(g.inside.ifs["firewall"], nil)
	if w.dst.Zone == w.n.partner[w.f] {
		return
	}
	switch {
	case w.via.Public != nil: // the answer of a published server
		w.src = w.via.Public
	case w.src.Scope != model.ScopeRegisteredRaw:
		w.src = w.n.end(g.zones["nat"][w.f], w.via.NAT)
	}
	r := g.inet1
	if w.via.Inet2 {
		r = g.inet2
	}
	w.enter(r.ifs["firewall"], model.Outside)
	w.leave(r.ifs["internet"], nil)
}

// tunnel takes a flow from a field site with tunnels to a hub. The router of the site sees the inner packet only: it
// makes the outer one itself.
func (w *walk) tunnel(s, center *Site, exit *Router) bool {
	if !s.tunnel || center.inside == nil {
		return false
	}
	w.through(s, center, exit, center.hub, true)
	return true
}

// fromHubByTunnel is the way back.
func (w *walk) fromHubByTunnel(center, s *Site, exit *Router) bool {
	if !s.tunnel || center.inside == nil || exit != center.hub {
		return false
	}
	w.through(s, center, exit, s.edge, false)
	w.leave(s.edge.ifs["hosts"], nil)
	return true
}

// through takes a flow from the router at one end of a tunnel to the one at the other end. up means to the hub.
func (w *walk) through(s, center *Site, from, to *Router, up bool) {
	port := "tunnel"
	if w.via.Backup {
		port = "backup"
	}
	w.leave(from.ifs[port], to.ifs[port])
	if w.via.Backup {
		w.outerByInternet(s, center, up)
	} else {
		w.outer(to.ifs["wan"], nil, w.n.linkEnd(from.ifs["wan"], w.f), w.n.linkEnd(to.ifs["wan"], w.f), model.Kept)
	}
	w.enter(to.ifs[port], model.Kept)
}

func (w *walk) outerByInternet(s, center *Site, up bool) {
	site, hub := w.n.end(s.zones["tunnel"][w.f], 0), w.n.end(center.zones["tunnel"][w.f], 0)
	inet, inside := center.inet1, center.inside
	if up {
		w.outer(inet.ifs["internet"], inet.ifs["firewall"], site, hub, model.Outside)
		w.outer(inside.ifs["firewall"], inside.ifs["hub"], site, hub, model.Kept)
		w.outer(center.hub.ifs["inside"], nil, site, hub, model.Kept)
		return
	}
	w.outer(inside.ifs["hub"], inside.ifs["firewall"], hub, site, model.Kept)
	w.outer(inet.ifs["firewall"], inet.ifs["internet"], hub, site, model.Outside)
	w.outer(s.edge.ifs["line"], nil, hub, site, model.Kept)
}

func (w *walk) outer(in, out *Interface, src, dst *End, mark model.Mark) {
	w.hops = append(w.hops, Hop{In: in, Out: out, Src: src, Dst: dst, Mark: mark, Outer: true, header: wanHeader, Next: unspecified[w.f]})
}

// linkEnd is the address of a router's own interface as an end of a flow.
func (n *Network) linkEnd(f *Interface, family int) *End {
	a := f.addr[family]
	if e := n.ends[a]; e != nil {
		return e
	}
	z := *n.links[family]
	e := &End{Zone: &z}
	e.Address, e.Site, e.Enterprise, e.Organizations, e.Groups = a, n.codes[z.Site], true, n.orgs[0], n.groupsOf(&z)
	n.ends[a] = e
	return e
}
