package internet

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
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

// oneWay is the same for what enters the site, or for what leaves it.
func (w *world) oneWay(code string, d model.Direction) float64 {
	all, internet := 0.0, 0.0
	for pair, n := range w.truth.SitePairs {
		far, near, _ := strings.Cut(pair, ">")
		if d == model.Out {
			far, near = near, far
		}
		if near != code || far == code {
			continue
		}
		all += float64(n.Bytes)
		if far == "outside" {
			internet += float64(n.Bytes)
		}
	}
	return internet / all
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
	if !slices.ContainsFunc(x.Items, func(e apitypes.SiteExit) bool {
		return e.OwnLine == apitypes.SiteExitOwnLineNone && slices.ContainsFunc(e.Providers, func(p apitypes.ProviderShare) bool { return p.Provider.Name == "No provider" && p.Share > 0 })
	}) {
		t.Error("no site says how much goes to networks in no list")
	}
	one, err := w.Exits(t.Context(), reader, w.focus(term("site", w.site("S01"))))
	must(t, err)
	if a, b := find(t, one, "S01"), find(t, x, "S01"); len(one.Items) != 1 || *a.InternetShare != *b.InternetShare || *a.InternetP95 != *b.InternetP95 {
		t.Errorf("with S01 selected: %+v, and not %+v", one.Items, b)
	}
	w.oneDirection(x)
	w.chosenSites(x)
}

// TestTheLineOfASite: the words name the line of a site also when nobody knows how much of its traffic is with the Internet.
func TestTheLineOfASite(t *testing.T) {
	for line, want := range map[apitypes.SiteExitOwnLine]bool{apitypes.SiteExitOwnLineNone: false, apitypes.SiteExitOwnLinePart: true, apitypes.SiteExitOwnLineNotKnown: true} {
		for _, share := range []*float64{nil, new(0.5)} {
			if got := why(&apitypes.SiteExit{OwnLine: line, InternetShare: share}, 15); strings.Contains(got, "a line of its own") != want {
				t.Errorf("%s: %s", line, got)
			}
		}
	}
}

// oneDirection: what a site gets from another field site counts too, though it is out of the other one.
func (w *world) oneDirection(both *apitypes.SiteExits) {
	for _, d := range []model.Direction{model.In, model.Out} {
		f := w.focus()
		f.Direction = apitypes.FocusDirection(d.String())
		got, err := w.Exits(w.t.Context(), reader, f)
		must(w.t, err)
		for _, code := range []string{"S01", "S02", "S03", "S10"} {
			if e, want := find(w.t, got, code), w.oneWay(code, d); string(e.Way) != d.String() || !near(e.InternetShare, want, 1e-9) || e.InternetBytes >= find(w.t, both, code).InternetBytes {
				w.t.Errorf("%s of %s alone: %+v, and not %v", d, code, e, want)
			}
		}
	}
}

// chosenSites: the selection leaves sites out, and never a part of the traffic of one that stays.
func (w *world) chosenSites(all *apitypes.SiteExits) {
	not := term("site", w.site("S01"))
	not.Op = apitypes.TermOpNot
	x, err := w.Exits(w.t.Context(), reader, w.focus(not))
	must(w.t, err)
	if len(x.Items) != len(all.Items)-1 {
		w.t.Errorf("without S01 there are %d sites", len(x.Items))
	}
	for _, code := range []string{"S02", "S03", "S10"} {
		if a, b := find(w.t, x, code), find(w.t, all, code); *a.InternetShare != *b.InternetShare || *a.InternetP95 != *b.InternetP95 {
			w.t.Errorf("%s without S01: %+v, and not %+v", code, a, b)
		}
	}
	for _, field := range []string{"far.site", "far.provider", "provider", "app", "class", "circuit", "hour", "src.site"} {
		_, err := w.Exits(w.t.Context(), reader, w.focus(term("site", w.site("S01")), term(field, "7")))
		if err == nil || !strings.Contains(err.Error(), "has "+field) {
			w.t.Errorf("with %s in the selection: %v", field, err)
		}
	}
	if _, err := w.Exits(w.t.Context(), reader, w.focus(term("nonsense", "7"))); err == nil || !strings.Contains(err.Error(), "nonsense") {
		w.t.Errorf("an unknown field: %v", err)
	}
}

// TestAPeriodThatCutsAQuarter: the rate of one minute is no mean of 15 minutes.
func TestAPeriodThatCutsAQuarter(t *testing.T) {
	w := newWorld(t, 60, 40)
	for _, from := range []int{14, 29} {
		f := w.focus()
		f.Time.From = w.truth.From.Add(time.Duration(from) * time.Minute)
		x, err := w.Exits(t.Context(), reader, f)
		must(t, err)
		skip := []int{0, 1}[:from/15+1]
		for i := range w.settings.Sites {
			s := &w.settings.Sites[i]
			if !slices.Contains([]string{"S01", "S02", "S03", "S10"}, s.Code) {
				continue
			}
			want := max(w.busiestQuarter(s.ID, model.In, skip...), w.busiestQuarter(s.ID, model.Out, skip...))
			if e := find(t, x, s.Code); !near(e.InternetP95, want, 1e-4) {
				t.Errorf("%s from minute %d: %v bit/s, and not %v", s.Code, from, *e.InternetP95, want)
			}
		}
	}
	f := w.focus()
	f.Time = model.TimeRange{From: w.truth.From.Add(5 * time.Minute), To: w.truth.From.Add(25 * time.Minute)}
	x, err := w.Exits(t.Context(), reader, f)
	must(t, err)
	if e := find(t, x, "S01"); e.InternetP95 != nil || e.CircuitShare != nil || e.Rate != nil || e.Way != "" || !strings.Contains(e.Why, "no 15 minutes") {
		t.Errorf("without a whole quarter: %+v", e)
	}
}

// TestTheWayIsNotKnown: records say it, and they go first. S02 has a line for its tunnel only, by the settings, and S05 a real one.
func TestTheWayIsNotKnown(t *testing.T) {
	w := newWorld(t, 60, 40)
	check := func(what string, f apitypes.Focus) {
		x, err := w.Exits(t.Context(), reader, f)
		must(t, err)
		if len(x.Own) != 1 || x.Own[0].Name != "S05" || len(x.Items) != 5 {
			t.Errorf("%s: %d sites, and with a line of their own: %+v", what, len(x.Items), x.Own)
		}
		if e := find(t, x, "S02"); e.Through.Id != "" || !strings.Contains(e.Why, "crosses a data center") {
			t.Errorf("%s: S02 goes through %+v: %s", what, e.Through, e.Why)
		}
		if notes := strings.Join(x.Info.Coverage.Notes, " "); !strings.Contains(notes, "The data center on the way is not known.") {
			t.Errorf("%s: the notes are %q", what, notes)
		}
	}
	w.Questions = w.questions(3 * time.Hour)
	quiet := w.focus()
	quiet.Time.To = w.truth.To.Add(90 * time.Minute)
	check("a quiet last hour", quiet)
	must(t, chdb.Exec(t.Context(), w.db, "TRUNCATE TABLE flow"))
	w.Questions = w.questions(20 * 24 * time.Hour)
	check("no records", w.focus())
}

// TestAnOldPeriod: the summary that knows the partners goes long before the amounts do.
func TestAnOldPeriod(t *testing.T) {
	w := newWorld(t, 60, 40)
	must(t, chdb.Exec(t.Context(), w.db, "TRUNCATE TABLE flow"))
	for _, table := range []string{"range_pair_5m", "range_pair_1h"} {
		must(t, chdb.Exec(t.Context(), w.db, "INSERT INTO "+table+" SELECT * REPLACE (time + INTERVAL 100 DAY AS time) FROM "+table))
		must(t, chdb.Exec(t.Context(), w.db, "ALTER TABLE "+table+" DELETE WHERE time < toDateTime('2027-01-01 00:00:00') SETTINGS mutations_sync = 2"))
	}
	w.Questions = w.questions(101 * 24 * time.Hour)
	x, err := w.Exits(t.Context(), reader, w.focus())
	must(t, err)
	for _, code := range []string{"S01", "S02", "S03", "S10"} {
		if want, _ := w.shareOf(code); !near(find(t, x, code).InternetShare, want, 1e-9) {
			t.Errorf("%s: %+v, and not %v", code, find(t, x, code), want)
		}
	}
	if notes := strings.Join(x.Info.Coverage.Notes, " "); !strings.Contains(notes, "partners is in these amounts") {
		t.Errorf("the notes are %q", notes)
	}
}

// TestALineWhoseRouterIsSilent: without its records, the little that comes by a data center is no proof that the line is not used.
func TestALineWhoseRouterIsSilent(t *testing.T) {
	w := newWorld(t, 60, 40, flogen.Fault{Kind: "silent", Router: "s05-wan-r01", From: 5 * 60, To: 60 * 60})
	x, err := w.Exits(t.Context(), reader, w.focus())
	must(t, err)
	if len(x.Own) != 1 || x.Own[0].Name != "S05" {
		t.Errorf("with a line of their own: %+v; the others: %+v", x.Own, x.Items)
	}
	for i := range w.settings.Circuits {
		w.settings.Circuits[i].Internet = false // nobody has said what the line is for
	}
	x, err = w.Exits(t.Context(), reader, w.focus())
	must(t, err)
	if e := find(t, x, "S05"); !strings.Contains(e.Why, "share is not known") && !strings.Contains(e.Why, "cannot tell") {
		t.Errorf("a line that no circuit names: %s", e.Why)
	}
}

func TestUnavailable(t *testing.T) {
	busy := apitypes.Problem{Status: 503, Title: "The database is busy.", Next: "Try again."}
	if got := unavailable(t.Context(), busy); got != "The database is busy. Try again." {
		t.Errorf("busy: %q", got)
	}
	if got := unavailable(t.Context(), apitypes.Problem{Status: 400, Title: "Wrong."}); got != "" {
		t.Errorf("a wrong question: %q", got)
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

// TestALineThatIsLittleUsed: the settings have a main line at S01, and its traffic comes by the data center. So nobody orders a second one.
func TestALineThatIsLittleUsed(t *testing.T) {
	w := newWorld(t, 60, 40)
	now := *w.settings
	now.Circuits = slices.Clone(now.Circuits)
	for i := range now.Circuits {
		if now.Circuits[i].Name == "S01 main" {
			more := now.Circuits[i]
			more.ID, more.Name, more.Internet = 9999, "S01 Internet", true
			now.Circuits = append(now.Circuits, more)
			break
		}
	}
	w.Page = &Page{Settings: fake.Settings{S: &now}, Questions: w.Questions}
	x, err := w.Exits(t.Context(), reader, w.focus())
	must(t, err)
	if e := find(t, x, "S01"); !strings.Contains(e.Why, "has a line of its own, but most of this traffic crosses DC1") || !slices.ContainsFunc(x.Own, func(r apitypes.Ref) bool { return r.Name == "S01" }) {
		t.Errorf("%s With a line: %+v", e.Why, x.Own)
	}
}

// TestAPeriodToCome: nothing is known of it, and it is no mistake to ask.
func TestAPeriodToCome(t *testing.T) {
	w := newWorld(t, 60, 40)
	f := w.focus()
	f.Time = model.TimeRange{From: w.truth.To.AddDate(3, 0, 0), To: w.truth.To.AddDate(3, 0, 1)}
	x, err := w.Exits(t.Context(), reader, f)
	must(t, err)
	if len(x.Items) != 0 || x.Info.Coverage.Status != apitypes.CoverageStatusNone {
		t.Errorf("exits: %+v", x)
	}
	both, err := w.Sides(t.Context(), reader, f)
	must(t, err)
	if both.Inside.Info.Coverage.Status != apitypes.CoverageStatusNone || both.Outside.Info.Coverage.Status != apitypes.CoverageStatusNone {
		t.Errorf("sides: %+v", both)
	}
}
