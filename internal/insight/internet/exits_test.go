package internet

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// shareOf works the share of the Internet out from the truth file: of all that crosses the edge of a site.
func (w *world) shareOf(code string) (share, internet float64) {
	all := 0.0
	for pair, n := range w.truth.SitePairs {
		src, dst, _ := strings.Cut(pair, ">")
		if src == dst || src != code && dst != code {
			continue
		}
		all += float64(n.Bytes)
		if src == "outside" || dst == "outside" {
			internet += float64(n.Bytes)
		}
	}
	return internet / all, internet
}

// busiestQuarter gives the highest rate of the four quarters of the hour, which is the 95th percentile of four, in one direction.
func (w *world) busiestQuarter(site uint32, d model.Direction, skip ...int) float64 {
	var sums [4]float64
	for i := range w.flows {
		f := &w.flows[i]
		ours, far := f.SrcFacts, f.DstFacts
		if d == model.In {
			ours, far = far, ours
		}
		if f.Mark != model.Counted || ours.Site != site || !far.Scope.Outside() {
			continue
		}
		from, to := f.Span()
		for q := range sums {
			a := w.truth.From.Add(time.Duration(q) * quarter).UnixMilli()
			z := a + quarter.Milliseconds()
			switch {
			case from >= a && to <= z:
				sums[q] += float64(f.Bytes)
			case to > a && from < z:
				sums[q] += float64(f.Bytes) * float64(min(to, z)-max(from, a)) / float64(to-from)
			}
		}
	}
	best := 0.0
	for q, n := range sums {
		if !slices.Contains(skip, q) {
			best = max(best, n*8/quarter.Seconds())
		}
	}
	return best
}

func near(a *float64, b, part float64) bool { return a != nil && math.Abs(*a-b) <= part*b }

func find(t *testing.T, x *apitypes.SiteExits, code string) apitypes.SiteExit {
	t.Helper()
	i := slices.IndexFunc(x.Items, func(e apitypes.SiteExit) bool { return e.Site.Name == code })
	if i < 0 {
		t.Fatalf("%s is not in the list: %+v", code, x.Items)
	}
	return x.Items[i]
}

func TestExits(t *testing.T) {
	w := newWorld(t, 60, 40)
	x, err := w.Exits(t.Context(), reader, w.focus())
	must(t, err)
	if len(x.Own) != 1 || x.Own[0].Name != "S05" {
		t.Errorf("with a line of their own: %+v, and not S05 alone: the line of S02 is for its tunnel", x.Own)
	}
	if len(x.Items) != 5 || x.MeanSeconds != 900 {
		t.Fatalf("%d sites, over %d seconds: %+v", len(x.Items), x.MeanSeconds, x.Items)
	}
	// No router counts what S99 sends. What it gets is counted at DC1, so half of the answer is known.
	if e := x.Items[4]; e.Site.Name != "S99" || e.InternetShare != nil || e.CircuitShare != nil || e.InternetP95 == nil || e.Way != "in" || e.Measured != 0 || !strings.Contains(e.Why, "not measured") {
		t.Errorf("S99: %+v", e)
	}
	last := math.Inf(1)
	for _, e := range x.Items[:4] {
		share, internet := w.shareOf(e.Site.Name)
		if e.InternetShare == nil || e.InternetP95 == nil {
			t.Fatalf("%s: %+v", e.Site.Name, e)
		}
		if !near(e.InternetShare, share, 1e-9) || math.Abs(e.InternetBytes-internet) > 0.5 {
			t.Errorf("%s: share %v of %.0f bytes, and not %v of %.0f", e.Site.Name, *e.InternetShare, e.InternetBytes, share, internet)
		}
		id := uint32(0)
		for _, s := range w.settings.Sites {
			if s.Code == e.Site.Name {
				id = s.ID
			}
		}
		in, out := w.busiestQuarter(id, model.In), w.busiestQuarter(id, model.Out)
		if want := max(in, out); !near(e.InternetP95, want, 1e-4) || (in > out) != (e.Way == "in") {
			t.Errorf("%s: %v bit/s %s, and not %v in, %v out", e.Site.Name, *e.InternetP95, e.Way, in, out)
		}
		if e.Rate == nil || *e.Rate != 1e9 || !near(e.CircuitShare, *e.InternetP95/1e9, 1e-9) || *e.CircuitShare > last {
			t.Errorf("%s: %v of %v, after %v", e.Site.Name, e.CircuitShare, e.Rate, last)
		}
		last = *e.CircuitShare
		if e.Through.Name != "DC1" || e.Measured != 1 || !strings.Contains(e.Why, "crosses DC1 only to leave again") {
			t.Errorf("%s goes through %q, measured %v: %s", e.Site.Name, e.Through.Name, e.Measured, e.Why)
		}
		if len(e.Providers) == 0 || !slices.IsSortedFunc(e.Providers, func(a, b apitypes.ProviderShare) int { return int(math.Copysign(1, b.Share-a.Share)) }) {
			t.Errorf("%s: the providers are %+v", e.Site.Name, e.Providers)
		}
	}
	one, err := w.Exits(t.Context(), reader, w.focus(term("site", w.site("S01"))))
	must(t, err)
	if a, b := find(t, one, "S01"), find(t, x, "S01"); len(one.Items) != 1 || *a.InternetShare != *b.InternetShare || *a.InternetP95 != *b.InternetP95 {
		t.Errorf("with S01 selected: %+v, and not %+v", one.Items, b)
	}
	in := w.focus()
	in.Direction = "in"
	oneWay, err := w.Exits(t.Context(), reader, in)
	must(t, err)
	if e := find(t, oneWay, "S01"); e.Way != "in" || e.InternetShare == nil || e.InternetBytes >= find(t, x, "S01").InternetBytes {
		t.Errorf("in alone: %+v", e)
	}
	if _, err := w.Exits(t.Context(), reader, w.focus(term("circuit", "5001"))); err == nil || !strings.Contains(err.Error(), "circuit") {
		t.Errorf("a circuit in the selection: %v", err)
	}
}

// TestASiteThatWasSilent: the quarters without its router are no quarters of no traffic, and the page says what is missing.
func TestASiteThatWasSilent(t *testing.T) {
	w := newWorld(t, 60, 40, flogen.Fault{Kind: "silent", Router: "s03-wan-r01", From: 15 * 60, To: 30 * 60})
	x, err := w.Exits(t.Context(), reader, w.focus())
	must(t, err)
	e := find(t, x, "S03")
	if e.Measured < 0.74 || e.Measured > 0.76 || !strings.Contains(e.Why, "too low") {
		t.Errorf("S03 was measured for %v of the hour: %s", e.Measured, e.Why)
	}
	if other := find(t, x, "S01"); other.Measured != 1 {
		t.Errorf("S01 was measured for %v of the hour", other.Measured)
	}
	if x.Info.Coverage.Status != apitypes.CoverageStatusIncomplete {
		t.Errorf("the page is %s", x.Info.Coverage.Status)
	}
}

func TestPercentile(t *testing.T) {
	points, all := make([]*float64, 100), map[int64]bool{}
	for i := range points {
		points[i], all[int64(i)] = new(float64(100-i)), true
	}
	if got := percentile(points, all); *got != 95 {
		t.Errorf("of 1 to 100: %v", *got)
	}
	points[0] = nil // the highest one is not known
	delete(all, 1)  // and the next one only in part
	if got := percentile(points, all); *got != 94 {
		t.Errorf("without 100 and 99: %v", *got)
	}
	if got := percentile(points, nil); got != nil {
		t.Errorf("nothing was measured, and it is %v", *got)
	}
}
