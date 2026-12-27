package api

import (
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// TestTheGraphOfAHost holds the graph against the totals of the same hosts, over a real flow database.
func TestTheGraphOfAHost(t *testing.T) {
	w := newWorld(t)
	const pc, second, server, outside = "198.18.1.10", "198.18.2.10", "198.18.3.10", "203.0.113.70"
	w.carry(
		flow{pc, server, "S01 hosts", 443, 90000}, flow{server, pc, "DC1 hosts", 50000, 6000}, flow{pc, server, "DC1 wan", 443, 90000}, // the hub sees it too, and counts nothing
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
