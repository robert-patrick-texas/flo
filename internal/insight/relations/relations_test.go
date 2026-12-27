package relations

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// flow is what one host sent to another one. The side that began is the source, the destination, or unknown.
type flow struct {
	src, dst string
	app      string
	began    string // src, dst or ""
	bytes    float64
}

// desk answers from a list of flows, by the rules of contract/query.md for a near and a far host.
type desk struct {
	model.Querier
	flows []flow
	fail  string // a host whose question fails
	slow  bool   // a question ends with its time, as in the question layer

	mu    sync.Mutex
	asked []model.Query
}

var hour = model.TimeRange{From: time.Date(2026, 12, 26, 14, 0, 0, 0, time.UTC), To: time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC)}

func (d *desk) Parse(_ context.Context, _ model.Viewer, text string) (*model.Parsed, error) {
	return &model.Parsed{Terms: []model.Term{{Field: "router", Values: []string{text}}}}, nil
}

func valuesOf(in model.Query, field string) (list []string) {
	for _, t := range in.Selection {
		if t.Field == field {
			list = append(list, t.Values...)
		}
	}
	return list
}

func (d *desk) Query(ctx context.Context, _ model.Viewer, in model.Query) (*model.Answer, error) {
	d.mu.Lock()
	d.asked = append(d.asked, in)
	d.mu.Unlock()
	near, far := valuesOf(in, "near.host"), valuesOf(in, "far.host")
	if len(near) == 1 && near[0] == d.fail {
		return nil, errors.New("this one fails")
	}
	if d.slow && len(far) == 0 && in.Time.Last == "" {
		<-ctx.Done()
		return nil, apitypes.Problem{Code: "too_slow", Status: 503}
	}
	fits := func(n, f string) bool { return slices.Contains(near, n) && (len(far) == 0 || slices.Contains(far, f)) }
	sums, total := map[string]*model.Row{}, model.Row{In: new(0.0), Out: new(0.0)}
	for _, x := range d.flows {
		out := fits(x.src, x.dst)
		if !out && !fits(x.dst, x.src) {
			continue
		}
		n, f, who := x.dst, x.src, map[string]string{"src": "far", "dst": "near", "": "unknown"}[x.began]
		if out {
			n, f, who = x.src, x.dst, map[string]string{"src": "near", "dst": "far", "": "unknown"}[x.began]
		}
		words := map[string]string{"near.host": n, "far.host": f, "near.site": "site of " + n, "far.site": "site of " + f, "app": x.app, "initiator": who, "protocol": "6"}
		var keys []apitypes.Key
		var texts []string
		for _, by := range in.GroupBy {
			keys, texts = append(keys, apitypes.Key{Id: words[by], Name: "the " + words[by]}), append(texts, words[by])
		}
		id := strings.Join(texts, "|")
		if sums[id] == nil {
			sums[id] = &model.Row{Key: keys, In: new(0.0), Out: new(0.0)}
		}
		for _, r := range []*model.Row{sums[id], &total} {
			if out {
				*r.Out += x.bytes
			} else {
				*r.In += x.bytes
			}
		}
	}
	a := &model.Answer{Total: total, Rest: apitypes.Rest{Row: model.Row{In: new(0.0), Out: new(0.0)}}, Info: model.Info{From: hour.From, To: hour.To}}
	for _, r := range sums {
		a.Rows = append(a.Rows, *r)
	}
	slices.SortFunc(a.Rows, func(x, y model.Row) int {
		return cmp.Or(cmp.Compare(both(y), both(x)), strings.Compare(x.Key[0].Id, y.Key[0].Id))
	})
	for len(a.Rows) > int(in.Limit) {
		last := a.Rows[len(a.Rows)-1]
		a.Rows, a.Rest.Count = a.Rows[:len(a.Rows)-1], a.Rest.Count+1
		*a.Rest.Row.In += *last.In
		*a.Rest.Row.Out += *last.Out
	}
	return a, nil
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
		"192.0.2.25 client 1300 open=true more=0", "198.51.100.53 server 1100 open=true more=1", "198.51.100.14 server 700 open=false more=0", "rest/198.51.100.53 rest 500 open=false more=1",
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
			if own := counts[n.Id] - int64(min(1, n.More)); n.Open && own+n.More != int64(len(neighbors)/2) {
				t.Fatalf("%s shows %d neighbors and %d more, of %d", n.Id, own, n.More, len(neighbors)/2)
			}
		}
	}
}

func TestTheQuestionsOfAGraph(t *testing.T) {
	d := usualFlows()
	open(t, d, apitypes.GraphQuery{Open: []string{"::ffff:" + pc}, Selection: []model.Term{{Field: "app", Values: []string{"102"}}}, Search: "s01-wan-r01"})
	for i, q := range d.asked {
		if q.View != apitypes.QueryViewInterface || q.Selection[0].Field != "app" || q.Search == "" || i > 0 && q.Time != hour {
			t.Errorf("%d: %+v", i, q)
		}
	}
	d.fail = server
	_, err := Graph(t.Context(), d, model.Viewer{}, apitypes.GraphQuery{Open: []string{pc, server, dns}})
	if err == nil || err.Error() != "this one fails" {
		t.Errorf("an error of one host: %v", err)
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

// TestAGraphThatTakesTooLong says so in the words of the question layer, and not as a fault of another part.
func TestAGraphThatTakesTooLong(t *testing.T) {
	d := usualFlows()
	d.slow = true
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer stop()
	var p apitypes.Problem
	_, err := Graph(ctx, d, model.Viewer{}, apitypes.GraphQuery{Open: []string{pc, server, dns}, Time: model.TimeRange{Last: "1h"}})
	if !errors.As(err, &p) || p.Code != "too_slow" {
		t.Errorf("%v", err)
	}
}

// TestAQuietHost is there all the same, with nothing around it.
func TestAQuietHost(t *testing.T) {
	same(t, lines(open(t, &desk{}, apitypes.GraphQuery{Open: []string{pc}})), "192.0.2.25 unknown 0 open=true more=0")
}
