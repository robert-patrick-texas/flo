package flogen

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// Several ways in (docs/DECISIONS.md, D-85 and D-86): the servers of the data centers are on one network, a cloud has an edge router at two of them, and a pool lies
// behind the firewalls of those two. A flow names the data centers that it crosses, and the network between each two: via = ["DC1", "servers", "DC2"].

const (
	overServers = "servers"
	overWAN     = "wan"
	overCloud   = "cloud"
)

// addWays makes that network of the centers that are there.
func (n *Network) addWays() {
	var all []uint32
	for _, c := range n.Centers {
		all = append(all, c.ID)
	}
	for _, c := range n.Centers {
		c.hub.ifs["hosts"].Only = all
	}
	one, two := n.Centers[0], n.Centers[1]
	n.addBehind(one, "POOL", "People of a service", model.FieldSite)
	pool := n.sites["POOL1"]
	pool.Gateways = []uint32{one.ID, two.ID}
	n.Settings.Sites[len(n.Settings.Sites)-1].Gateways = pool.Gateways
	cloud := n.Clouds[0]
	second := n.addRouter(cloud, "dc2-cloud-r02", "cloud-edge", port{"hub", "Te0/0/0", "To the hub", model.RoleRouter, 100 * gigabit}, port{"cloud", "Te0/0/1", "To the cloud", model.RoleCloud, 100 * gigabit})
	cloud.edges = map[*Site]cloudEdge{one: {cloud.cloudEdge, "cloud"}, two: {second, "cloud1"}}
	for _, c := range n.Clouds {
		c.cloudEdge.ifs["cloud"].Only = []uint32{c.ID}
	}
	second.ifs["cloud"].Only = []uint32{cloud.ID}
}

// counts says whether a router counts what a site sends: its own one, one that lies behind its firewall, and those that its interfaces name.
func (n *Network) counts(x *Router, site uint32) bool {
	return slices.ContainsFunc(x.list, func(f *Interface) bool {
		switch {
		case len(f.Only) > 0:
			return slices.Contains(f.Only, site)
		case f.Role == model.RoleFirewall && n.sites[n.codes[site]].walled():
			return slices.Contains(n.sites[n.codes[site]].Gateways, x.Site)
		}
		return f.Role.Entry() && x.Site == site
	})
}

// cloudEdge is an edge router of a cloud, and the port of the hub that leads to it.
type cloudEdge struct {
	*Router
	port string
}

// edgeAt is the edge router of a cloud at a data center.
func (s *Site) edgeAt(center *Site) (cloudEdge, bool) {
	if e, ok := s.edges[center]; ok {
		return e, true
	}
	return cloudEdge{s.cloudEdge, "cloud"}, s.home == center
}

func isCenter(word string) bool { return strings.HasPrefix(word, "DC") }

// routes checks the data centers that a flow names on its way.
func (n *Network) routes(from, to *End, via []string) error {
	route := slices.DeleteFunc(slices.Clone(via), func(word string) bool { _, other := ways[word]; return other })
	if len(route) == 0 || len(route) == 1 && !isCenter(route[0]) { // that word is none at all
		return nil
	}
	if n.sites["POOL1"] == nil {
		return errors.New("a way over data centers needs ways = true under [network]")
	}
	for i, word := range route {
		if center := i%2 == 0; center != isCenter(word) || center && n.sites[word] == nil || !center && i == len(route)-1 {
			return fmt.Errorf("the way %q is none. Between two data centers it needs the network: servers, wan or cloud", strings.Join(route, " "))
		}
		if word != overCloud {
			continue
		}
		for _, code := range []string{route[i-1], route[i+1]} {
			if _, ok := n.Clouds[0].edgeAt(n.sites[code]); !ok {
				return fmt.Errorf("the cloud has no edge router at %s", code)
			}
		}
	}
	first, last := n.sites[route[0]], n.sites[route[len(route)-1]]
	return errors.Join(from.reaches(first), to.reaches(last))
}

// reaches says why no packet goes from an end to a data center, or back, without another one in between.
func (e *End) reaches(center *Site) error {
	switch {
	case e.at == nil:
		return nil
	case e.at.Kind == model.FieldSite && !e.at.walled():
		if e.at.edge == nil || e.at.core != nil || e.at.tunnel {
			return fmt.Errorf("a way over data centers begins and ends at a site with an edge router alone, and not at %s", e.at.Code)
		}
		return nil
	case e.at.walled() && !slices.Contains(e.at.Gateways, center.ID):
		return fmt.Errorf("%s does not lie behind the firewall of %s", e.at.Code, center.Code)
	case e.at.cloudEdge != nil:
		if _, ok := e.at.edgeAt(center); !ok {
			return fmt.Errorf("%s has no edge router at %s", e.at.Code, center.Code)
		}
	}
	return nil // the servers of each center are on the one network
}

// across goes over the data centers that the flow names. A packet counts where it comes in first. One of a server counts at the last router of the server
// network that it crosses right away: the routers before it hand it on there.
func (w *walk) across(from, to *Site) []Hop {
	route := w.via.Route
	at := w.n.sites[route[0]]
	w.into(from, to, at)
	for i := 1; i+1 < len(route); i += 2 {
		next, own := w.n.sites[route[i+1]], from != nil && from.hub != nil && len(w.hops) == (i+1)/2
		switch route[i] {
		case overServers:
			mark := model.Kept
			if own {
				w.hops[len(w.hops)-1].Mark, mark = model.Kept, model.Counted
			}
			w.leave(at.hub.ifs["hosts"], next.hub.ifs["hosts"])
			w.enter(next.hub.ifs["hosts"], mark)
		case overWAN:
			w.leave(at.hub.ifs["wan"], next.hub.ifs["wan"])
			w.enter(next.hub.ifs["wan"], model.Kept)
		case overCloud:
			w.toCloud(w.n.Clouds[0], at)
			w.fromCloud(w.n.Clouds[0], next, model.Kept)
		}
		at = next
	}
	switch {
	case to != nil && to.cloudEdge != nil:
		w.toCloud(to, at)
	case to != nil && to.Kind == model.FieldSite && !to.walled():
		w.toField(at.hub, to)
	default:
		w.finish(at, to)
	}
	return w.hops
}

// into goes from the source to the hub of the first data center.
func (w *walk) into(from, to, at *Site) {
	switch {
	case from == nil:
		w.fromOutside(at)
	case from.walled():
		if w.via.Public != nil && w.via.Public.Zone.Site == at.ID { // its firewall translates it at once
			w.dst = w.via.Server
		}
		mark := model.Counted
		if d := w.dst.Zone; d.Scope == model.ScopeFirewallNAT && d.Site != at.ID && slices.Contains(from.Gateways, d.Site) {
			mark = model.Kept // the firewall there turns it back
			w.later = true
		}
		w.enter(at.inside.ifs["firewall"], mark)
		w.leave(at.inside.ifs["hub"], at.hub.ifs["inside"])
		w.enter(at.hub.ifs["inside"], model.Kept)
	case from.cloudEdge != nil:
		w.fromCloud(from, at, model.Counted)
	case from.Kind == model.FieldSite:
		w.enter(from.edge.lan(w.src), model.Counted)
		w.leave(from.edge.ifs["wan"], at.hub.ifs["wan"])
		w.enter(at.hub.ifs["wan"], model.Kept)
	default: // the hub of any center can be the way out of a server
		w.enter(at.hub.ifs["hosts"], model.Counted)
	}
}

func (w *walk) toCloud(cloud, at *Site) {
	e, _ := cloud.edgeAt(at)
	w.leave(at.hub.ifs[e.port], e.ifs["hub"])
	w.enter(e.ifs["hub"], model.Kept)
	w.leave(e.ifs["cloud"], nil)
}

func (w *walk) fromCloud(cloud, at *Site, mark model.Mark) {
	e, _ := cloud.edgeAt(at)
	w.enter(e.ifs["cloud"], mark)
	w.leave(e.ifs["hub"], at.hub.ifs[e.port])
	w.enter(at.hub.ifs[e.port], model.Kept)
}
