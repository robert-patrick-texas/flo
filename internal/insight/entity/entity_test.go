package entity

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

var noon = time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

func at(minutes float64) time.Time { return noon.Add(time.Duration(minutes * float64(time.Minute))) }

func same(t *testing.T, what string, got []*float64, want ...float64) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: %d steps, want %d", what, len(got), len(want))
	}
	for i, w := range want {
		if none := math.IsNaN(w); none != (got[i] == nil) || !none && math.Abs(*got[i]-w) > 1e-6 {
			t.Errorf("%s: step %d is %v, want %v", what, i, got[i], w)
		}
	}
}

func points(list ...float64) []*float64 {
	out := make([]*float64, len(list))
	for i, v := range list {
		if !math.IsNaN(v) {
			out[i] = &v
		}
	}
	return out
}

var none = math.NaN()

// TestMeans: a reading that lies in two steps gives each one its part, and a step that no reading touches has no value.
func TestMeans(t *testing.T) {
	g := grid{at(0), at(5), at(10), at(15), at(20)}
	for _, x := range []struct {
		what    string
		list    []reading
		rates   []float64
		seconds []float64
	}{{"in step", []reading{read(0, 5, 300), read(5, 10, 0)}, []float64{8, 0, none, none}, []float64{300, 300, 0, 0}},
		{"between two steps", []reading{read(2.5, 7.5, 300), read(15, 20, 600)}, []float64{8, 8, none, 16}, []float64{150, 150, 0, 300}},
		{"longer than a step", []reading{read(-5, 15, 1200)}, []float64{8, 8, 8, none}, []float64{300, 300, 300, 0}},
		{"with a hole", []reading{{at(0), at(10), 300, 300}}, []float64{8, 8, none, none}, []float64{150, 150, 0, 0}},
		{"after the end", []reading{read(30, 35, 1200)}, []float64{none, none, none, none}, []float64{0, 0, 0, 0}}} {
		rates, seconds := g.means(x.list)
		same(t, x.what, rates, x.rates...)
		same(t, x.what+", seconds", points(seconds...), x.seconds...)
	}
	if rates, _ := grid(nil).means([]reading{read(0, 5, 300)}); len(rates) != 0 {
		t.Errorf("no step: %v", rates)
	}
}

// read is a reading without a hole.
func read(from, to, bytes float64) reading { return reading{at(from), at(to), (to - from) * 60, bytes} }

// TestExplained: only the steps that have both say how much the flows explain. A silent router explains nothing, and that is
// not the fault of its flows.
func TestExplained(t *testing.T) {
	g := grid{at(0), at(5), at(10), at(15)}
	if x := g.explained(points(100, 100, none), points(90, none, 50)); x == nil || math.Abs(*x-0.9) > 1e-9 {
		t.Errorf("%v", x)
	}
	for _, counted := range [][]*float64{points(none, none, none), points(0, 0, 0), {}} {
		if x := g.explained(counted, points(1, 1, 1)); x != nil {
			t.Errorf("%v is explained by nothing", *x)
		}
	}
}

// TestPercentile: means over 15 minutes, of the counters where there are some, else of the flows.
func TestPercentile(t *testing.T) {
	g := grid{at(0), at(5), at(10), at(15), at(20), at(25), at(30)}
	flows := points(30, 60, 90, none, 10, 20)
	same(t, "of the flows", p95Means(nil, g, flows), 60, 15)
	same(t, "of the counters", p95Means([]reading{read(0, 5, 300), read(5, 10, 600)}, g, flows), 12, none)
	hours := grid{noon, noon.Add(time.Hour), noon.Add(2 * time.Hour)}
	same(t, "of longer steps", p95Means(nil, hours, points(7, 9)), 7, 9)
	many := make([]float64, 100)
	for i := range many {
		many[i] = float64(100 - i)
	}
	if p := percentile95(points(many...)); *p != 95 {
		t.Errorf("the 95th percentile of 1 to 100 is %v", *p)
	}
	if percentile95(points(none, none)) != nil {
		t.Error("the 95th percentile of nothing is known")
	}
}

// TestSeen: a step in which the router was silent for a part has a rate, and it says nothing of that part.
func TestSeen(t *testing.T) {
	g := grid{at(0), at(5), at(10), at(15), at(20), at(25)}
	seen := g.seen(&model.Answer{Covered: points(1, 0.95, 0.5, none, 1), Info: model.Info{Coverage: model.Coverage{Silent: []apitypes.Silence{{From: at(4), To: at(5)}, {From: at(22)}}}}})
	same(t, "seen", only(points(1, 2, 3, 4, 5), seen), none, 2, none, none, none)
}

func TestFramed(t *testing.T) {
	same(t, "framing", framed(points(1000, none, 1000), points(10, 10, none)), 1000+10*18*8, none, none)
}

func TestTheClocksChange(t *testing.T) {
	starts := []time.Time{noon, noon.Add(24 * time.Hour), noon.Add(49 * time.Hour)}
	g := gridOf(&model.Answer{Start: noon, Starts: starts, Points: 3, Info: model.Info{Step: 86400, From: noon, To: noon.Add(73 * time.Hour)}})
	if len(g) != 4 || g[2].Sub(g[1]) != 25*time.Hour || !g[3].Equal(noon.Add(73*time.Hour)) {
		t.Errorf("%v", g)
	}
	// The first and the last step end with the period.
	if g := gridOf(&model.Answer{Start: noon, Points: 2, Info: model.Info{Step: 300, From: at(1), To: at(9)}}); len(g) != 3 || !g[0].Equal(at(1)) || !g[1].Equal(at(5)) || !g[2].Equal(at(9)) {
		t.Errorf("%v", g)
	}
	if g := gridOf(&model.Answer{}); len(g) != 0 {
		t.Errorf("%v", g)
	}
}

func TestNote(t *testing.T) {
	page := func(in, out *float64) *apitypes.InterfacePage {
		return &apitypes.InterfacePage{FromCounters: true, In: apitypes.FiveFigures{Explained: in}, Out: apitypes.FiveFigures{Explained: out}}
	}
	short := page(new(0.97), nil)
	short.CounterShare = new(0.08)
	for _, x := range []struct {
		page *apitypes.InterfacePage
		want string
	}{{short, "sends itself. The counters cover 8.0% of this period"}, {page(new(0.97), new(0.99)), "97% in and 99% out, with framing added. The rest is usual"}, {page(new(0.5), nil), "50% in, with framing added. A part of what goes in is not in the flows"},
		{page(new(1.4), new(0.5)), "More than all"}, {page(nil, nil), "nobody knows"}, {&apitypes.InterfacePage{}, "no counters"}} {
		if got := note(x.page); !strings.Contains(got, x.want) {
			t.Errorf("%q lacks %q", got, x.want)
		}
	}
}

func TestOutage(t *testing.T) {
	for _, x := range []struct {
		who    query.Served
		status apitypes.CoverageStatus
		want   string
	}{{query.Served{Clients: 212, Sites: 14}, "complete", "212 hosts at 14 sites used it in this period."}, {query.Served{Clients: 1, Sites: 1, Outside: 2}, "incomplete", "At least 1 host at 1 site and 2 hosts outside used it in this period."},
		{query.Served{Clients: 3}, "complete", "3 hosts with no known site used it in this period."}, {query.Served{Outside: 5}, "complete", "5 hosts outside used it in this period."},
		{query.Served{}, "complete", "Nobody used it in this period."}, {query.Served{}, "incomplete", "Nobody was seen to use it"}, {query.Served{}, "none", "nobody knows who used it"}} {
		if got := outage(x.who, x.status); !strings.Contains(got, x.want) {
			t.Errorf("%+v, %s: %q", x.who, x.status, got)
		}
	}
}

// TestAbout: the page of a thing has it in its selection, and it stands there once.
func TestAbout(t *testing.T) {
	f := model.Focus{Selection: []model.Term{{Field: "site", Values: []string{"101"}}, {Field: "site", Values: []string{"102"}}, {Field: "site", Op: apitypes.TermOpNot, Values: []string{"101"}}, {Field: "app", Values: []string{"7"}}}}
	got := About(f, "near.site", "101").Selection
	if len(got) != 4 || got[0].Values[0] != "102" || got[1].Op != apitypes.TermOpNot || got[3].Field != "near.site" || len(f.Selection) != 4 || f.Selection[0].Values[0] != "101" {
		t.Errorf("%+v from %+v", got, f.Selection)
	}
}

// TestJoin: a list that reaches back less far than the page makes the page incomplete, and says so.
func TestJoin(t *testing.T) {
	info := func(from time.Time, status apitypes.CoverageStatus, share float64, notes ...string) model.Info {
		return model.Info{From: from, To: at(60), Coverage: model.Coverage{Status: status, Share: &share, Notes: notes}}
	}
	page := info(at(0), "complete", 1, "Known")
	before := page
	join(&page, "Clients", info(at(0), "complete", 1, "Known"))
	if page.Coverage.Status != "complete" || len(page.Coverage.Notes) != 1 {
		t.Errorf("the same twice: %+v", page.Coverage)
	}
	join(&page, "Clients", info(at(30), "complete", 1, "It begins there."))
	if page.Coverage.Status != "incomplete" || page.Coverage.Notes[1] != "Clients: It begins there." || len(before.Coverage.Notes) != 1 {
		t.Errorf("a shorter list: %+v", page.Coverage)
	}
	join(&page, "Clients", info(at(0), "incomplete", 0.5))
	if *page.Coverage.Share != 0.5 {
		t.Errorf("a list with a gap: %+v", page.Coverage)
	}
}

// TestTogether: the first fault ends the other questions, so that none runs for a page that nobody gets.
func TestTogether(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		broke := errors.New("it broke")
		err := together(t.Context(), func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }, func(context.Context) error { time.Sleep(time.Second); return broke })
		if !errors.Is(err, broke) {
			t.Error(err)
		}
	})
}
