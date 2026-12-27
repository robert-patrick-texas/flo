package relations

import (
	"cmp"
	"slices"
	"strconv"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// graph puts together what the answers say.
type graph struct {
	open   []string
	stars  []star
	places map[string]place
	nodes  map[string]*apitypes.GraphNode
	links  []apitypes.GraphLink
	begun  map[string][2]float64 // by host: the bytes that it started, and those that others started with it
}

// place is what is known of a host beside its traffic.
type place struct {
	name string
	site apitypes.Ref
}

// The columns of the rows about a host. Those of an opened host end with the site.
const (
	columnSite = 1 + iota
	columnApp
	columnStarted
)

// learn keeps the name and the site of the hosts in the first column. What is known already stays: the question about the
// opened hosts comes first. One that shares traffic with other opened hosts alone shows there as their neighbor only.
func (g *graph) learn(rows []model.Row) {
	for id, rows := range byHost(rows) {
		if _, known := g.places[id]; !known {
			site, _ := largest(rows, columnSite)
			g.places[id] = place{rows[0].Key[0].Name, refOf("site", site)}
		}
	}
}

func refOf(kind string, k apitypes.Key) apitypes.Ref {
	return apitypes.Ref{Kind: kind, Id: k.Id, Name: k.Name, Detail: k.Detail}
}

func byHost(rows []model.Row) map[string][]model.Row {
	out := map[string][]model.Row{}
	for _, r := range rows {
		out[r.Key[0].Id] = append(out[r.Key[0].Id], r)
	}
	return out
}

// largest gives the value of a column with most of the bytes, and its share of them.
func largest(rows []model.Row, column int) (best apitypes.Key, share float64) {
	sums, all, top := map[string]float64{}, 0.0, -1.0
	for _, r := range rows {
		k := r.Key[column]
		sums[k.Id] += both(r)
		all += both(r)
		if sums[k.Id] > top {
			best, top = k, sums[k.Id]
		}
	}
	if all == 0 {
		return best, 0
	}
	return best, top / all
}

// both adds the two ways of a row, as far as they are known.
func both(r model.Row) (sum float64) {
	for _, v := range []*float64{r.In, r.Out} {
		if v != nil {
			sum += *v
		}
	}
	return sum
}

// draw gives the opened hosts first, then their neighbors, the largest first, and what was cut at the end.
func (g *graph) draw() *apitypes.Graph {
	g.nodes, g.begun = map[string]*apitypes.GraphNode{}, map[string][2]float64{}
	for i, id := range g.open {
		n := &apitypes.GraphNode{Id: id, Open: true}
		if g.nodes[id] = n; i < len(g.stars) {
			n.Bytes, n.More = both(g.stars[i].near.Total), g.stars[i].near.Rest.Count
			g.learn(g.stars[i].parts)
		}
	}
	rest := g.join()
	for _, l := range g.links {
		if n := g.nodes[l.To]; n == nil {
			g.nodes[l.To] = &apitypes.GraphNode{Id: l.To, Bytes: l.Bytes}
		} else if !n.Open {
			n.Bytes += l.Bytes
		}
	}
	out := &apitypes.Graph{Nodes: []apitypes.GraphNode{}, Links: append([]apitypes.GraphLink{}, g.links...)}
	for id, n := range g.nodes {
		n.Name, n.Site, n.Role = cmp.Or(g.places[id].name, id), g.places[id].site, g.roleOf(id)
		out.Nodes = append(out.Nodes, *n)
	}
	place := func(n apitypes.GraphNode) int { // of an opened host in the question
		if i := slices.Index(g.open, n.Id); i >= 0 {
			return i
		}
		return len(g.open)
	}
	slices.SortFunc(out.Nodes, func(a, b apitypes.GraphNode) int {
		return cmp.Or(cmp.Compare(place(a), place(b)), cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.Id, b.Id))
	})
	for _, l := range rest {
		more := g.nodes[l.From].More
		out.Nodes = append(out.Nodes, apitypes.GraphNode{Id: l.To, Name: strconv.FormatInt(more, 10) + " more", Role: apitypes.GraphNodeRoleRest, More: more, Bytes: l.Bytes})
		out.Links = append(out.Links, l)
	}
	return out
}

// join makes the links, and gives the rest of each opened host. What two opened hosts share comes from both, and is one link.
// The one that has the other among what was cut has it there no longer.
func (g *graph) join() (rest []apitypes.GraphLink) {
	type pair struct{ from, to string }
	shown, left := map[pair]bool{}, make([]apitypes.GraphLink, len(g.stars))
	for i, s := range g.stars {
		r := s.near.Rest.Row
		left[i] = apitypes.GraphLink{From: g.open[i], To: "rest/" + g.open[i], Bytes: both(r), Sent: r.Out, Received: r.In, Initiator: apitypes.GraphLinkInitiatorUnknown}
		parts := byHost(s.parts)
		for _, r := range s.near.Rows {
			l := linkOf(g.open[i], r, parts[r.Key[0].Id])
			if shown[pair{l.From, l.To}] = true; !shown[pair{l.To, l.From}] || l.From == l.To {
				g.links = append(g.links, l)
				g.count(l, parts[l.To])
			}
		}
	}
	for _, l := range g.links {
		if i := slices.Index(g.open, l.To); i >= 0 && !shown[pair{l.To, l.From}] {
			g.nodes[l.To].More--
			left[i].Bytes -= l.Bytes
			left[i].Sent, left[i].Received = less(left[i].Sent, l.Received), less(left[i].Received, l.Sent)
		}
	}
	return slices.DeleteFunc(left, func(l apitypes.GraphLink) bool { return g.nodes[l.From].More == 0 })
}

// less takes b away. What is not known stays so.
func less(a, b *float64) *float64 {
	if a == nil || b == nil {
		return a
	}
	return new(*a - *b)
}

// linkOf is what an opened host shares with one neighbor. parts are its rows by site, application and who started it.
func linkOf(from string, r model.Row, parts []model.Row) apitypes.GraphLink {
	l := apitypes.GraphLink{From: from, To: r.Key[0].Id, Bytes: both(r), Sent: r.Out, Received: r.In, Initiator: apitypes.GraphLinkInitiatorUnknown}
	if len(parts) == 0 {
		return l
	}
	app, _ := largest(parts, columnApp)
	l.Category, l.Slot = refOf("category", app), app.Slot
	switch who, share := largest(parts, columnStarted); {
	case share <= 0.5:
	case who.Id == "near":
		l.Initiator = apitypes.GraphLinkInitiatorFrom
	case who.Id == "far":
		l.Initiator = apitypes.GraphLinkInitiatorTo
	}
	return l
}

// count adds up what each end of a link started.
func (g *graph) count(l apitypes.GraphLink, parts []model.Row) {
	add := func(client, server string, bytes float64) {
		c := g.begun[client]
		c[0] += bytes
		g.begun[client] = c
		s := g.begun[server]
		s[1] += bytes
		g.begun[server] = s
	}
	for _, p := range parts {
		switch p.Key[columnStarted].Id {
		case "near":
			add(l.From, l.To, both(p))
		case "far":
			add(l.To, l.From, both(p))
		}
	}
}

// clear is the part of the traffic from which on one side is what a host is. A server looks names up too.
const clear = 0.9

func (g *graph) roleOf(id string) apitypes.GraphNodeRole {
	n := g.begun[id]
	switch all := n[0] + n[1]; {
	case all == 0:
		return apitypes.GraphNodeRoleUnknown
	case n[0] >= clear*all:
		return apitypes.GraphNodeRoleClient
	case n[1] >= clear*all:
		return apitypes.GraphNodeRoleServer
	}
	return apitypes.GraphNodeRoleBoth
}
