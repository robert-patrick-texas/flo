package relations

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

// flow is what one host sent to another one. The side that began is the source, the destination, or unknown.
type flow struct {
	src, dst string
	app      string
	began    string // src, dst or ""
	bytes    float64
}

// desk answers from a list of flows, as internal/query does from the records. Its own tests hold that one against the selection.
type desk struct {
	flows []flow
	fail  error
	asked []query.NeighborsQuery
}

var hour = model.TimeRange{From: time.Date(2026, 12, 26, 14, 0, 0, 0, time.UTC), To: time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC)}

func (d *desk) Parse(_ context.Context, _ model.Viewer, text string) (*model.Parsed, error) {
	return &model.Parsed{Terms: []model.Term{{Field: "router", Values: []string{text}}}}, nil
}

func (d *desk) Neighbors(_ context.Context, _ model.Viewer, in query.NeighborsQuery) ([]query.Neighbors, model.Info, error) {
	d.asked = append(d.asked, in)
	var out []query.Neighbors
	for _, h := range in.Hosts {
		out = append(out, d.of(h.String(), in.Limit))
	}
	return out, model.Info{From: hour.From, To: hour.To}, d.fail
}

// of adds up what one host has with each other one.
func (d *desk) of(host string, limit int) query.Neighbors {
	n := query.Neighbors{Shared: query.Shared{Address: host, Name: "the " + host}}
	found, apps := map[string]*query.Shared{}, map[string]map[string]float64{}
	for _, x := range d.flows {
		to, began := x.dst, map[string]bool{"src": true}
		if x.src != host {
			to, began = x.src, map[string]bool{"dst": true}
		}
		if x.src != host && x.dst != host {
			continue
		}
		if found[to] == nil {
			found[to], apps[to] = &query.Shared{Address: to, Name: "the " + to, Site: apitypes.Ref{Kind: "site", Name: "the site of " + to}}, map[string]float64{}
		}
		for _, s := range []*query.Shared{found[to], &n.Shared} {
			if x.src == host {
				s.Sent += x.bytes
			} else {
				s.Received += x.bytes
			}
			switch {
			case began[x.began]:
				s.Started += x.bytes
			case x.began != "":
				s.Answered += x.bytes
			}
		}
		if apps[to][x.app] += x.bytes; apps[to][x.app] > apps[to][found[to].App.Id] || found[to].App.Id == "" {
			found[to].App = apitypes.Ref{Kind: "category", Id: x.app}
		}
	}
	if n.Count = int64(len(found)); n.Count > 0 {
		n.Site = apitypes.Ref{Kind: "site", Name: "the site of " + host}
	}
	for _, s := range found {
		n.Largest = append(n.Largest, *s)
	}
	slices.SortFunc(n.Largest, func(a, b query.Shared) int {
		return cmp.Or(cmp.Compare(b.Sent+b.Received, a.Sent+a.Received), strings.Compare(a.Address, b.Address))
	})
	n.Largest = n.Largest[:min(limit, len(n.Largest))]
	return n
}

const (
	pc, other, server, dns = "192.0.2.25", "192.0.2.26", "198.51.100.14", "198.51.100.53"
)

func open(t *testing.T, d *desk, in apitypes.GraphQuery) *apitypes.Graph {
	t.Helper()
	in.Time = model.TimeRange{Last: "1h"}
	g, err := Graph(t.Context(), d, model.Viewer{}, in)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func lines(g *apitypes.Graph) (out []string) {
	for _, n := range g.Nodes {
		out = append(out, fmt.Sprintf("%s %s %v open=%v more=%d", n.Id, n.Role, n.Bytes, n.Open, n.More))
	}
	for _, l := range g.Links {
		out = append(out, fmt.Sprintf("%s > %s: %v + %v by %s, %s", l.From, l.To, *l.Sent, *l.Received, l.Initiator, l.Category.Id))
	}
	return out
}

func same(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func usualFlows() *desk {
	return &desk{flows: []flow{
		{pc, server, "102", "src", 100}, {server, pc, "102", "dst", 900}, {server, pc, "106", "dst", 50},
		{pc, dns, "110", "src", 10}, {dns, pc, "110", "dst", 20},
		{server, dns, "110", "src", 5}, {dns, server, "110", "dst", 5}, // both have it, and only one is open
		{other, server, "102", "src", 300},
	}}
}

func TestOneHostWithItsNeighbors(t *testing.T) {
	g := open(t, usualFlows(), apitypes.GraphQuery{Open: []string{pc}})
	same(t, lines(g),
		"192.0.2.25 client 1080 open=true more=0", "198.51.100.14 server 1050 open=false more=0", "198.51.100.53 server 30 open=false more=0",
		"192.0.2.25 > 198.51.100.14: 100 + 950 by from, 102", "192.0.2.25 > 198.51.100.53: 10 + 20 by from, 110")
	if n := g.Nodes[1]; n.Name != "the "+server || n.Site.Name != "the site of "+server || g.Nodes[0].Site.Kind != "site" || g.Links[0].Category.Kind != "category" {
		t.Errorf("%+v %+v", g.Nodes, g.Links)
	}
}

// TestTwoOpenedHosts: what the two share is one link, also when one of them has cut the other.
func TestTwoOpenedHosts(t *testing.T) {
	same(t, lines(open(t, usualFlows(), apitypes.GraphQuery{Open: []string{pc, server, pc}})),
		"192.0.2.25 client 1080 open=true more=0", "198.51.100.14 server 1360 open=true more=0", "192.0.2.26 client 300 open=false more=0", "198.51.100.53 server 40 open=false more=0",
		"192.0.2.25 > 198.51.100.14: 100 + 950 by from, 102", "192.0.2.25 > 198.51.100.53: 10 + 20 by from, 110",
		"198.51.100.14 > 192.0.2.26: 0 + 300 by to, 102", "198.51.100.14 > 198.51.100.53: 5 + 5 by from, 110")
	d := &desk{flows: []flow{{pc, server, "102", "src", 100}, {pc, dns, "110", "src", 10}, {other, dns, "110", "", 500}}}
	same(t, lines(open(t, d, apitypes.GraphQuery{Open: []string{pc, dns}, Limit: 1})),
		"192.0.2.25 client 110 open=true more=1", "198.51.100.53 unknown 510 open=true more=1", "192.0.2.26 unknown 500 open=false more=0", "198.51.100.14 server 100 open=false more=0",
		"rest/192.0.2.25 rest 10 open=false more=1", "rest/198.51.100.53 rest 10 open=false more=1",
		"192.0.2.25 > 198.51.100.14: 100 + 0 by from, 102", "198.51.100.53 > 192.0.2.26: 0 + 500 by unknown, 110",
		"192.0.2.25 > rest/192.0.2.25: 10 + 0 by unknown, ", "198.51.100.53 > rest/198.51.100.53: 0 + 10 by unknown, ")
	d.flows[1].bytes = 600 // now the name server shows the PC, and the PC does the same
	d.flows[0].bytes = 700
	same(t, lines(open(t, d, apitypes.GraphQuery{Open: []string{pc, dns}, Limit: 1})),
		"192.0.2.25 client 1300 open=true more=0", "198.51.100.53 unknown 1100 open=true more=1", "198.51.100.14 server 700 open=false more=0", "rest/198.51.100.53 rest 500 open=false more=1",
		"192.0.2.25 > 198.51.100.14: 700 + 0 by from, 102", "198.51.100.53 > 192.0.2.25: 0 + 600 by to, 110", "198.51.100.53 > rest/198.51.100.53: 0 + 500 by unknown, ")
}

// TestLinksAddUp: for any traffic and any limit the links of an opened host, with its rest, are all that it has. No link is there twice.
func TestLinksAddUp(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 7))
	host := func() string { return fmt.Sprintf("198.18.0.%d", 1+r.IntN(30)) }
	for range 200 {
		d := &desk{}
		for range 200 {
			if a, b := host(), host(); a != b {
				d.flows = append(d.flows, flow{a, b, fmt.Sprint(101 + r.IntN(5)), []string{"src", "dst", ""}[r.IntN(3)], float64(1 + r.IntN(1000))})
			}
		}
		in := apitypes.GraphQuery{Limit: int64(1 + r.IntN(12))}
		for range 1 + r.IntN(8) {
			in.Open = append(in.Open, host())
		}
		g := open(t, d, in)
		sums, counts, seen := map[string]float64{}, map[string]int64{}, map[string]bool{}
		sent, received := map[string]float64{}, map[string]float64{}
		for _, l := range g.Links {
			ends := []string{l.From, l.To}
			slices.Sort(ends)
			if id := strings.Join(ends, " "); seen[id] {
				t.Fatalf("%s is there twice", id)
			} else {
				seen[id] = true
			}
			if l.Bytes != *l.Sent+*l.Received || l.Bytes <= 0 {
				t.Fatalf("%+v", l)
			}
			sums[l.From], sums[l.To] = sums[l.From]+l.Bytes, sums[l.To]+l.Bytes
			counts[l.From], counts[l.To] = counts[l.From]+1, counts[l.To]+1
			sent[l.From], received[l.From] = sent[l.From]+*l.Sent, received[l.From]+*l.Received
			sent[l.To], received[l.To] = sent[l.To]+*l.Received, received[l.To]+*l.Sent
		}
		for _, n := range g.Nodes {
			if sums[n.Id] != n.Bytes {
				t.Fatalf("%s has %v, and its links %v: %v", n.Id, n.Bytes, sums[n.Id], lines(g))
			}
			neighbors := map[string]bool{}
			for _, x := range d.flows {
				if x.src == n.Id || x.dst == n.Id {
					neighbors[x.src+x.dst] = true
					neighbors[x.dst+x.src] = true
				}
			}
			if own := d.of(n.Id, most); n.Open && (sent[n.Id] != own.Sent || received[n.Id] != own.Received) {
				t.Fatalf("%s sent %v and received %v, and its links say %v and %v", n.Id, own.Sent, own.Received, sent[n.Id], received[n.Id])
			}
			if own := counts[n.Id] - int64(min(1, n.More)); n.Open && own+n.More != int64(len(neighbors)/2) {
				t.Fatalf("%s shows %d neighbors and %d more, of %d", n.Id, own, n.More, len(neighbors)/2)
			}
		}
	}
}

// TestRoles: what nobody knows the starter of is a part of the whole.
func TestRoles(t *testing.T) {
	for name, c := range map[string]struct {
		src, dst, unknown float64
		role              apitypes.GraphNodeRole
		started           apitypes.GraphLinkInitiator
	}{
		"it starts nine tenths":     {90, 10, 0, "client", "from"},
		"a little less":             {89, 11, 0, "both", "from"},
		"it answers nine tenths":    {10, 90, 0, "server", "to"},
		"half and half":             {50, 50, 0, "both", "unknown"},
		"a tiny part is known":      {10, 0, 1e9, "unknown", "unknown"},
		"a part that could be more": {85, 5, 10, "unknown", "from"},
		"no part could change it":   {60, 20, 20, "both", "from"},
		"more than half is known":   {0, 51, 49, "unknown", "to"},
		"half is not more":          {0, 50, 50, "unknown", "unknown"},
	} {
		d := &desk{flows: []flow{{pc, server, "102", "src", c.src}, {pc, server, "102", "dst", c.dst}, {pc, server, "102", "", c.unknown}}}
		g := open(t, d, apitypes.GraphQuery{Open: []string{pc}})
		if g.Nodes[0].Role != c.role || g.Links[0].Initiator != c.started {
			t.Errorf("%s: %s, started by %s", name, g.Nodes[0].Role, g.Links[0].Initiator)
		}
		other := map[apitypes.GraphNodeRole]apitypes.GraphNodeRole{"client": "server", "server": "client"}
		if want := cmp.Or(other[c.role], c.role); g.Nodes[1].Role != want {
			t.Errorf("%s: the neighbor is %s", name, g.Nodes[1].Role)
		}
	}
}

// TestTheQuestionOfAGraph is one, however many hosts are open.
func TestTheQuestionOfAGraph(t *testing.T) {
	d := usualFlows()
	open(t, d, apitypes.GraphQuery{Open: []string{"::ffff:" + pc, server, pc}, Selection: []model.Term{{Field: "app", Values: []string{"102"}}}, Search: "s01-wan-r01"})
	if len(d.asked) != 1 {
		t.Fatalf("%d questions", len(d.asked))
	}
	if q := d.asked[0]; q.View != apitypes.QueryViewInterface || q.Selection[0].Field != "app" || q.Search == "" || q.Time.Last != "1h" || q.Limit != usual || len(q.Hosts) != 2 {
		t.Errorf("%+v", q)
	}
	open(t, d, apitypes.GraphQuery{Open: []string{pc}, Limit: most})
	if q := d.asked[1]; q.View != apitypes.QueryViewCounted || q.Limit != most {
		t.Errorf("%+v", q)
	}
	d.fail = errors.New("this one fails")
	if _, err := Graph(t.Context(), d, model.Viewer{}, apitypes.GraphQuery{Open: []string{pc}}); !errors.Is(err, d.fail) {
		t.Errorf("an error of the question: %v", err)
	}
	var many []string
	for i := range mostOpen + 1 {
		many = append(many, fmt.Sprintf("198.18.0.%d", i))
	}
	for name, in := range map[string]apitypes.GraphQuery{"none": {}, "too many": {Open: many}, "a name": {Open: []string{"s01-ws-025"}}, "a zone": {Open: []string{"fe80::1%eth0"}}, "too long": {Open: []string{pc}, Limit: 51}} {
		var p apitypes.Problem
		if _, err := Graph(t.Context(), d, model.Viewer{}, in); !errors.As(err, &p) || p.Status != 400 {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestAQuietHost is there all the same, with nothing around it.
func TestAQuietHost(t *testing.T) {
	same(t, lines(open(t, &desk{}, apitypes.GraphQuery{Open: []string{pc}})), "192.0.2.25 unknown 0 open=true more=0")
}
