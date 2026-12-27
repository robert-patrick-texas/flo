package query

import (
	"bytes"
	"errors"
	"math"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// steady has 1000 bytes from S01 in the first second of each step, and full coverage.
func steady(t *testing.T, p *chpool.Pool, s *model.Settings, from, to time.Time, step time.Duration) {
	t.Helper()
	var list []talk
	for at := from; at.Before(to); at = at.Add(step) {
		x := between(s, "198.18.1.10", "198.18.200.5", at, 1000)
		x.to = x.from + 1000
		list = append(list, x)
	}
	store(t, p, counted(list))
	healthy(t, p, from, to.Add(2*time.Minute), nil) // it goes on, so nothing is missing before the end
}

func inZone(t *testing.T, name string, clock time.Time) func(*Options) {
	t.Helper()
	zone, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return func(o *Options) {
		c := new(model.TestClock)
		c.Set(clock)
		o.Clock, o.Zone = c, func() *time.Location { return zone }
	}
}

// TestDaysOverAClockChange: each point of a day begins at midnight, also after the clocks changed, and has its own hours.
func TestDaysOverAClockChange(t *testing.T) {
	p, s := database(t), settings()
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	day := func(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, zone) }
	steady(t, p, s, day(3, 6), day(3, 11), time.Hour)
	steady(t, p, s, day(10, 30), day(11, 4), time.Hour)
	q := querier(p, s, inZone(t, "America/New_York", now))
	for _, c := range []struct {
		from, to time.Time
		step     int64
		want     []uint64
		first    [2]string // the first point after the change, and the one after that
	}{
		{day(10, 30), day(11, 4), 86400, []uint64{24, 24, 25, 24, 24}, [2]string{"Nov 2 00:00", "Nov 3 00:00"}},
		{day(3, 6), day(3, 11), 86400, []uint64{24, 24, 23, 24, 24}, [2]string{"Mar 9 00:00", "Mar 10 00:00"}},
		{day(11, 1), day(11, 2), 6 * 3600, []uint64{7, 6, 6, 6}, [2]string{"Nov 1 18:00", ""}},
	} {
		for _, more := range [][]model.Term{nil, {is("protocol", "6")}} { // from the summary, and from the records
			a := ask(t, q, model.Query{View: "counted", Kind: "series", Step: c.step, Selection: append(more, is("site", "101")), Time: model.TimeRange{From: c.from, To: c.to}})
			if int(a.Points) != len(c.want) || len(a.Starts) != len(c.want) || len(a.Total.PointsOut) != len(c.want) || len(a.Covered) != len(c.want) {
				t.Fatalf("%d points, begun at %v: %v", a.Points, a.Starts, a.Total.PointsOut)
			}
			for i, n := range c.want {
				if number(a.Total.PointsOut[i]) != n*1000 || a.Covered[i] == nil || *a.Covered[i] != 1 {
					t.Errorf("from %s, %v has %d, want %d", a.Info.Resolution, a.Starts[i].In(zone), number(a.Total.PointsOut[i]), n*1000)
				}
			}
			for i, want := range c.first {
				if want != "" && a.Starts[3+i].In(zone).Format("Jan 2 15:04") != want {
					t.Errorf("point %d begins %v, want %s", 3+i, a.Starts[3+i].In(zone), want)
				}
			}
		}
	}
	if a := ask(t, q, model.Query{View: "counted", Kind: "series", Step: 86400, Time: model.TimeRange{From: day(11, 2), To: day(11, 4)}}); a.Starts != nil || a.Points != 2 {
		t.Errorf("without a change: %v, %d points", a.Starts, a.Points)
	}
}

// TestTheDayBefore: a day against the day before is a whole day, also where one of them has 25 hours or 23.
func TestTheDayBefore(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	q := querier(nil, settings(), inZone(t, "America/New_York", now))
	date := func(month time.Month, d, h, m int) time.Time { return time.Date(2026, month, d, h, m, 0, 0, zone) }
	twice := date(11, 1, 1, 30) // the clock shows 01:30 again an hour later
	for _, c := range []struct{ from, to, a, b time.Time }{
		{date(11, 1, 0, 0), date(11, 2, 0, 0), date(10, 31, 0, 0), date(11, 1, 0, 0)},
		{date(11, 2, 0, 0), date(11, 3, 0, 0), date(11, 1, 0, 0), date(11, 2, 0, 0)},
		{date(3, 8, 0, 0), date(3, 8, 14, 0), date(3, 7, 0, 0), date(3, 7, 14, 0)},
		{twice, twice.Add(time.Hour), date(10, 31, 1, 30), date(10, 31, 2, 30)},
	} {
		a, b, err := q.other(apitypes.Compare{With: "day-before"}, c.from, c.to)
		if err != nil || !a.Equal(c.a) || !b.Equal(c.b) {
			t.Errorf("before %v to %v: %v to %v, %v", c.from, c.to, a, b, err)
		}
	}
}

// TestTheRateOfAnHourOfTheDay: 1000 bytes an hour are the same rate at each hour, on each day of the week and over all.
func TestTheRateOfAnHourOfTheDay(t *testing.T) {
	p, s := database(t), settings()
	from, to := at(12, 0).AddDate(0, 0, -3), at(0, 0) // the afternoon hours are there three times, the others twice
	steady(t, p, s, from, to, time.Hour)
	q := querier(p, s)
	for _, by := range [][]string{{"hour"}, {"weekday", "hour"}, {"hour", "app"}} {
		for _, more := range [][]model.Term{nil, {is("protocol", "6")}} {
			a := ask(t, q, model.Query{View: "counted", Kind: "cross", Measure: "bits_per_second", GroupBy: by, Limit: 24, Selection: append(more, is("site", "101")), Time: model.TimeRange{From: from, To: to}, Compare: apitypes.Compare{With: "previous"}})
			if len(a.Rows) < 24 {
				t.Errorf("by %v: %d rows", by, len(a.Rows))
			}
			for _, r := range append(a.Rows, a.Total) {
				if r.Out == nil || *r.Out < 2.2222 || *r.Out > 2.2223 {
					t.Errorf("by %v from %s, %v: %v", by, a.Info.Resolution, r.Key, r.Out)
				}
			}
		}
	}
	if _, err := q.Query(t.Context(), operator, model.Query{View: "counted", Kind: "series", Measure: "bits_per_second", GroupBy: []string{"hour"}, Time: lastHours(6)}); err == nil {
		t.Error("the points of an hour of the day have a rate")
	}
}

// TestHalfAnHour: in July this zone is 10 and a half hours ahead, and in December 11.
func TestHalfAnHour(t *testing.T) {
	p, s := database(t), settings()
	zone, err := time.LoadLocation("Australia/Lord_Howe")
	if err != nil {
		t.Fatal(err)
	}
	from := time.Date(2026, 7, 11, 0, 10, 0, 0, zone)
	steady(t, p, s, from, from.Add(time.Minute), time.Hour)
	a := ask(t, querier(p, s, inZone(t, "Australia/Lord_Howe", now)), model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"hour"}, Time: model.TimeRange{From: from.Add(-100 * time.Hour), To: from.Add(100 * time.Hour)}})
	if len(a.Rows) != 1 || a.Rows[0].Key[0].Id != "0" {
		t.Errorf("a flow at ten past midnight, from %s: %+v", a.Info.Resolution, a.Rows)
	}
}

// TestTheNewestTwoMinutes: nobody knows yet what they hold, however the period is asked for.
func TestTheNewestTwoMinutes(t *testing.T) {
	p, s := database(t), settings()
	steady(t, p, s, at(14, 50), at(15, 2), time.Minute)
	q := querier(p, s)
	for _, from := range []time.Time{at(15, 0), at(15, 1)} {
		a := ask(t, q, model.Query{View: "counted", Kind: "series", Time: model.TimeRange{From: from, To: at(15, 2)}})
		if a.Total.Out != nil || a.Info.Coverage.Status != "none" || !hasNote(a, "newest full minute") || hasNote(a, "no collector") {
			t.Errorf("from %v: %+v, %+v", from, a.Total, a.Info.Coverage)
		}
	}
	if a := ask(t, q, model.Query{View: "counted", Kind: "total", Time: model.TimeRange{From: at(14, 59), To: at(15, 2)}}); both(a.Total) != [2]uint64{0, 1000} || a.Info.Coverage.Status != "complete" {
		t.Errorf("%v, %+v", both(a.Total), a.Info.Coverage)
	}
}

// TestCompareEqualLengths: the minutes of the older period have expired, so only its whole hours are known. Steady traffic
// has not changed.
func TestCompareEqualLengths(t *testing.T) {
	p, s := database(t), settings()
	d := func(days, h, m int) time.Time { return at(h, m).AddDate(0, 0, -days) }
	for _, day := range []int{50, 35, 0} {
		steady(t, p, s, d(day, 8, 0), d(day, 14, 0), time.Minute)
	}
	for table, days := range map[string]int{"flow": 10, "site_pair_1m": 30, "range_pair_5m": 30, "outside_5m": 30, "interface_1m": 30, "host_5m": 30} {
		if err := chdb.Exec(t.Context(), p, "ALTER TABLE "+table+" DELETE WHERE time < toDateTime("+itoa(d(days, 0, 0).Unix())+") SETTINGS mutations_sync = 2"); err != nil {
			t.Fatal(err)
		}
	}
	q := querier(p, s)
	query := func(from, to time.Time, measure apitypes.Measure) *model.Answer {
		return ask(t, q, model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"near.site"}, Measure: measure, Order: "change", Time: model.TimeRange{From: from, To: to},
			Compare: apitypes.Compare{With: "period", Period: model.TimeRange{From: from.AddDate(0, 0, -35), To: to.AddDate(0, 0, -35)}}})
	}
	a := query(d(0, 9, 50), d(0, 13, 10), "bytes")
	if r := a.Rows[0]; number(r.Out) != 180_000 || number(r.BeforeOut) != 180_000 || !a.Info.From.Equal(d(0, 10, 0)) || !a.Info.To.Equal(d(0, 13, 0)) || !hasNote(a, "steps of 1 hour") ||
		a.Info.Coverage.Status != "complete" || a.Before.Coverage.Status != "complete" {
		t.Errorf("now %v, before %v, %+v", number(r.Out), number(r.BeforeOut), a.Info)
	}
	if a := query(d(0, 9, 50), d(0, 13, 10), "bits_per_second"); !a.Info.From.Equal(d(0, 9, 50)) || *a.Rows[0].Out != *a.Rows[0].BeforeOut {
		t.Errorf("a rate: %+v, %+v", a.Rows[0], a.Info)
	}
	// No whole hour is in it: the amounts do not compare, and the answer says so.
	if a := query(d(0, 9, 10), d(0, 9, 50), "bytes"); a.Before.Coverage.Status != "incomplete" || len(a.Before.Coverage.Notes) == 0 {
		t.Errorf("%+v", a.Before)
	}
}

// TestTheBusiestHour: a rate is ranked by the time that each hour of the day has. In 25 hours, 14:00 is there twice.
func TestTheBusiestHour(t *testing.T) {
	p, s := database(t), settings()
	from, to := at(14, 0).AddDate(0, 0, -1), at(15, 0)
	var list []talk
	for h := from; h.Before(to); h = h.Add(time.Hour) {
		n := uint64(1000)
		if h.Hour() == 3 {
			n = 1500
		}
		x := between(s, "198.18.1.10", "198.18.200.5", h, n)
		x.to = x.from + 1000
		list = append(list, x)
	}
	store(t, p, counted(list))
	healthy(t, p, from, to, nil)
	q := querier(p, s)
	in := model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"hour"}, Limit: 1, Time: model.TimeRange{From: from, To: to}}
	for measure, want := range map[apitypes.Measure]string{"bits_per_second": "03:00", "bytes": "14:00"} {
		for _, order := range []apitypes.QueryOrder{"", "out"} {
			in.Measure, in.Order = measure, order
			if a := ask(t, q, in); len(a.Rows) != 1 || a.Rows[0].Key[0].Name != want {
				t.Errorf("by %s, order %q: %+v, want %s", measure, order, a.Rows, want)
			}
		}
	}
	in.Measure, in.Order, in.GroupBy, in.Limit = "bits_per_second", "", []string{"weekday", "near.site", "hour"}, 50
	last := math.Inf(1)
	for _, r := range ask(t, q, in).Rows {
		if *r.Out > last {
			t.Errorf("%s %s has %v, after %v", r.Key[0].Name, r.Key[2].Name, *r.Out, last)
		}
		last = *r.Out
	}
}

// TestAnExportOverAClockChange: the file has the times of the answer.
func TestAnExportOverAClockChange(t *testing.T) {
	p, s := database(t), settings()
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	day := func(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, zone) }
	steady(t, p, s, day(10, 30), day(11, 4), time.Hour)
	q := querier(p, s, inZone(t, "America/New_York", now))
	in := model.Query{View: "counted", Kind: "series", Step: 86400, Selection: []model.Term{is("site", "101")}, Time: model.TimeRange{From: day(10, 30), To: day(11, 4)}}
	for _, format := range []apitypes.ExportRequestFormat{"csv", "json"} {
		var file bytes.Buffer
		if _, _, err := q.Export(t.Context(), operator, apitypes.ExportRequest{Format: format, Query: in}, &file); err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"2026-11-01T04:00:00Z", "2026-11-02T05:00:00Z", "2026-11-03T05:00:00Z"} {
			if !strings.Contains(file.String(), want) {
				t.Errorf("%s lacks %s: %s", format, want, file.String())
			}
		}
	}
}

// TestARateByTheHourWithoutCoverage: no minute has data, so no row has a rate.
func TestARateByTheHourWithoutCoverage(t *testing.T) {
	p, s := database(t), settings()
	store(t, p, counted([]talk{between(s, "198.18.1.10", "198.18.200.5", at(12, 0), 1000)}))
	a := ask(t, querier(p, s), model.Query{View: "counted", Kind: "ranking", Measure: "bits_per_second", GroupBy: []string{"hour"}, Time: lastHours(6)})
	if len(a.Rows) != 1 || a.Rows[0].Out != nil {
		t.Errorf("%+v", a.Rows)
	}
}

// TestMeasuredSitesOverAClockChange: steps of two hours begin at another hour of UTC after the change. The minute that nobody measured
// takes away the step that it is in, and no other one.
func TestMeasuredSitesOverAClockChange(t *testing.T) {
	p, s := database(t), settings()
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	from, to := time.Date(2026, 10, 31, 0, 0, 0, 0, zone), time.Date(2026, 11, 3, 0, 0, 0, 0, zone)
	gap := time.Date(2026, 11, 2, 9, 30, 0, 0, zone)
	healthy(t, p, from, to, func(_ uint32, _ model.Direction, m time.Time) float64 {
		if m.Equal(gap) {
			return 0
		}
		return 1
	})
	q := querier(p, s, inZone(t, "America/New_York", now))
	a := ask(t, q, model.Query{View: "counted", Kind: "series", Step: 7200, Time: model.TimeRange{From: from, To: to}})
	got, err := q.MeasuredSites(t.Context(), reader, from, to, a.Starts, a.Info.Step)
	if err != nil || len(a.Starts) != 36 {
		t.Fatalf("%d steps, %v", len(a.Starts), err)
	}
	cells := got[SiteDirection{s01, model.Out}].Cells
	for i, at := range a.Starts {
		if want := at.After(gap) || !at.Add(2*time.Hour).After(gap); cells[int64(i)] != want {
			t.Errorf("the step from %s is whole: %v", at.In(zone), cells[int64(i)])
		}
	}
}

// TestASilentDatabase: who waits for a turn learns after 5 seconds that the database does not answer, and not that the question was slow.
func TestASilentDatabase(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q, begin := New(Options{}), time.Now()
		q.turn <- struct{}{} // somebody asks, and gets no answer
		_, err := q.Newest(t.Context())
		if p, ok := errors.AsType[apitypes.Problem](err); !ok || p.Code != "database_away" {
			t.Errorf("%v", err)
		}
		if took := time.Since(begin); took != newestTime {
			t.Errorf("after %s", took)
		}
		<-q.turn
		q.fault, q.read = away, time.Now()
		if _, err := q.Newest(t.Context()); err == nil || time.Since(begin) != newestTime {
			t.Errorf("the fault is kept for a moment: %v after %s", err, time.Since(begin))
		}
	})
}
