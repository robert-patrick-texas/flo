package query

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// minutes stores bytes in the first second of each minute, but for those that skip names.
func minutes(t *testing.T, p *chpool.Pool, s *model.Settings, src, dst string, from, to time.Time, bytes uint64, skip func(time.Time) bool) {
	t.Helper()
	var list []talk
	for m := from; m.Before(to); m = m.Add(time.Minute) {
		if skip == nil || !skip(m) {
			x := between(s, src, dst, m, bytes)
			x.to = x.from + 1000
			list = append(list, x)
		}
	}
	store(t, p, counted(list))
}

func during(from, to time.Time) func(time.Time) bool {
	return func(m time.Time) bool { return !m.Before(from) && m.Before(to) }
}

// routerRows says of a router in each minute whether it reported.
func routerRows(t *testing.T, p *chpool.Pool, router, site uint32, from, to time.Time, silent func(time.Time) bool) {
	t.Helper()
	var rows []string
	for m := from; m.Before(to); m = m.Add(time.Minute) {
		rows = append(rows, row(m.Unix(), router, site, 1, !silent(m), 100, 1))
	}
	load(t, p, "router_1m", "time UInt32, router UInt32, site UInt32, collector UInt16, reporting Bool, records UInt64, sampling UInt32", rows)
}

// TestAPointWithoutACollector: flod is off from 12:30 to 13:00. The hour of 12 is covered by half, as the whole period says, and
// the 75 seconds before it count as half: what was due then never came.
func TestAPointWithoutACollector(t *testing.T) {
	p, s := database(t), settings()
	minutes(t, p, s, "198.18.1.10", "198.18.200.5", at(10, 0), at(15, 0), 6000, during(at(12, 30), at(13, 0)))
	healthy(t, p, at(10, 0), at(12, 30), nil)
	healthy(t, p, at(13, 0), at(15, 0), nil)
	for _, in := range []model.Query{{View: "counted", Selection: []model.Term{is("site", "101")}}, {View: "interface", Selection: []model.Term{is("router", "301")}}} {
		in.Kind, in.Step, in.Direction, in.Time = "series", 3600, "out", model.TimeRange{From: at(10, 0), To: at(15, 0)}
		a := ask(t, querier(p, s), in)
		for i, want := range []float64{1, 1, 0.5 - 0.5*75/3600, 1, 1} {
			if math.Abs(*a.Covered[i]-want) > 1e-9 {
				t.Errorf("%s: point %d has %d bytes and is covered %v, want %v", in.View, i, number(a.Total.PointsOut[i]), *a.Covered[i], want)
			}
		}
		if c := a.Info.Coverage; math.Abs(*c.Share-(0.9-0.5*75/18000)) > 1e-9 || c.Status != "incomplete" || !hasNote(a, "For 30 minutes of this period no collector ran, or what it measured still waits in its spool.") {
			t.Errorf("%s: %+v, share %v", in.View, c, *c.Share)
		}
	}
	a := ask(t, querier(p, s), model.Query{View: "counted", Kind: "total", Time: model.TimeRange{From: at(12, 40), To: at(12, 50)}})
	if a.Info.Coverage.Status != "none" || !hasNote(a, "For 10 minutes of this period no collector ran, or") {
		t.Errorf("a period without a collector: %+v", a.Info.Coverage)
	}
}

// TestARouterThatCameLater: the router of S01 is there from 12:00 on, and the collector ran all the time.
func TestARouterThatCameLater(t *testing.T) {
	p, s := database(t), settings()
	healthy(t, p, at(8, 0), at(15, 0), func(site uint32, d model.Direction, when time.Time) float64 {
		if site == s01 && d == model.Out && when.Before(at(12, 0)) {
			return -1
		}
		return 1
	})
	for _, dir := range []apitypes.QueryDirection{"", "out"} {
		a := ask(t, querier(p, s), model.Query{View: "counted", Kind: "total", Direction: dir, Selection: []model.Term{is("site", "101")}, Time: model.TimeRange{From: at(10, 0), To: at(14, 0)}})
		if !hasNote(a, "For 2 hours of this period flo had no router that measures this traffic.") || hasNote(a, "no collector ran") || a.Info.SecondsOut != 7200 {
			t.Errorf("%q: %+v", dir, a.Info.Coverage)
		}
	}
}

// TestALineOfItsOwn: S05 gets traffic from the Internet by a router of its own, which is silent from 12:10 to 12:40. The
// collector then says 0.5, because the routers of the gateway reported. What came in is not known, and the answer names the router.
func TestALineOfItsOwn(t *testing.T) {
	p, s := database(t), settings()
	const own = 306
	s.Routers = append(s.Routers, model.Router{ID: own, Name: "s05-inet-r02", Site: s05})
	s.Interfaces = append(s.Interfaces, line(3061, own, "Te0/0/1", model.RoleFirewall))
	gap := during(at(12, 10), at(12, 40))
	minutes(t, p, s, "203.0.113.200", "198.18.5.10", at(12, 0), at(13, 0), 6000, gap)
	healthy(t, p, at(8, 0), at(15, 0), func(site uint32, _ model.Direction, when time.Time) float64 {
		if site == s05 && gap(when) {
			return 0.5
		}
		return 1
	})
	routerRows(t, p, own, s05, at(8, 0), at(15, 0), gap)
	q := querier(p, s)
	in := model.Query{View: "counted", Kind: "series", Measure: "bits_per_second", Direction: "in", Selection: []model.Term{is("site", "105")}, Time: model.TimeRange{From: at(12, 0), To: at(13, 0)}}
	a := ask(t, q, in)
	for i, v := range a.Total.PointsIn {
		if known := !gap(at(12, i)); (v != nil) != known || known && *v != 800 {
			t.Errorf("minute %d is %v", i, v)
		}
	}
	c := a.Info.Coverage
	if len(c.Silent) != 1 || c.Silent[0].Router.Name != "s05-inet-r02" || c.Status != "incomplete" || !hasNote(a, "What S05 got from the Internet by s05-inet-r02 from December 26, 12:10 to 12:40 is missing.") {
		t.Errorf("%+v", c)
	}
	in.Selection = append(in.Selection, is("far.site", "101")) // what S01 sends does not come by that line
	if a := ask(t, q, in); len(a.Info.Coverage.Silent) != 0 || a.Total.PointsIn[20] == nil || a.Info.Coverage.Status != "complete" {
		t.Errorf("from S01: %+v", a.Info.Coverage)
	}
}

// TestALongActiveTimeout: a router reports a long transfer every 30 minutes, so the end of a new period lacks a part of it.
func TestALongActiveTimeout(t *testing.T) {
	p, s := database(t), settings()
	healthy(t, p, at(8, 0), at(15, 2), nil)
	var rows []string
	for router, ms := range map[uint32]int64{r01: 1_800_000, r02: 61_000} {
		rows = append(rows, row(router, 0, 1, at(15, 0).Unix(), fmt.Sprintf(`{"active_ms":%d}`, ms)))
	}
	load(t, p, "router_state", "router UInt32, domain UInt32, collector UInt16, time UInt32, state String", rows)
	q := querier(p, s)
	const note = "A long transfer shows up to 30 minutes late, because of the active timeout of s01-wan-r01. So the newest amounts are too low."
	for _, c := range []struct {
		site string
		when model.TimeRange
		late bool
	}{{"101", model.TimeRange{Last: "15m"}, true}, {"101", model.TimeRange{From: at(13, 0), To: at(14, 0)}, false}, {"102", model.TimeRange{Last: "15m"}, false}} {
		a := ask(t, q, model.Query{View: "counted", Kind: "total", Direction: "out", Selection: []model.Term{is("site", c.site)}, Time: c.when})
		if hasNote(a, note) != c.late || (a.Info.Coverage.Status == "complete") == c.late {
			t.Errorf("site %s, %+v: %+v", c.site, c.when, a.Info.Coverage)
		}
	}
}

// TestBeforeAGap: a long transfer is reported at the end of the active timeout, and one that ends just before that waits for the inactive
// one. A gap took that report, so the time before it lacks a part.
func TestBeforeAGap(t *testing.T) {
	p, s := database(t), settings()
	silent, off := during(at(10, 5), at(10, 10)), at(12, 0) // from 12:00 on no collector runs for 10 minutes
	healthy(t, p, at(8, 0), off, func(site uint32, d model.Direction, when time.Time) float64 {
		if d == model.Out && site == s01 && silent(when) {
			return 0
		}
		return 1
	})
	healthy(t, p, off.Add(10*time.Minute), at(15, 0), nil)
	load(t, p, "router_1m", "time UInt32, router UInt32, site UInt32, collector UInt16, reporting Bool, records UInt64, lost_records UInt64, sampling UInt32", []string{row(at(14, 0).Unix(), r02, s02, 1, true, 75, 25, 1)})
	load(t, p, "router_state", "router UInt32, domain UInt32, collector UInt16, time UInt32, state String", []string{
		row(r02, 0, 1, at(15, 0).Unix(), `{"active_ms":300000,"idle_ms":30000,"last":"2026-12-26T15:00:00Z"}`),
		row(r02, 7, 1, at(8, 0).Unix(), `{"active_ms":1800000,"idle_ms":30000,"last":"2026-12-26T08:00:00Z"}`)}) // the source that it left when somebody set it up anew
	q := querier(p, s)
	for _, c := range []struct {
		site     string
		from, to time.Time
		share    float64
		note     string
	}{
		{"101", at(10, 4), at(10, 5), 0.5, "Long transfers of s01-wan-r01 from December 26, 10:04 to 10:05 can be missing in part: their reports were due in a gap."},
		{"101", at(10, 0), at(10, 5), 0.875, "from December 26, 10:03 to 10:05 can be missing"},
		{"101", at(10, 3), at(10, 4), 0.875, "from December 26, 10:03 to 10:04 can be missing"}, // a transfer from 10:03:50 to 10:04:49 was due at 10:05:04
		{"101", at(10, 0), at(10, 3), 1, ""},
		{"101", at(10, 10), at(10, 20), 1, ""},
		{"101", at(11, 59), at(12, 0), 0.5, "from December 26, 11:59 to 12:00 can be missing"},
		{"102", at(11, 54), at(11, 56), 0.625, "Long transfers of s02-wan-r01 from December 26, 11:54 to 11:56 can be missing"},
		{"102", at(11, 53), at(11, 54), 1, ""},
		{"102", at(13, 58), at(13, 59), 0.875, "from December 26, 13:58 to 13:59 can be missing"}, // a quarter was lost
	} {
		a := ask(t, q, model.Query{View: "counted", Kind: "series", Step: 60, Direction: "out", Selection: []model.Term{is("site", c.site)}, Time: model.TimeRange{From: c.from, To: c.to}})
		v := a.Info.Coverage
		if last := *a.Covered[len(a.Covered)-1]; math.Abs(*v.Share-c.share) > 1e-9 || (v.Status == "complete") != (c.share == 1) || (last == 1) != (c.share == 1) || len(v.Silent) != 0 || v.Lost != 0 || c.note != "" && !strings.Contains(strings.Join(v.Notes, " "), c.note) {
			t.Errorf("site %s from %s: %+v, share %v, the last minute %v", c.site, c.from.Format("15:04"), v, *v.Share, last)
		}
	}
}

// TestBeforeAGapOfARouterThatRepeatsTheStart: it reports a new flow with the next full minute after the timeout, so up to a minute later.
func TestBeforeAGapOfARouterThatRepeatsTheStart(t *testing.T) {
	p, s := database(t), settings()
	silent := during(at(10, 5), at(10, 10))
	healthy(t, p, at(8, 0), at(15, 0), func(site uint32, d model.Direction, when time.Time) float64 {
		if d == model.Out && site == s01 && silent(when) {
			return 0
		}
		return 1
	})
	load(t, p, "router_state", "router UInt32, domain UInt32, collector UInt16, time UInt32, state String", []string{row(r01, 0, 1, at(15, 0).Unix(), `{"active_ms":60000,"idle_ms":15000,"repeats":true}`)})
	q := querier(p, s)
	for minute, share := range map[int]float64{4: 0.5, 3: 0.5, 2: 0.875, 1: 1} {
		a := ask(t, q, model.Query{View: "counted", Kind: "total", Direction: "out", Selection: []model.Term{is("site", "101")}, Time: model.TimeRange{From: at(10, minute), To: at(10, minute+1)}})
		if v := a.Info.Coverage; math.Abs(*v.Share-share) > 1e-9 || (v.Status == "complete") != (share == 1) {
			t.Errorf("10:0%d: %s, share %v, want %v", minute, v.Status, *v.Share, share)
		}
	}
}

// TestSilentSince: a silence has its true beginning, however short the period is.
func TestSilentSince(t *testing.T) {
	p, s := database(t), settings()
	gap := during(at(10, 5), at(16, 0))
	healthy(t, p, at(8, 0), at(15, 0), func(site uint32, d model.Direction, when time.Time) float64 {
		if site == s01 && d == model.Out && gap(when) {
			return 0
		}
		return 1
	})
	for _, last := range []string{"6h", "1h", "5m"} {
		c := ask(t, querier(p, s), model.Query{View: "counted", Kind: "total", Direction: "out", Selection: []model.Term{is("site", "101")}, Time: model.TimeRange{Last: last}}).Info.Coverage
		if len(c.Silent) != 1 || !c.Silent[0].From.Equal(at(10, 5)) || !c.Silent[0].To.IsZero() {
			t.Errorf("last %s: %+v", last, c.Silent)
		}
	}
}

// TestATrendWithAGap: the small line of a row has no point where one of its two directions is not known.
func TestATrendWithAGap(t *testing.T) {
	p, s := database(t), settings()
	gap := during(at(11, 0), at(11, 30))
	minutes(t, p, s, "198.18.1.10", "198.18.200.5", at(10, 0), at(12, 0), 9000, gap)
	minutes(t, p, s, "198.18.200.5", "198.18.1.10", at(10, 0), at(12, 0), 1500, nil)
	healthy(t, p, at(8, 0), at(12, 0), func(site uint32, d model.Direction, when time.Time) float64 {
		if site == s01 && d == model.Out && gap(when) {
			return 0
		}
		return 1
	})
	in := model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"near.site"}, Trend: true, Measure: "bits_per_second", Selection: []model.Term{is("site", "101")}, Time: model.TimeRange{From: at(10, 0), To: at(12, 0)}}
	for dir, want := range map[apitypes.QueryDirection]float64{"": 1400, "in": 200} {
		in.Direction = dir
		a := ask(t, querier(p, s), in)
		for i, v := range a.Rows[0].Trend {
			when := at(10, 0).Add(2 * time.Hour / time.Duration(len(a.Rows[0].Trend)) * time.Duration(i))
			if known := dir == "in" || !gap(when); (v != nil) != known || known && *v != want {
				t.Errorf("%q at %s: %v, want %v", dir, when.Format("15:04"), v, want)
			}
		}
	}
}
