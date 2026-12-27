package capacity_test

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

const gigabit = 1_000_000_000

// aShortPeriod: without counters the flows are asked, also where a reading could still be on its way.
func (p *played) aShortPeriod(t *testing.T) {
	for last, enough := range map[string]bool{"5m": false, "10m": true, "15m": true} {
		all := p.circuits(t, model.Focus{Time: model.TimeRange{Last: last}})
		u := find(t, all.Items, "S01 main")
		if u.In.Average == nil || *u.In.Average == 0 || u.In.Peak == nil || u.Coverage.Status != apitypes.CoverageStatusComplete || (u.In.P95 != nil) != enough {
			t.Errorf("%s: %+v", last, u)
		}
		if said := strings.Contains(strings.Join(all.Info.Coverage.Notes, " "), "This period has none"); said == enough {
			t.Errorf("%s: %q", last, all.Info.Coverage.Notes)
		}
	}
}

// aPeriodToCome: nothing is known of it. The traffic of now is no answer.
func (p *played) aPeriodToCome(t *testing.T) {
	when := model.TimeRange{From: end.AddDate(3, 0, 0), To: end.AddDate(3, 0, 1)}
	all := p.circuits(t, model.Focus{Time: when})
	for _, u := range all.Items {
		if u.In.Average != nil || u.In.P95 != nil || u.In.Peak != nil || u.Coverage.Status != apitypes.CoverageStatusNone {
			t.Fatalf("%+v", u)
		}
	}
	if c := all.Info.Coverage; c.Status != apitypes.CoverageStatusNone || !slices.Equal(c.Notes, []string{query.NotYet}) || !all.Info.From.Equal(when.From) || !all.Info.To.Equal(when.From) {
		t.Errorf("%+v", all.Info)
	}
	u, err := p.Usual(t.Context(), read, apitypes.UsualQuery{Measure: apitypes.MeasureBitsPerSecond, Time: when})
	if err != nil || len(u.Value) != 0 || u.Info.Coverage.Status != apitypes.CoverageStatusNone {
		t.Errorf("what is usual: %+v %v", u, err)
	}
	none := p.circuits(t, model.Focus{Time: model.TimeRange{Last: "1h"}, Selection: []model.Term{{Field: "site", Values: []string{strconv.Itoa(int(p.now.Sites[siteAt(p.now, "S01")].ID))}}, {Field: "site", Values: []string{strconv.Itoa(int(p.now.Sites[siteAt(p.now, "S02")].ID))}}}})
	if len(none.Items) != 0 || none.Info.Coverage.Status != apitypes.CoverageStatusNone {
		t.Errorf("of no circuit: %+v", none.Info.Coverage)
	}
}

// samePercentile: the page of an interface asks for the same figure, whenever the period begins.
func (p *played) samePercentile(t *testing.T) {
	for shift := range 4 {
		to := end.Add(-time.Duration(shift) * 5 * time.Minute)
		all := p.circuits(t, model.Focus{Time: model.TimeRange{From: to.Add(-24 * time.Hour), To: to}})
		for _, name := range []string{"S01 main", "S02 main"} {
			u, line := find(t, all.Items, name), circuit(p.now, name).Interface
			got, err := p.Percentiles(t.Context(), read, line, to.Add(-24*time.Hour), to)
			if err != nil || got.In == nil || *got.In != *u.In.P95 || *got.Out != *u.Out.P95 || got.Mean != 15*time.Minute || got.Counters != u.FromCounters {
				t.Errorf("%s to %s: %+v, and the list has %v and %v: %v", name, to.Format(time.TimeOnly), got, *u.In.P95, *u.Out.P95, err)
			}
		}
	}
	if got, err := p.Percentiles(t.Context(), read, circuit(p.now, "S01 main").Interface, end.AddDate(0, 0, -40), end); err != nil || got.Mean != time.Hour || got.In == nil {
		t.Errorf("40 days: %+v %v", got, err)
	}
}

// limits: 2,000 circuits, 50 beside one, 800 points and 24 days, as in the contract. And the answer about one circuit says how complete
// that one is, and not another one of its site.
func (p *played) limits(t *testing.T) {
	now, main := *p.now, circuit(p.now, "S01 main")
	silent := model.Interface{ID: 99999, Router: 88888, Name: "Te0/0/9"}
	now.Interfaces = append(slices.Clone(now.Interfaces), silent)
	now.Routers = append(slices.Clone(now.Routers), model.Router{ID: silent.Router, Name: "s01-wan-r09", Site: p.now.Sites[siteAt(p.now, "S01")].ID})
	now.Circuits = slices.Clone(now.Circuits)
	for i := range 2100 {
		now.Circuits = append(now.Circuits, model.Circuit{ID: uint32(100_000 + i), Name: "S01 more " + strconv.Itoa(i), Interface: silent.ID, RateIn: gigabit, RateOut: gigabit})
	}
	many := &played{Service: service(p.pool, &now)}
	all := many.circuits(t, model.Focus{Time: model.TimeRange{Last: "1h"}})
	if len(all.Items) != 2000 || !strings.Contains(strings.Join(all.Info.Coverage.Notes, " "), "first 2,000 of 2,1") {
		t.Errorf("%d circuits, %q", len(all.Items), all.Info.Coverage.Notes)
	}
	f, err := many.Forecast(t.Context(), read, int64(main.ID), model.Focus{Time: model.TimeRange{Last: "31d"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Beside) != 50 || len(f.In) != 744 || f.Step != 3600 || f.Info.Step != 3600 {
		t.Errorf("%d circuits beside it, %d points of %d seconds, and info says %d", len(f.Beside), len(f.In), f.Step, f.Info.Step)
	}
	if f, err = many.Forecast(t.Context(), read, int64(main.ID), model.Focus{Time: model.TimeRange{Last: "24h"}}); err != nil {
		t.Fatal(err)
	}
	if c := f.Info.Coverage; f.Beside[0].Coverage.Status == apitypes.CoverageStatusComplete && f.Beside[49].Coverage.Status == apitypes.CoverageStatusComplete || c.Status != apitypes.CoverageStatusComplete || *c.Share != 1 {
		t.Errorf("the circuit is complete, and the answer says %+v", c)
	}
	u, err := p.Usual(t.Context(), read, apitypes.UsualQuery{Measure: "bits_per_second", Time: model.TimeRange{Last: "40d"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(u.Value) < 24*24-1 || len(u.Value) > 24*24 || !strings.Contains(strings.Join(u.Info.Coverage.Notes, " "), "24 days at most") {
		t.Errorf("40 days have %d hours, %q", len(u.Value), u.Info.Coverage.Notes)
	}
}

// minutesThatAreGone: the summary by the minute is kept for 30 days, and the routers are known for longer. What it does not have any
// more is missing.
func (p *played) minutesThatAreGone(t *testing.T) {
	since := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	if err := chdb.Exec(t.Context(), p.pool, "ALTER TABLE interface_1m DELETE WHERE time < toDateTime("+strconv.FormatInt(since.Unix(), 10)+", 'UTC') SETTINGS mutations_sync = 2"); err != nil {
		t.Fatal(err)
	}
	later := &played{Service: service(p.pool, p.now)} // it has not read yet since when there are minutes
	all := later.circuits(t, model.Focus{Time: model.TimeRange{Last: "14d"}, Search: "circuit:\"S01 main\""})
	u, want := find(t, all.Items, "S01 main"), end.Sub(since).Hours()/24/14
	if u.FromCounters || u.Coverage.Status != apitypes.CoverageStatusIncomplete || math.Abs(*u.Coverage.Share-want) > 0.001 || math.Abs(*all.Info.Coverage.Share-want) > 0.001 || all.Info.Coverage.Status != apitypes.CoverageStatusIncomplete {
		t.Errorf("of 14 days %.3f is there. The circuit says %+v, and all together %+v", want, u.Coverage, all.Info.Coverage)
	}
}

// theNamesOfFields are those that people see.
func (p *played) theNamesOfFields(t *testing.T) {
	notes := p.circuits(t, model.Focus{Time: model.TimeRange{Last: "1h"}, Search: "far.site_kind:field far.site:S01"}).Info.Coverage.Notes
	if !strings.Contains(strings.Join(notes, " "), "Far kind of site, Far site in the selection") {
		t.Errorf("%q", notes)
	}
}

// otherSteps: snmp.counters_every goes from 1 to 15 minutes. With each step a healthy counter is complete, and its peak is known.
func (p *played) otherSteps(t *testing.T) {
	line := circuit(p.now, "S03 main")
	for _, every := range []time.Duration{time.Minute, 15 * time.Minute} {
		if err := chdb.Exec(t.Context(), p.pool, "TRUNCATE TABLE interface_counter"); err != nil {
			t.Fatal(err)
		}
		p.counters(t, line, end.Add(-26*time.Hour), end, every, 0.97*float64(line.RateIn))
		s := service(p.pool, p.now)
		s.Step = func() time.Duration { return every }
		u := find(t, (&played{Service: s}).circuits(t, model.Focus{Time: model.TimeRange{Last: "24h"}, Search: "S03"}).Items, line.Name)
		if !u.FromCounters || u.Coverage.Status != apitypes.CoverageStatusComplete || u.In.Peak == nil || math.Abs(*u.In.Peak/float64(line.RateIn)-0.97) > 1e-4 || *u.In.MinutesOver80 < 23*60 {
			t.Errorf("a reading each %s: %+v", every, u)
		}
	}
}
