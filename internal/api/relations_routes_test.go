package api

import (
	"cmp"
	"slices"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// TestTheGraphOfAHost holds the graph against the totals of the same hosts, over a real flow database.
func TestTheGraphOfAHost(t *testing.T) {
	w := newWorld(t)
	const pc, second, server, outside = "198.18.1.10", "198.18.2.10", "198.18.3.10", "203.0.113.70"
	w.carry(
		flow{pc, server, "S01 hosts", 443, 90000}, flow{server, pc, "DC1 hosts", 50000, 6000}, flow{pc, server, "DC1 wan", 443, 90000}, flow{server, pc, "S01 wan", 50000, 6000}, // both ends see it, and one counts it
		flow{second, server, "S02 hosts", 443, 1000}, flow{pc, second, "S01 hosts", 445, 500}, flow{pc, outside, "S01 hosts", 443, 70})
	hour := apitypes.TimeRange{Last: "3h"}
	for _, who := range []person{w.reader, w.operator} {
		g := made[apitypes.Graph](w.bench, who, "POST", "/relations/graph", apitypes.GraphQuery{Open: []string{pc, server}, Time: hour})
		want := map[string]float64{pc: 96570, server: 97000, second: 1500, outside: 70}
		if len(g.Nodes) != 4 || len(g.Links) != 4 || g.Info.Resolution != "records" {
			t.Fatalf("%+v", g)
		}
		for _, n := range g.Nodes {
			total := made[apitypes.Answer](w.bench, who, "POST", "/query", apitypes.Query{View: "counted", Kind: "total", Time: hour, Selection: []apitypes.Term{{Field: "near.host", Values: []string{n.Id}}}})
			if n.Bytes != want[n.Id] || n.Open && *total.Total.In+*total.Total.Out != n.Bytes {
				t.Errorf("%s has %v in the graph, and %v + %v alone", n.Id, n.Bytes, *total.Total.In, *total.Total.Out)
			}
		}
		if n := g.Nodes[1]; n.Id != server || n.Site.Name != "DC1" || n.Role != "server" {
			t.Errorf("%+v", n)
		}
		if l := g.Links[0]; l.From != pc || l.To != server || *l.Sent != 90000 || *l.Received != 6000 || l.Initiator != "from" {
			t.Errorf("%+v", l)
		}
	}
	graphWithASelection(t, w, pc, server)
	if n := w.count("SELECT count(*) FROM search_log WHERE text LIKE 'near.host:198.18.1.10,198.18.3.10%'"); n == 0 {
		t.Error("no search names the opened hosts")
	}
	if r := w.send(w.reader, "POST", "/relations/graph", apitypes.GraphQuery{Open: []string{pc}, Time: hour, Selection: []apitypes.Term{{Field: "class", Values: []string{"threat"}}}}); r.status != 403 {
		t.Errorf("a reader asks for threats: %d %s", r.status, r.code())
	}
	if r := w.send(w.reader, "POST", "/relations/graph", apitypes.GraphQuery{Open: []string{"s01-ws-025"}, Time: hour}); r.status != 400 {
		t.Errorf("a name in place of an address: %d", r.status)
	}
}

// graphWithASelection: the server is in a data center. What it shares with a host of S01 stays the same, whichever end the selection is
// about, and whatever interface of a router it passed.
func graphWithASelection(t *testing.T, w *world, pc, server string) {
	t.Helper()
	all := map[string]float64{"its own site at the far end": 97000} // S02 sent it 1000
	for name, terms := range map[string][]apitypes.Term{
		"the site of the other end":   {{Field: "site", Values: []string{text(w.site["S01"])}}},
		"its own site at the far end": {{Field: "far.site", Values: []string{text(w.site["DC1"])}}},
		"a router at the far side":    {{Field: "router", Values: []string{text(w.router["S01"])}}},
	} {
		for _, open := range [][]string{{server}, {pc, server}} {
			g := made[apitypes.Graph](w.bench, w.reader, "POST", "/relations/graph", apitypes.GraphQuery{Open: open, Selection: terms, Time: apitypes.TimeRange{Last: "3h"}})
			i := slices.IndexFunc(g.Links, func(l apitypes.GraphLink) bool {
				return l.From == server && l.To == pc || l.From == pc && l.To == server
			})
			if i < 0 {
				t.Errorf("%s, %v: %+v", name, open, g)
				continue
			}
			l := g.Links[i]
			sent, received := *l.Sent, *l.Received
			if l.From == server {
				sent, received = received, sent
			}
			if sent != 90000 || received != 6000 {
				t.Errorf("%s, %v: the host sent %v and received %v", name, open, sent, received)
			}
			for _, n := range g.Nodes {
				if n.Id == server && (n.Bytes != cmp.Or(all[name], 96000) || n.More != 0) || n.Bytes < 0 || n.More < 0 || n.Role == "rest" {
					t.Errorf("%s, %v: %+v", name, open, n)
				}
			}
		}
	}
}

// TestTheHostPairsOfAHost: nothing is counted here yet, so the flow records answer. internal/query holds the table against them.
func TestTheHostPairsOfAHost(t *testing.T) {
	w := newWorld(t)
	const pc, server, outside = "198.18.1.10", "198.18.3.10", "203.0.113.70"
	w.carry(flow{pc, server, "S01 hosts", 443, 90000}, flow{server, pc, "DC1 hosts", 50000, 6000}, flow{pc, server, "DC1 wan", 443, 90000}, flow{pc, outside, "S01 hosts", 443, 70})
	near := []apitypes.Term{{Field: "near.host", Values: []string{pc}}}
	for _, who := range []person{w.reader, w.operator} {
		with, in := map[string]float64{}, apitypes.HostPairsQuery{Selection: near, Time: apitypes.TimeRange{Last: "3h"}, Limit: 1}
		for in.Limit > 0 {
			a := made[apitypes.HostPairs](w.bench, who, "POST", "/relations/pairs", in)
			if a.Total != 3 || len(a.Items) != 1 || a.Info.Resolution != "records" {
				t.Fatalf("%+v", a)
			}
			x := a.Items[0]
			other := x.Server
			if other.Id == pc {
				other = x.Client
			}
			if with[other.Id] += x.Sent + x.Received; x.Hours != 1 || other.Id == server && other.Site.Name != "DC1" {
				t.Errorf("%+v", x)
			}
			if in.Cursor = a.Next; in.Cursor == "" {
				break
			}
		}
		if len(with) != 2 || with[server] != 96000 || with[outside] != 70 {
			t.Errorf("%v", with)
		}
	}
	if r := w.send(w.reader, "POST", "/relations/pairs", apitypes.HostPairsQuery{Time: apitypes.TimeRange{Last: "3h"}, Selection: []apitypes.Term{{Field: "class", Values: []string{"threat"}}}}); r.status != 403 {
		t.Errorf("a reader asks for threats: %d %s", r.status, r.code())
	}
	if n := w.count("SELECT count(*) FROM search_log WHERE text LIKE 'near.host:198.18.1.10%'"); n == 0 {
		t.Error("no search names the host")
	}
}
