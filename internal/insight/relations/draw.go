package relations

import (
	"cmp"
	"slices"
	"strconv"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/query"
)

// pair is an opened host with one that it shows.
type pair struct{ from, to string }

// draw gives the opened hosts first, then their neighbors, the largest first, and what was cut at the end. What two opened hosts
// share comes with both, and is one link. The one that has the other among what was cut has it there no longer.
func draw(hosts []query.Neighbors) *apitypes.Graph {
	at, shown := map[string]int{}, map[pair]bool{}
	open, rest := make([]apitypes.GraphNode, len(hosts)), make([]apitypes.GraphLink, len(hosts))
	for i, h := range hosts {
		at[h.Address] = i
		open[i] = nodeOf(h.Shared)
		open[i].Open, open[i].More = true, h.Count-int64(len(h.Largest))
		left := h.Shared
		for _, n := range h.Largest {
			shown[pair{h.Address, n.Address}] = true
			left.Sent, left.Received = left.Sent-n.Sent, left.Received-n.Received
		}
		rest[i] = apitypes.GraphLink{From: h.Address, To: "rest/" + h.Address, Sent: &left.Sent, Received: &left.Received, Initiator: apitypes.GraphLinkInitiatorUnknown}
	}
	others, links := map[string]query.Shared{}, []apitypes.GraphLink{}
	for i, h := range hosts {
		for _, n := range h.Largest {
			k, opened := at[n.Address]
			if opened && k < i && shown[pair{n.Address, h.Address}] {
				continue // the link is there already
			}
			links = append(links, linkOf(h.Address, n))
			switch {
			case !opened:
				others[n.Address] = seenFrom(n, others[n.Address])
			case !shown[pair{n.Address, h.Address}]:
				open[k].More--
				*rest[k].Sent, *rest[k].Received = *rest[k].Sent-n.Received, *rest[k].Received-n.Sent
			}
		}
	}
	var neighbors []apitypes.GraphNode
	for _, n := range others {
		neighbors = append(neighbors, nodeOf(n))
	}
	slices.SortFunc(neighbors, func(a, b apitypes.GraphNode) int {
		return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.Id, b.Id))
	})
	out := &apitypes.Graph{Nodes: slices.Concat(open, neighbors), Links: links}
	for i, l := range rest {
		if more := open[i].More; more > 0 {
			l.Bytes = *l.Sent + *l.Received
			out.Nodes = append(out.Nodes, apitypes.GraphNode{Id: l.To, Name: strconv.FormatInt(more, 10) + " more", Role: apitypes.GraphNodeRoleRest, More: more, Bytes: l.Bytes})
			out.Links = append(out.Links, l)
		}
	}
	return out
}

// seenFrom adds what an opened host shares with a neighbor to what the neighbor has, seen from the neighbor.
func seenFrom(n, sum query.Shared) query.Shared {
	n.Sent, n.Received = sum.Sent+n.Received, sum.Received+n.Sent
	n.Started, n.Answered = sum.Started+n.Answered, sum.Answered+n.Started
	return n
}

func nodeOf(s query.Shared) apitypes.GraphNode {
	return apitypes.GraphNode{Id: s.Address, Name: s.Name, Site: s.Site, Role: roleOf(s), Bytes: s.Sent + s.Received}
}

// linkOf is what an opened host shares with one neighbor.
func linkOf(from string, n query.Shared) apitypes.GraphLink {
	l := apitypes.GraphLink{From: from, To: n.Address, Bytes: n.Sent + n.Received, Sent: &n.Sent, Received: &n.Received, Category: n.App, Slot: n.Slot, Initiator: apitypes.GraphLinkInitiatorUnknown}
	switch {
	case n.Started > l.Bytes/2:
		l.Initiator = apitypes.GraphLinkInitiatorFrom
	case n.Answered > l.Bytes/2:
		l.Initiator = apitypes.GraphLinkInitiatorTo
	}
	return l
}

// clear is the part of all traffic from which on one side is what a host is. A server looks names up too.
const clear = 0.9

// roleOf counts what nobody knows the starter of in the whole. While that could still make the host a client or a server, its role
// is not known.
func roleOf(s query.Shared) apitypes.GraphNodeRole {
	switch all := s.Sent + s.Received; {
	case all == 0:
		return apitypes.GraphNodeRoleUnknown
	case s.Started >= clear*all:
		return apitypes.GraphNodeRoleClient
	case s.Answered >= clear*all:
		return apitypes.GraphNodeRoleServer
	case s.Started > (1-clear)*all && s.Answered > (1-clear)*all:
		return apitypes.GraphNodeRoleBoth
	}
	return apitypes.GraphNodeRoleUnknown
}
