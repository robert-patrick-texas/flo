// Package path puts the routers that saw a conversation, or the traffic of two sites, in the order in which it passed them. It
// says where the two directions differ and when a route changed. It asks the database nothing: package query gives it what each
// router saw.
//
// A record names no path. The order comes from what the records and the settings do say: the next hop, the interface where
// flo counts the traffic, and the sites and roles of the interfaces. A way says in words what its order rests on.
package path

import (
	"cmp"
	"net/netip"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// Sight is what one router saw of one direction: what arrived by one interface, left by another one, and went to one next hop.
type Sight struct {
	Router  uint32
	In, Out Port
	Next    netip.Addr // not valid: the router sent none
	Bytes   uint64
	Counted bool // here it entered the network
}

// Port is an interface of the settings, or an index that they do not know. Then ID is 0.
type Port struct{ ID, Index uint32 }

// Hop is one place of a way. A router can have several, such as one that sends traffic to the firewall and gets it back.
type Hop struct {
	Router  uint32
	In, Out Port
	Bytes   uint64
	Share   float64 // of the busiest hop
	Sure    bool    // false: its place is a guess
}

// Way is one direction.
type Way struct {
	Hops     []Hop
	Routers  []uint32 // those that carried a part worth the name, sorted: see carriers
	Inferred string
}

// MaxHops is how many places a way shows, those with the most traffic. contract/openapi/path.yaml has the same number.
const MaxHops = 20

// Network is what the order needs of the settings.
type Network struct {
	routers    map[uint32]*model.Router
	interfaces map[uint32]*model.Interface
	owners     map[netip.Addr][]*model.Interface // by address. A shared one has several
}

// New reads the settings. Nobody changes them while the Network is in use.
func New(s *model.Settings) *Network {
	n := &Network{routers: map[uint32]*model.Router{}, interfaces: map[uint32]*model.Interface{}, owners: map[netip.Addr][]*model.Interface{}}
	for i := range s.Routers {
		n.routers[s.Routers[i].ID] = &s.Routers[i]
	}
	for i := range s.Interfaces {
		x := &s.Interfaces[i]
		n.interfaces[x.ID] = x
		for _, a := range x.Addresses {
			a = model.PlainAddress(a)
			n.owners[a] = append(n.owners[a], x)
		}
	}
	return n
}

func (n *Network) site(router uint32) uint32 {
	if r := n.routers[router]; r != nil {
		return r.Site
	}
	return 0
}

func (n *Network) role(p Port) model.Role {
	if x := n.interfaces[p.ID]; x != nil {
		return x.Role
	}
	return model.RoleNotSet
}

// stage is the part of the way that a hop belongs to, by its interfaces and its site. The lower one comes first.
type stage int

const (
	before  stage = iota // outside the firewall, on the way in
	entry                // where the traffic entered the network
	atStart              // another router of the site that sends
	between
	atEnd // a router of the site that receives
	exit  // it goes to the hosts there, or out by the firewall
	after // outside the firewall, on the way out
)

// fixed says that such a hop has its place by what flo knows of its interfaces.
func (s stage) fixed() bool { return s != atStart && s != between && s != atEnd }

// node is a hop while its place is looked for.
type node struct {
	Hop
	stage    stage
	counted  bool
	nexts    []netip.Addr
	from     []*node // hops that name this one as their next hop
	part     *node   // the first one of those that hang together: root
	loop     bool
	hasPlace bool
}

func (x *node) root() *node {
	for x.part != x {
		x = x.part
	}
	return x
}

// Way orders what the routers saw of one direction. from and to are the sites of the two ends: none for an end outside.
func (n *Network) Way(sights []Sight, from, to []uint32) Way {
	nodes := n.nodes(sights, from, to)
	w := Way{Routers: carriers(nodes)}
	cut := max(0, len(nodes)-MaxHops)
	nodes = nodes[:len(nodes)-cut]
	links := n.link(nodes)
	order := n.inOrder(nodes)
	sure(order)
	for _, x := range order {
		x.Share = float64(x.Bytes) / float64(max(nodes[0].Bytes, 1))
		w.Hops = append(w.Hops, x.Hop)
	}
	w.Inferred = n.words(order, links, cut)
	return w
}

// nodes joins the sights of one pair of interfaces, the busiest first.
func (n *Network) nodes(sights []Sight, from, to []uint32) []*node {
	type key struct {
		router  uint32
		in, out Port
	}
	found := map[key]*node{}
	var out []*node
	for _, s := range sights {
		k := key{s.Router, s.In, s.Out}
		x := found[k]
		if x == nil {
			x = &node{Hop: Hop{Router: s.Router, In: s.In, Out: s.Out}}
			x.part = x
			found[k], out = x, append(out, x)
		}
		x.Bytes += s.Bytes
		x.counted = x.counted || s.Counted
		if s.Next.IsValid() && !s.Next.IsUnspecified() && !slices.Contains(x.nexts, s.Next) {
			x.nexts = append(x.nexts, s.Next)
		}
	}
	for _, x := range out {
		x.stage = n.stageOf(x, from, to)
	}
	slices.SortFunc(out, func(a, b *node) int {
		return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.Router, b.Router), cmp.Compare(a.In.ID, b.In.ID), cmp.Compare(a.Out.ID, b.Out.ID), cmp.Compare(a.In.Index, b.In.Index), cmp.Compare(a.Out.Index, b.Out.Index))
	})
	return out
}

func (n *Network) stageOf(x *node, from, to []uint32) stage {
	in, out, site := n.role(x.In), n.role(x.Out), n.site(x.Router)
	outside := in == model.RoleOutside || out == model.RoleOutside
	starts, ends := slices.Contains(from, site), slices.Contains(to, site)
	switch {
	case outside && len(from) == 0:
		return before
	case outside && len(to) == 0:
		return after
	case ends && !starts && (out == model.RoleHosts || out == model.RoleCloud), len(to) == 0 && out == model.RoleFirewall:
		return exit
	case x.counted:
		return entry
	case starts:
		return atStart
	case ends:
		return atEnd
	}
	return between
}

// carriers are the routers that a direction belongs to: each saw at least a twentieth of what the busiest one saw. So a few
// packets that went another way do not make it another route.
func carriers(nodes []*node) []uint32 {
	sum := map[uint32]uint64{}
	for _, x := range nodes {
		sum[x.Router] += x.Bytes
	}
	return worth(sum, Part)
}

// Part is the smallest share of the busiest router with which a router belongs to a way: one of so many.
const Part = 20

func worth(sum map[uint32]uint64, part uint64) []uint32 {
	most := uint64(0)
	for _, b := range sum {
		most = max(most, b)
	}
	var out []uint32
	for id, b := range sum {
		if b > 0 && b >= most/part {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// link finds for each hop those to which it sent the traffic. It gives how many it found.
func (n *Network) link(nodes []*node) (links int) {
	for _, x := range nodes {
		for _, next := range x.nexts {
			for _, y := range n.targets(x, next, nodes) {
				if !slices.Contains(y.from, x) {
					y.from = append(y.from, x)
					links++
				}
				if a, b := x.root(), y.root(); a != b {
					b.part = a
				}
			}
		}
	}
	return links
}

// targets are the hops that got the traffic by an interface with this address. A next hop can also be an address of the router
// itself, such as that of a loopback: then it is every hop of that router.
func (n *Network) targets(x *node, next netip.Addr, nodes []*node) (out []*node) {
	next = model.PlainAddress(next)
	owners := n.owners[next]
	for _, y := range nodes {
		if y.Router != x.Router && slices.ContainsFunc(owners, func(o *model.Interface) bool { return o.ID == y.In.ID }) && n.oneLink(x, y, next) {
			out = append(out, y)
		}
	}
	if len(out) > 0 || next.IsLinkLocalUnicast() {
		return out
	}
	for _, y := range nodes {
		if y.Router != x.Router && slices.ContainsFunc(owners, func(o *model.Interface) bool { return o.Router == y.Router }) {
			out = append(out, y)
		}
	}
	return out
}

// oneLink says whether two hops can be the two ends of one link. Only a link-local address leaves a doubt: another router far away
// can have the same one. Both ends of a link have one role, and only a WAN or a tunnel leads to another site.
func (n *Network) oneLink(x, y *node, next netip.Addr) bool {
	if !next.IsLinkLocalUnicast() {
		return true
	}
	role := n.role(x.Out)
	return role == n.role(y.In) && (role == model.RoleWAN || role == model.RoleTunnel || n.site(x.Router) == n.site(y.Router))
}

// depth orders hops of one site without a next hop: from the Internet and the firewall inward, and on the way out the other way
// round.
func (n *Network) depth(x *node) int {
	inward := func(r model.Role) int {
		switch r {
		case model.RoleOutside:
			return 0
		case model.RoleFirewall, model.RoleWAN:
			return 1
		}
		return 2
	}
	if x.stage == atStart {
		return -inward(n.role(x.Out))
	}
	return inward(n.role(x.In))
}

// inOrder places a hop only after those that lead to it, and next to them where it can. Else the one with the lowest stage comes
// first, and of those one that does not lead to the end yet, then by depth, then the one with the most traffic. Traffic that went
// in a circle has no first one: then the stage alone decides.
func (n *Network) inOrder(nodes []*node) []*node {
	starts, ends := map[*node]bool{}, map[*node]bool{}
	for _, x := range nodes {
		starts[x.root()] = starts[x.root()] || x.stage <= entry
		ends[x.root()] = ends[x.root()] || x.stage >= exit
	}
	late := func(x *node) int {
		if ends[x.root()] && !starts[x.root()] {
			return 1
		}
		return 0
	}
	nodes = slices.Clone(nodes)
	slices.SortStableFunc(nodes, func(a, b *node) int {
		return cmp.Or(cmp.Compare(a.stage, b.stage), cmp.Compare(late(a), late(b)), cmp.Compare(n.depth(a), n.depth(b)))
	})
	ready := func(x *node) bool {
		return !x.hasPlace && !slices.ContainsFunc(x.from, func(y *node) bool { return !y.hasPlace })
	}
	out := make([]*node, 0, len(nodes))
	for len(out) < len(nodes) {
		at := -1
		if len(out) > 0 {
			at = slices.IndexFunc(nodes, func(x *node) bool { return ready(x) && x.stage < exit && slices.Contains(x.from, out[len(out)-1]) })
		}
		if at < 0 {
			at = slices.IndexFunc(nodes, ready)
		}
		if at < 0 {
			at = slices.IndexFunc(nodes, func(x *node) bool { return !x.hasPlace })
			nodes[at].loop = true
		}
		nodes[at].hasPlace = true
		out = append(out, nodes[at])
	}
	return out
}

// sure marks the hops whose place is no guess: those that hang together with one of a fixed place. The others came in between.
// When all of those hang together too, and nothing else stands between the fixed ones, there is only one order.
func sure(nodes []*node) {
	held, loose, middle := map[*node]bool{}, map[*node]bool{}, false
	for _, x := range nodes {
		if x.stage.fixed() {
			held[x.root()] = true
		}
	}
	for _, x := range nodes {
		if !held[x.root()] {
			loose[x.root()] = true
		} else if !x.stage.fixed() {
			middle = true
		}
	}
	for _, x := range nodes {
		x.Sure = !x.loop && (held[x.root()] || len(loose) == 1 && !middle)
	}
}
