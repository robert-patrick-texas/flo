package query

import (
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestARateHasTheTimeOfItsBytes: S01 sends 6,000 bytes in each minute. In the first two minutes no router counted by the coverage, as
// after a rebuild that begins where a router was registered. No average is above the 800 bps of every minute.
func TestARateHasTheTimeOfItsBytes(t *testing.T) {
	p, s := database(t), settings()
	minutes(t, p, s, "198.18.1.10", "198.18.200.5", at(12, 0), at(13, 0), 6000, nil)
	early := during(at(12, 0), at(12, 2))
	healthy(t, p, at(8, 0), at(15, 0), func(_ uint32, _ model.Direction, when time.Time) float64 {
		if early(when) {
			return 0
		}
		return 1
	})
	q := querier(p, s)
	for name, in := range map[string]model.Query{
		"counted": {View: "counted", Selection: []model.Term{is("site", "101")}}, "nothing selected": {View: "counted"},
		"a label": {View: "counted", GroupBy: []string{"near.range"}}, "a router": {View: "interface", Selection: []model.Term{is("router", "301")}},
		"by the hour": {View: "counted", GroupBy: []string{"hour"}}, "from a far site": {View: "counted", Selection: []model.Term{is("near.site", "201"), is("far.site", "101")}},
	} {
		in.Kind, in.Measure, in.Time = "ranking", apitypes.MeasureBitsPerSecond, model.TimeRange{From: at(12, 0), To: at(13, 0)}
		if in.GroupBy == nil {
			in.GroupBy = []string{"app"}
		}
		a := ask(t, q, in)
		way := func(r model.Row) *float64 {
			if name == "from a far site" {
				return r.In
			}
			return r.Out
		}
		if v := way(a.Total); v == nil || *v != 800 {
			t.Errorf("%s: the rate is %v of %d s, want 800", name, number(v), a.Info.SecondsOut)
		}
		if v := way(a.Rows[0]); v == nil || *v != 800 {
			t.Errorf("%s: the first row is %v, want 800", name, number(v))
		}
		if a.Info.Coverage.Status != "incomplete" {
			t.Errorf("%s: %+v", name, a.Info.Coverage)
		}
	}
	a := ask(t, q, model.Query{View: "counted", Kind: "series", Measure: "bits_per_second", Step: 300, Selection: []model.Term{is("site", "101")}, Time: model.TimeRange{From: at(12, 0), To: at(13, 0)}})
	if v := a.Total.PointsOut[0]; v == nil || *v != 800 || a.Peak.Value != 800 {
		t.Errorf("the first point is %v, and the peak %+v", number(v), a.Peak)
	}
	none := ask(t, q, model.Query{View: "counted", Kind: "total", Measure: "bits_per_second", Time: model.TimeRange{From: at(12, 0), To: at(12, 2)}})
	if none.Total.Out != nil || none.Info.SecondsOut != 0 {
		t.Errorf("a time without any coverage has the rate %v", number(none.Total.Out))
	}
}

// TestThePeakIsInThePeriod: the first point begins at 12:00, and the period at 12:01.
func TestThePeakIsInThePeriod(t *testing.T) {
	p, s := database(t), settings()
	minutes(t, p, s, "198.18.1.10", "198.18.200.5", at(12, 0), at(13, 0), 6000, nil)
	healthy(t, p, at(8, 0), at(15, 0), nil)
	a := ask(t, querier(p, s), model.Query{View: "counted", Kind: "series", Measure: "bits_per_second", Step: 300, Time: model.TimeRange{From: at(12, 1), To: at(13, 1)}})
	if !a.Start.Equal(at(12, 0)) || !a.Peak.At.Equal(at(12, 1)) {
		t.Errorf("the points begin at %v, and the peak is at %v", a.Start, a.Peak.At)
	}
}

// TestASiteThatIsCountedInPart: S01 had no router in the first minute. It is no site that nobody counts, as S99 is.
func TestASiteThatIsCountedInPart(t *testing.T) {
	p, s := database(t), settings()
	healthy(t, p, at(8, 0), at(15, 0), func(site uint32, d model.Direction, when time.Time) float64 {
		if site == s01 && d == model.Out && when.Equal(at(12, 0)) {
			return -1
		}
		return 1
	})
	var rows []string
	for m := range 60 {
		rows = append(rows, row(at(12, m).Unix(), s99, 2, 1, 0, 0, 0))
	}
	rows = append(rows, row(at(12, 0).Unix(), s01, 2, 1, 0, 0, 0))
	load(t, p, "coverage_1m", "time UInt32, site UInt32, direction UInt8, collector UInt16, expected UInt16, reporting UInt16, share Float32", rows)
	a := ask(t, querier(p, s), model.Query{View: "counted", Kind: "total", Time: model.TimeRange{From: at(12, 0), To: at(13, 0)}})
	if !hasNote(a, "1 site sends, and no router of flo counts what it sends: S99.") || !hasNote(a, "What S01 sent from December 26, 12:00 to 12:01 is missing.") {
		t.Errorf("%q", a.Info.Coverage.Notes)
	}
}
