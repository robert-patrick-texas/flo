package query

import (
	"fmt"
	"maps"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/servers"
)

// seenOfSites adds up what each site sent and received, by the records of the hub that arrived or left by some interfaces.
func seenOfSites(flows []model.Flow, when model.TimeRange, on func(index uint32) bool) map[string][2]uint64 {
	want := map[string][2]uint64{}
	for i := range flows {
		f := &flows[i]
		if f.Router != hub || !on(f.InIf) && !on(f.OutIf) {
			continue
		}
		from, to := f.Span()
		n := talk{bytes: f.Bytes, from: from, to: to}.within(when.From.UnixMilli(), when.To.UnixMilli()).Bytes
		add := func(site uint32, d int) {
			if site != model.SiteOutside && site != model.SiteNone && n > 0 {
				x := want[itoa(site)+" "]
				x[d] += n
				want[itoa(site)+" "] = x
			}
		}
		if add(f.SrcFacts.Site, 1); f.DstFacts.Site != f.SrcFacts.Site {
			add(f.DstFacts.Site, 0)
		}
	}
	return want
}

// TestBothEndsOfWhatARouterSaw: in the view of the interfaces, in and out are those of the site too, and a record that arrived and left by chosen
// interfaces counts once.
func TestBothEndsOfWhatARouterSaw(t *testing.T) {
	p, s := database(t), settings()
	flows := counted(talks(s, 700, 5*time.Hour, 4))
	store(t, p, flows)
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s)
	when := lastHours(6)
	for _, field := range []string{"near.site", "near.host"} { // outside the firewall the Internet has no row either
		in := model.Query{View: "outside", Kind: "ranking", GroupBy: []string{field}, Limit: 50, Time: when}
		plain := ask(t, q, in)
		in.BothEnds = true
		if a := ask(t, q, in); !a.BothEnds || len(a.Rows) == 0 || !maps.Equal(rowsOf(a), rowsOf(plain)) {
			t.Errorf("outside by %s: %v, want %v", field, rowsOf(a), rowsOf(plain))
		}
	}
	for name, c := range map[string]struct {
		terms []model.Term
		on    func(index uint32) bool
	}{
		"the lines of the hub":        {[]model.Term{is("router", itoa(hub))}, func(index uint32) bool { return index == 1 }},
		"every interface of the hub":  {[]model.Term{is("interface", "3111", "3112", "3113")}, func(index uint32) bool { return index >= 1 && index <= 3 }},
		"what faces hosts at the hub": {[]model.Term{is("router", itoa(hub)), is("role", "hosts")}, func(index uint32) bool { return index == 2 }},
	} {
		want := seenOfSites(flows, when, c.on)
		for _, dir := range []apitypes.QueryDirection{"", "in", "out"} {
			a := ask(t, q, model.Query{View: "interface", Kind: "ranking", GroupBy: []string{"near.site"}, BothEnds: true, Direction: dir, Limit: 50, Time: when, Selection: c.terms})
			got, fits := rowsOf(a), map[string][2]uint64{}
			delete(got, "total")
			for site, x := range want {
				if dir == "in" {
					x[1] = 0
				} else if dir == "out" {
					x[0] = 0
				}
				if x != [2]uint64{} {
					fits[site] = x
				}
			}
			if !a.BothEnds || len(want) < 3 || !maps.Equal(got, fits) {
				t.Errorf("%s, %q: %v, want %v", name, dir, fmt.Sprint(got), fits)
			}
		}
	}
}

// kind is a question of any kind about a selection.
type kind struct {
	name string
	ask  func([]model.Term) (any, *model.Info, error)
}

func everyKind(t *testing.T, q *Querier, address netip.Addr, when model.TimeRange) []kind {
	kinds := []kind{
		{"flows", func(terms []model.Term) (any, *model.Info, error) {
			a, err := q.Flows(t.Context(), operator, model.FlowQuery{View: "counted", Selection: terms, Time: when, Limit: 50})
			return a.Items, nil, err
		}}, {"conversations", func(terms []model.Term) (any, *model.Info, error) {
			a, err := q.Conversations(t.Context(), operator, model.ConversationQuery{Selection: terms, Time: when, Limit: 50})
			return a.Items, nil, err
		}}, {"fan-out", func(terms []model.Term) (any, *model.Info, error) {
			a, err := q.FanOut(t.Context(), operator, apitypes.FanOutQuery{Selection: terms, Time: when})
			return a.Items, nil, err
		}}, {"new destinations", func(terms []model.Term) (any, *model.Info, error) {
			a, err := q.NewDestinations(t.Context(), operator, model.Focus{Selection: terms, Time: when})
			return a.Items, nil, err
		}}, {"rare ports", func(terms []model.Term) (any, *model.Info, error) {
			a, err := q.RarePorts(t.Context(), operator, model.Focus{Selection: terms, Time: when})
			return a.Items, nil, err
		}}, {"neighbors", func(terms []model.Term) (any, *model.Info, error) {
			a, _, err := q.Neighbors(t.Context(), operator, NeighborsQuery{View: "counted", Hosts: []netip.Addr{address, ip("198.18.1.10")}, Limit: 5, Selection: terms, Time: when})
			return a, nil, err
		}}, {"paths", func(terms []model.Term) (any, *model.Info, error) {
			a, err := q.PathDifferences(t.Context(), operator, model.Focus{Selection: terms, Time: when})
			return a.Items, nil, err
		}},
	}
	for view, term := range map[apitypes.QueryView][]model.Term{"interface": {is("router", itoa(hub))}, "outside": nil, "counted": {is("port", "443")}} {
		for _, by := range []string{"far.host", "service", "app"} {
			kinds = append(kinds, kind{string(view) + " by " + by, func(terms []model.Term) (any, *model.Info, error) {
				a, err := q.Query(t.Context(), operator, model.Query{View: view, Kind: "ranking", GroupBy: []string{by}, Time: when, Selection: append(terms, term...)})
				if err != nil {
					return nil, nil, err
				}
				return rowsOf(a), nil, nil
			}})
		}
	}
	return kinds
}

// TestAServerIsItsAddress asks every other kind of question about a server with one address, and about that address. The answers are the same.
func TestAServerIsItsAddress(t *testing.T) {
	const address = "198.18.200.5"
	p, s := database(t), settings()
	flows := counted(talks(s, 500, 5*time.Hour, 12))
	store(t, p, flows)
	healthy(t, p, at(8, 0), at(15, 0), nil)
	x, err := servers.New([]servers.Entry{{Server: payroll, Range: prefix(address + "/32"), Own: true}})
	if err != nil {
		t.Fatal(err)
	}
	q := querier(p, s, withFarm(x, december(1, 0, 0)))
	when := lastHours(4)
	kinds := everyKind(t, q, ip(address), when)
	some := 0
	for _, k := range kinds {
		if answerText(k.ask([]model.Term{is("host", "198.18.1.99")})) != answerText(k.ask([]model.Term{is("host", address)})) { // nobody has the first one
			some++
		}
		of, about := answerText(k.ask([]model.Term{is("server", "501")})), answerText(k.ask([]model.Term{is("host", address)}))
		if of != about || strings.Contains(of, "a fault") {
			t.Errorf("%s: %s of the server, and %s of its address", k.name, of, about)
		}
	}
	if some < 9 {
		t.Errorf("only %d of %d questions have an answer: the test proves little", some, len(kinds))
	}
}
