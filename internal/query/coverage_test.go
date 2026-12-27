package query

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func at(hour, minute int) time.Time { return time.Date(2026, 12, 26, hour, minute, 0, 0, time.UTC) }

// TestCoverage plants a silence of S02 from 12:10 to 12:20, and asks what each selection says about it.
func TestCoverage(t *testing.T) {
	p, s := database(t), settings()
	heard := slices.DeleteFunc(talks(s, 200, 5*time.Hour, 6), func(x talk) bool {
		return (x.src.Site == s02 || x.dst.Site == s02) && x.from < at(12, 20).UnixMilli() && x.to >= at(12, 10).UnixMilli()
	})
	store(t, p, counted(heard))
	healthy(t, p, at(8, 0), at(15, 0), func(site uint32, d model.Direction, when time.Time) float64 {
		if site == s02 && d == model.Out && !when.Before(at(12, 10)) && when.Before(at(12, 20)) {
			return 0
		}
		return 1
	})
	q := querier(p, s)
	hour := model.TimeRange{From: at(12, 0), To: at(13, 0)}
	const before = .5 * 75 / 3600 // the 75 seconds before the silence count as half, for one router of those that the rows stand for
	for name, c := range map[string]struct {
		terms   []model.Term
		dir     apitypes.QueryDirection
		when    model.TimeRange
		status  apitypes.CoverageStatus
		share   float64
		in, out int64
		note    string
		silent  int
	}{
		"the site itself":        {terms: []model.Term{is("site", "102")}, when: hour, status: "incomplete", share: 110./120 - before/3, in: 3600, out: 3000, note: "What S02 sent from December 26, 12:10 to 12:20 is missing.", silent: 1},
		"another site hears it":  {terms: []model.Term{is("site", "101")}, when: hour, status: "incomplete", share: (1 + 110./120) / 2, in: 3600, out: 3600, note: "What S02 sent"},
		"what another site sent": {terms: []model.Term{is("site", "101")}, dir: "out", when: hour, status: "complete", share: 1, out: 3600},
		"from the far site":      {terms: []model.Term{is("near.site", "101"), is("far.site", "102")}, dir: "in", when: hour, status: "incomplete", share: 50./60 - before, in: 3000, note: "What S02 sent", silent: 1},
		"from a healthy one":     {terms: []model.Term{is("near.site", "101"), is("far.site", "201")}, when: hour, status: "complete", share: 1, in: 3600, out: 3600},
		"a gateway hears all":    {terms: []model.Term{is("site", "201")}, dir: "in", when: hour, status: "incomplete", share: 230./240 - before/5, in: 3600, note: "What S02 sent", silent: 1},
		"before it":              {terms: []model.Term{is("site", "102")}, when: model.TimeRange{From: at(11, 0), To: at(12, 0)}, status: "complete", share: 1, in: 3600, out: 3600},
		"sent by the site":       {terms: []model.Term{is("src.site", "102")}, when: hour, status: "incomplete", share: 50./60 - before, in: 3000, out: 3000, note: "What S02 sent", silent: 1},
		"sent by a healthy one":  {terms: []model.Term{is("src.site", "101")}, when: hour, status: "complete", share: 1, in: 3600, out: 3600},
		"sent to a site":         {terms: []model.Term{is("dst.site", "101")}, when: hour, status: "incomplete", share: 285./300 - before/5, in: 3600, out: 3600, note: "What S02 sent", silent: 1},
		"a host of the site":     {terms: []model.Term{is("host", "198.18.2.10")}, dir: "out", when: hour, status: "incomplete", share: 50./60 - before, out: 3000, note: "What S02 sent", silent: 1},
		"no collector yet":       {terms: []model.Term{is("site", "101")}, dir: "out", when: model.TimeRange{From: at(7, 0), To: at(9, 0)}, status: "incomplete", share: .5, out: 3600, note: "Before the first record of flo: 1 hour of this period."},
		"nothing at all":         {when: model.TimeRange{From: at(5, 0), To: at(6, 0)}, status: "none", note: "Before the first record of flo: 1 hour of this period."},
		"the router's own view":  {terms: []model.Term{is("router", "302")}, when: hour, status: "incomplete", share: 50./60 - before, in: 3000, out: 3000, silent: 1},
	} {
		t.Run(name, func(t *testing.T) {
			view := model.ViewFor("counted", c.terms)
			a := ask(t, q, model.Query{View: view, Kind: "total", Measure: "bits_per_second", Selection: c.terms, Direction: c.dir, Time: c.when})
			got := a.Info.Coverage
			if got.Status != c.status || a.Info.SecondsIn != c.in || a.Info.SecondsOut != c.out || len(got.Silent) != c.silent {
				t.Errorf("%s, %d s in, %d s out, silent %+v, notes %q", got.Status, a.Info.SecondsIn, a.Info.SecondsOut, got.Silent, got.Notes)
			}
			if c.status == "none" {
				if got.Share != nil || a.Total.In != nil || a.Total.Out != nil {
					t.Errorf("no data has the share %v and the total %v", got.Share, a.Total)
				}
			} else if d := *got.Share - c.share; d > 1e-6 || d < -1e-6 {
				t.Errorf("share %v, want %v", *got.Share, c.share)
			}
			if !strings.Contains(strings.Join(got.Notes, " "), c.note) {
				t.Errorf("notes %q lack %q", got.Notes, c.note)
			}
		})
	}
}

// TestAGapIsNull asks for the points of a series over the silence. A point without data is null, and one that is
// quiet is 0. The rate leaves the gap out.
func TestAGapIsNull(t *testing.T) {
	p, s := database(t), settings()
	steady := talk{src: hostOf(s, ip("198.18.2.10")), dst: hostOf(s, ip("198.18.200.5")), sport: 50000, dport: 443, proto: 6, app: web, started: model.BySource}
	var list []talk
	for m := range 60 { // 6,000 bytes a minute, but for the 10 minutes in which the router is silent, and 5 quiet ones
		if x := steady; (m < 10 || m >= 20) && m < 55 {
			x.from, x.to, x.bytes, x.packets = at(12, m).UnixMilli(), at(12, m).Add(time.Minute).UnixMilli(), 6000, 6
			list = append(list, x)
		}
	}
	store(t, p, counted(list))
	healthy(t, p, at(8, 0), at(15, 0), func(site uint32, d model.Direction, when time.Time) float64 {
		if site == s02 && d == model.Out && !when.Before(at(12, 10)) && when.Before(at(12, 20)) {
			return 0
		}
		return 1
	})
	q := querier(p, s)
	a := ask(t, q, model.Query{View: "counted", Kind: "series", Measure: "bits_per_second", Selection: []model.Term{is("site", "102")}, Time: model.TimeRange{From: at(12, 0), To: at(13, 0)}})
	if a.Points != 60 || a.Info.Step != 60 || !a.Start.Equal(at(12, 0)) || len(a.Total.PointsOut) != 60 || len(a.Covered) != 60 {
		t.Fatalf("%d points of %d seconds from %v", a.Points, a.Info.Step, a.Start)
	}
	for i, v := range a.Total.PointsOut {
		switch {
		case i >= 10 && i < 20:
			if v != nil || *a.Covered[i] != 0.5 { // in is there, out is not
				t.Errorf("minute %d is %v, covered %v", i, v, *a.Covered[i])
			}
		case i >= 55:
			if v == nil || *v != 0 {
				t.Errorf("the quiet minute %d is %v", i, v)
			}
		case v == nil || *v != 800:
			t.Errorf("minute %d is %v", i, v)
		}
	}
	if want := 45 * 6000 * 8 / 3000.; *a.Total.Out != want {
		t.Errorf("the rate is %v, want %v", *a.Total.Out, want)
	}
	if a.Peak.Value != 800 || a.Peak.Direction != "out" || !a.Peak.At.Equal(at(12, 0)) {
		t.Errorf("peak %+v", a.Peak)
	}
}

// TestSitesThatNobodyCounts has S99 sending without a router in flo.
func TestSitesThatNobodyCounts(t *testing.T) {
	p, s := database(t), settings()
	healthy(t, p, at(8, 0), at(15, 0), nil)
	load(t, p, "coverage_1m", "time UInt32, site UInt32, direction UInt8, collector UInt16, expected UInt16, reporting UInt16, share Float32", []string{row(at(12, 5).Unix(), s99, 2, 1, 0, 0, 0)})
	a := ask(t, querier(p, s), model.Query{View: "counted", Kind: "total", Time: model.TimeRange{From: at(12, 0), To: at(13, 0)}})
	if c := a.Info.Coverage; c.Status != "incomplete" || *c.Share >= 1 || !strings.Contains(strings.Join(c.Notes, " "), "1 site sends, and no router of flo counts what it sends: S99.") {
		t.Errorf("%+v %v", c, *c.Share)
	}
}

// TestRouterShare holds the SQL of a router's coverage against model.RouterCoverage.
func TestRouterShare(t *testing.T) {
	p, s := database(t), settings()
	r := rand.New(rand.NewPCG(7, 7))
	var rows []string
	var want []float64
	const n = 300
	for i := range n {
		var domains []model.RouterMinute
		for d := range 1 + r.IntN(3) {
			some := func(most int) uint64 {
				if r.IntN(3) > 0 {
					return 0
				}
				return uint64(r.IntN(most))
			}
			m := model.RouterMinute{Domain: uint32(d), Reporting: r.IntN(5) > 0, Records: some(1000), LostRecords: some(50), NoTemplate: some(20), Broken: some(20), NotStored: some(700), NotSet: some(700), Unmetered: r.IntN(20) == 0, Sampling: []uint32{0, 1, 1, 100}[r.IntN(4)]}
			domains = append(domains, m)
			rows = append(rows, row(int64(i*60), r01, m.Domain, 1, m.Reporting, m.Records, m.LostRecords, m.NoTemplate, m.Broken, m.NotStored, m.NotSet, m.Unmetered, m.Sampling))
		}
		want = append(want, model.RouterCoverage(domains))
	}
	load(t, p, "router_1m", "time UInt32, router UInt32, domain UInt32, collector UInt16, reporting Bool, records UInt64, lost_records UInt64, no_template UInt64, broken UInt64, not_stored UInt64, not_set UInt64, unmetered Bool, sampling UInt32", rows)
	var got []float64
	var share proto.ColFloat64
	err := querier(p, s).ask(t.Context(), "SELECT share FROM (SELECT time, "+routerShare+" AS share FROM router_1m FINAL GROUP BY router, time) ORDER BY time", &args{}, proto.Results{{Name: "share", Data: &share}}, func(rows int) error {
		for i := range rows {
			got = append(got, share.Row(i))
		}
		return nil
	})
	if err != nil || len(got) != n {
		t.Fatal(len(got), err)
	}
	for i := range want {
		if d := got[i] - want[i]; d > 1e-12 || d < -1e-12 {
			t.Errorf("minute %d: %v, want %v", i, got[i], want[i])
		}
	}
}
