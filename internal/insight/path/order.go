package path

import (
	"cmp"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// fixed says that such a hop has its place by what flo knows of its interfaces.
func (s stage) fixed() bool { return s != atStart && s != between && s != atEnd }

// depth orders hops of one stage without a next hop: from the Internet and the firewall inward, and on the way out the other way
// round. Where traffic enters, a router that passes it on over the LAN of the hosts stands before the one that sends it away.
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
	switch {
	case x.stage == atStart:
		return -inward(n.role(x.Out))
	case x.stage == entry && n.role(x.Out) == model.RoleHosts:
		return 0
	case x.stage == entry:
		return 1
	}
	return inward(n.role(x.In))
}

// inOrder places a hop only after those that lead to it. First come the places where the traffic entered and those that
// got it from there, then each hop next to one that leads to it where it can. Else the one with the lowest stage comes first, then by depth, then the one with the most
// traffic. Traffic that went in a circle has no first one: then the stage alone decides.
func (n *Network) inOrder(nodes []*node) []*node {
	nodes = slices.Clone(nodes)
	slices.SortStableFunc(nodes, func(a, b *node) int {
		return cmp.Or(cmp.Compare(a.stage, b.stage), cmp.Compare(n.depth(a), n.depth(b)))
	})
	ready := func(x *node) bool {
		return !x.hasPlace && !slices.ContainsFunc(x.from, func(y *node) bool { return !y.hasPlace })
	}
	out := make([]*node, 0, len(nodes))
	for len(out) < len(nodes) {
		at := slices.IndexFunc(nodes, func(x *node) bool { return ready(x) && x.stage <= entry })
		if at < 0 && len(out) > 0 {
			last := out[len(out)-1]
			at = slices.IndexFunc(nodes, func(x *node) bool {
				return ready(x) && x.stage < exit && slices.ContainsFunc(x.from, func(y *node) bool { return y == last || y.stage <= entry })
			})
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

// judge says which places are a guess, and which hops stand beside the one before.
func (n *Network) judge(order []*node) {
	anchored(order)
	starts, ends := map[*node]bool{}, map[*node]bool{}
	for _, x := range order {
		x.ahead = map[*node]bool{}
		x.climb(x.ahead)
		starts[x.root()] = starts[x.root()] || x.stage <= entry
		ends[x.root()] = ends[x.root()] || x.stage >= exit
	}
	// told says that the first one stands before the second one by more than their traffic: by next hops, by their interfaces, or
	// because one hangs together with the beginning of the way and the other one with its end.
	told := func(a, b *node) bool {
		first, last := a.root(), b.root()
		return b.ahead[a] || a.stage != b.stage || a.stage.fixed() && n.depth(a) != n.depth(b) || starts[first] && !ends[first] && ends[last] && !starts[last]
	}
	var guess []*node
	for i, b := range order {
		for _, a := range order[:i] {
			if a.Sure && b.Sure && !told(a, b) && !n.apart(a, b, order) {
				guess = append(guess, a, b)
			}
		}
	}
	for _, x := range guess {
		x.Sure = false
	}
	for i, x := range order[min(len(order), 1):] {
		x.Beside = x.Sure && order[i].Sure && n.apart(order[i], x, order)
	}
}

// climb collects the hops that lead to this one.
func (x *node) climb(found map[*node]bool) {
	for _, y := range x.from {
		if !found[y] {
			found[y] = true
			y.climb(found)
		}
	}
}

// apart says that no packet crossed both hops. A packet enters the network once and leaves it once. And two hops that got the traffic
// from one hop, or sent it to one, and do not lead to each other, share it.
func (n *Network) apart(a, b *node, all []*node) bool {
	if a.stage != b.stage || a.ahead[b] || b.ahead[a] {
		return false
	}
	return n.door(a) && n.door(b) || slices.ContainsFunc(a.from, func(x *node) bool { return slices.Contains(b.from, x) }) ||
		slices.ContainsFunc(all, func(x *node) bool { return slices.Contains(x.from, a) && slices.Contains(x.from, b) })
}

// door says that a packet crosses only one hop such as this one. The LAN of the hosts is no door: another router can get the packet
// from there.
func (n *Network) door(x *node) bool {
	in, out := n.role(x.In), n.role(x.Out)
	switch x.stage {
	case before:
		return in == model.RoleOutside
	case entry:
		return out != model.RoleHosts
	case exit:
		return in != model.RoleHosts
	case after:
		return out == model.RoleOutside
	}
	return false
}

// anchored marks the hops that hang together with one of a fixed place. The others came in between. When all of those hang together
// too, and nothing else stands between the fixed ones, there is only one order.
func anchored(nodes []*node) {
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
