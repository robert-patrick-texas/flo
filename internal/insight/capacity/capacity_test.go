package capacity_test

import (
	"context"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/insight/capacity"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

var (
	end     = time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC) // a Wednesday
	operate = model.Viewer{Key: "account:100", Account: 100, Name: "Example Operator", Role: model.Operator}
	read    = model.Viewer{Key: "account:101", Account: 101, Name: "Example Reader", Role: model.ReadOnly}
)

const days = 15

// played is a small network with days of traffic whose totals are known.
type played struct {
	*capacity.Service
	pool  *chpool.Pool
	truth *model.Truth
	now   *model.Settings
}

func play(t *testing.T) *played {
	t.Helper()
	pool := testdb.ClickHouse(t)
	s, err := flogen.Load("../../../testdata/scenarios/history.toml")
	if err != nil {
		t.Fatal(err)
	}
	s.Network.Sites, s.Network.SiteList = 0, []int{1, 2, 3, 99}
	s.Traffic.RecordsPerSecond = 3
	r := &flogen.Run{Scenario: s}
	if err := r.Prepare(); err != nil {
		t.Fatal(err)
	}
	h := &flogen.History{Pool: pool, Run: r, Days: days, Records: 3_000_000, To: end}
	p := &played{pool: pool, now: r.Network.Settings}
	if p.truth, err = h.Fill(t.Context(), func(string) {}); err != nil {
		t.Fatal(err)
	}
	p.Service = service(pool, p.now)
	return p
}

func service(pool *chpool.Pool, now *model.Settings) *capacity.Service {
	clock := new(model.TestClock)
	clock.Set(end.Add(2*time.Minute + 5*time.Second)) // Settled gives end
	return &capacity.Service{Settings: fake.Settings{S: now}, Step: func() time.Duration { return 5 * time.Minute },
		Questions: query.New(query.Options{Pool: pool, Settings: fake.Settings{S: now}, Directory: fake.Directory{}, Clock: clock, Limits: func() query.Limits {
			return query.Limits{Timeout: time.Minute, Memory: 8 << 30, ReadRecords: 5e9, AtOnce: 16, PerAccount: 6, Cores: 8}
		}}),
		Stored: func(context.Context, model.Viewer) (map[int64]apitypes.Circuit, error) {
			out := map[int64]apitypes.Circuit{}
			for _, c := range now.Circuits {
				out[int64(c.ID)] = apitypes.Circuit{Id: int64(c.ID), Name: c.Name, Backup: c.Backup, RateIn: int64(c.RateIn), RateOut: int64(c.RateOut), Enabled: true}
			}
			return out, nil
		}}
}

func (p *played) circuits(t *testing.T, in model.Focus) *apitypes.CircuitUses {
	t.Helper()
	out, err := p.Circuits(t.Context(), read, in)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func find(t *testing.T, list []apitypes.CircuitUse, name string) *apitypes.CircuitUse {
	t.Helper()
	i := slices.IndexFunc(list, func(u apitypes.CircuitUse) bool { return u.Circuit.Name == name })
	if i < 0 {
		t.Fatalf("%s is not in the list", name)
	}
	return &list[i]
}

func (p *played) line(c *model.Circuit) (name string, x *model.Interface) {
	i := slices.IndexFunc(p.now.Interfaces, func(x model.Interface) bool { return x.ID == c.Interface })
	x = &p.now.Interfaces[i]
	r := slices.IndexFunc(p.now.Routers, func(r model.Router) bool { return r.ID == x.Router })
	return p.now.Routers[r].Name + ":" + x.Name, x
}

// TestCapacity plays days of traffic once: making them takes the most time. The tests from the fourth on change what is stored.
func TestCapacity(t *testing.T) {
	p := play(t)
	for _, x := range []struct {
		name string
		run  func(*testing.T)
	}{{"against the truth", p.againstTheTruth}, {"selections", p.selections}, {"a short period", p.aShortPeriod}, {"a period to come", p.aPeriodToCome}, {"the same percentile", p.samePercentile}, {"the names of fields", p.theNamesOfFields}, {"limits", p.limits}, {"usual", p.usual}, {"a poor week", p.aPoorWeek}, {"a poor hour", p.aPoorHour}, {"an idle line", p.anIdleLine}, {"counters first", p.countersFirst}, {"a silent router", p.aSilentRouter}, {"the one that knows more", p.theOneThatKnowsMore}, {"other steps", p.otherSteps}, {"minutes that are gone", p.minutesThatAreGone}, {"a new flo", p.aNewFlo}} {
		t.Run(x.name, x.run)
	}
}

// againstTheTruth: the mean of each circuit over all days is that of the truth file, and the 95th percentile is the one
// that the query layer gives for the same quarters of an hour.
func (p *played) againstTheTruth(t *testing.T) {
	all := p.circuits(t, model.Focus{Time: model.TimeRange{From: end.AddDate(0, 0, -days), To: end}})
	if len(all.Items) != len(p.now.Circuits) || len(all.Items) == 0 {
		t.Fatalf("%d circuits, and the network has %d", len(all.Items), len(p.now.Circuits))
	}
	for i := range p.now.Circuits {
		c := &p.now.Circuits[i]
		name, _ := p.line(c)
		u, want := find(t, all.Items, c.Name), p.truth.Interfaces[name]
		for way, x := range map[string][2]float64{"in": {*u.In.Average, float64(want.In.Bytes)}, "out": {*u.Out.Average, float64(want.Out.Bytes)}} {
			if bytes := x[0] / 8 * days * 86400; math.Abs(bytes-x[1]) > 1 {
				t.Errorf("%s %s: %.0f bytes, and the truth is %.0f", c.Name, way, bytes, x[1])
			}
		}
		if u.FromCounters || u.Coverage.Status != apitypes.CoverageStatusComplete {
			t.Errorf("%s: from counters %v, coverage %+v", c.Name, u.FromCounters, u.Coverage)
		}
	}
	if !slices.IsSortedFunc(all.Items, func(a, b apitypes.CircuitUse) int {
		full := func(u apitypes.CircuitUse) float64 {
			return max(*u.In.P95/float64(u.In.Rate), *u.Out.P95/float64(u.Out.Rate))
		}
		return int(math.Copysign(1, full(b)-full(a)))
	}) {
		t.Error("the fullest circuit is not the first one")
	}
	day := p.circuits(t, model.Focus{Time: model.TimeRange{Last: "24h"}})
	for _, u := range day.Items {
		p.sameAsASeries(t, &u)
	}
}

// sameAsASeries asks the query layer for the points of a circuit, and takes the 95th percentile and the peak by hand.
func (p *played) sameAsASeries(t *testing.T, u *apitypes.CircuitUse) {
	t.Helper()
	rank := func(step int64) (in, out []float64) {
		a, err := p.Questions.Query(t.Context(), read, model.Query{View: "interface", Kind: "series", Measure: "bits_per_second", Step: step, Time: model.TimeRange{Last: "24h"}, Selection: []model.Term{{Field: "circuit", Values: []string{strconv.FormatInt(u.Circuit.Id, 10)}}}})
		if err != nil {
			t.Fatal(err)
		}
		for i := range a.Total.PointsIn {
			in, out = append(in, *a.Total.PointsIn[i]), append(out, *a.Total.PointsOut[i])
		}
		slices.Sort(in)
		slices.Sort(out)
		return in, out
	}
	in, out := rank(900)
	peakIn, peakOut := rank(300)
	last := len(peakIn) - 1
	for what, x := range map[string][2]float64{"p95 in": {*u.In.P95, in[91]}, "p95 out": {*u.Out.P95, out[91]}, "peak in": {*u.In.Peak, peakIn[last]}, "peak out": {*u.Out.Peak, peakOut[last]}} {
		if len(in) != 96 || math.Abs(x[0]-x[1]) > 1e-4*x[1]+1 {
			t.Errorf("%s: %s is %v, and by its points %v (%d points)", u.Circuit.Name, what, x[0], x[1], len(in))
		}
	}
}

// counters writes readings of a circuit's interface that say more than the flows do. The newest one is on its way.
func (p *played) counters(t *testing.T, c *model.Circuit, from, to time.Time, every time.Duration, bits float64) {
	t.Helper()
	_, x := p.line(c)
	seconds := int(every.Seconds())
	long := strconv.Itoa(seconds)
	err := chdb.Exec(t.Context(), p.pool, "INSERT INTO interface_counter (time, router, interface, seconds, in_bytes, out_bytes, source) SELECT toDateTime(77 + "+strconv.FormatInt(from.Unix(), 10)+" + "+long+" * number, 'UTC'), "+
		strconv.Itoa(int(x.Router))+", "+strconv.Itoa(int(x.Indexes[len(x.Indexes)-1].Index))+", "+long+", "+strconv.Itoa(int(bits/8)*seconds)+", "+strconv.Itoa(int(bits/80)*seconds)+", 'snmp' FROM numbers("+strconv.Itoa(int(to.Sub(from)/every)-1)+")")
	if err != nil {
		t.Fatal(err)
	}
}

func circuit(s *model.Settings, name string) *model.Circuit {
	return &s.Circuits[slices.IndexFunc(s.Circuits, func(c model.Circuit) bool { return c.Name == name })]
}

// countersFirst: the counters of an interface win over its flows where they know the period. With a few hours of them, a week
// comes from the flows.
func (p *played) countersFirst(t *testing.T) {
	main := circuit(p.now, "S01 main")
	p.counters(t, main, end.Add(-26*time.Hour), end, 5*time.Minute, 0.9*float64(main.RateIn))
	day := p.circuits(t, model.Focus{Time: model.TimeRange{Last: "24h"}, Search: "circuit:\"S01 main\""})
	u := find(t, day.Items, "S01 main")
	if !u.FromCounters || math.Abs(*u.In.P95/float64(main.RateIn)-0.9) > 1e-4 || *u.In.MinutesOver80 != 24*60-5 && *u.In.MinutesOver80 != 24*60 || *u.Out.MinutesOver80 != 0 {
		t.Errorf("a day of counters: %+v", u)
	}
	if u.Coverage.Status != apitypes.CoverageStatusComplete || len(day.Items) != 1 {
		t.Errorf("%d circuits, coverage %+v", len(day.Items), u.Coverage)
	}
	week := p.circuits(t, model.Focus{Time: model.TimeRange{Last: "7d"}, Selection: []model.Term{{Field: "site", Values: []string{strconv.Itoa(int(p.now.Sites[siteAt(p.now, "S01")].ID))}}}})
	if u = find(t, week.Items, "S01 main"); u.FromCounters || *u.In.P95 > 0.5*float64(main.RateIn) {
		t.Errorf("a week with one day of counters: %+v", u)
	}
	for _, x := range week.Items {
		if x.Site.Name != "S01" {
			t.Errorf("the selection S01 gives %s of %s", x.Circuit.Name, x.Site.Name)
		}
	}
	// The line looks back over days that only the flows know.
	if u.Grows == nil || !strings.Contains(strings.Join(u.Assumptions, " "), "From flows") {
		t.Errorf("growth %v, %q", u.Grows, u.Assumptions)
	}
}

func siteAt(s *model.Settings, code string) int {
	return slices.IndexFunc(s.Sites, func(x model.Site) bool { return x.Code == code })
}

// aPoorWeek: an hour of the past in which half of the routers were silent says nothing about what is usual.
func (p *played) aPoorWeek(t *testing.T) {
	at := end.AddDate(0, 0, -7).Add(-3 * time.Hour)
	if err := chdb.Exec(t.Context(), p.pool, "INSERT INTO coverage_1m (time, site, direction, collector, expected, reporting, share) SELECT time, site, direction, collector, 2, 1, 0.5 FROM coverage_1m WHERE time >= toDateTime("+
		strconv.FormatInt(at.Unix(), 10)+", 'UTC') AND time < toDateTime("+strconv.FormatInt(at.Add(time.Hour).Unix(), 10)+", 'UTC')"); err != nil {
		t.Fatal(err)
	}
	u, err := p.Usual(t.Context(), read, apitypes.UsualQuery{Measure: "bits_per_second", Time: model.TimeRange{From: end.Add(-4 * time.Hour), To: end}})
	if err != nil {
		t.Fatal(err)
	}
	if u.Usual[0] == nil || u.Usual[1] != nil || u.Usual[2] == nil {
		t.Errorf("the hours around the poor one: %v", u.Usual)
	}
}

// aPoorHour: S01 was silent for the last 2 hours. The traffic falls, and that says nothing about what is usual.
func (p *played) aPoorHour(t *testing.T) {
	site, since := strconv.Itoa(int(p.now.Sites[siteAt(p.now, "S01")].ID)), "toDateTime("+strconv.FormatInt(end.Add(-2*time.Hour).Unix(), 10)+", 'UTC')"
	for _, sql := range []string{"INSERT INTO coverage_1m (time, site, direction, collector, expected, reporting, share) SELECT time, site, direction, collector, expected, 0, 0 FROM coverage_1m WHERE site = " + site + " AND time >= " + since,
		"DELETE FROM site_pair_1m WHERE (src_site = " + site + " OR dst_site = " + site + ") AND time >= " + since, "DELETE FROM site_pair_1h WHERE (src_site = " + site + " OR dst_site = " + site + ") AND time >= " + since} {
		if err := chdb.Exec(t.Context(), p.pool, sql); err != nil {
			t.Fatal(err)
		}
	}
	u, err := p.Usual(t.Context(), read, apitypes.UsualQuery{Measure: "bits_per_second", Direction: "in", Time: model.TimeRange{From: end.Add(-4 * time.Hour), To: end}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(u.Sound, []bool{true, true, false, false}) || *u.Value[3] >= *u.Low[3] || !strings.Contains(strings.Join(u.Info.Coverage.Notes, " "), "2 hours cannot be compared") {
		t.Errorf("sound %v, now %v, the lowest %v, %q", u.Sound, *u.Value[3], *u.Low[3], u.Info.Coverage.Notes)
	}
}

// anIdleLine: the router reported, and sent no flow of this interface. So it is empty, and that is known.
func (p *played) anIdleLine(t *testing.T) {
	line := circuit(p.now, "S03 main")
	_, x := p.line(line)
	for _, table := range []string{"interface_1m", "interface_1h"} {
		if err := chdb.Exec(t.Context(), p.pool, "DELETE FROM "+table+" WHERE router = "+strconv.Itoa(int(x.Router))); err != nil {
			t.Fatal(err)
		}
	}
	u := find(t, p.circuits(t, model.Focus{Time: model.TimeRange{Last: "24h"}}).Items, line.Name)
	if u.In.P95 == nil || *u.In.P95 != 0 || u.Out.Average == nil || *u.Out.Average != 0 || u.Coverage.Status != apitypes.CoverageStatusComplete {
		t.Errorf("%+v", u)
	}
}

// aSilentRouter: the time in which it said nothing is a gap, and no time without traffic.
func (p *played) aSilentRouter(t *testing.T) {
	main := circuit(p.now, "S02 main")
	before := find(t, p.circuits(t, model.Focus{Time: model.TimeRange{Last: "24h"}}).Items, "S02 main")
	_, x := p.line(main)
	where := " WHERE router = " + strconv.Itoa(int(x.Router)) + " AND time >= toDateTime(" + strconv.FormatInt(end.Add(-12*time.Hour).Unix(), 10) + ", 'UTC')"
	for _, sql := range []string{"INSERT INTO router_1m (time, router, domain, collector, site, reporting) SELECT time, router, domain, collector, site, false FROM router_1m" + where, "DELETE FROM interface_1m" + where, "DELETE FROM interface_1h" + where} {
		if err := chdb.Exec(t.Context(), p.pool, sql); err != nil {
			t.Fatal(err)
		}
	}
	all := p.circuits(t, model.Focus{Time: model.TimeRange{Last: "24h"}})
	u := find(t, all.Items, "S02 main")
	if u.Coverage.Status != apitypes.CoverageStatusIncomplete || math.Abs(*u.Coverage.Share-0.5) > 0.001 || all.Info.Coverage.Status != apitypes.CoverageStatusIncomplete || len(all.Info.Coverage.Silent) != 1 {
		t.Errorf("half a day of silence: %+v, and all together %+v", u.Coverage, all.Info.Coverage)
	}
	if *u.In.Average < 0.3**before.In.Average { // the night before is quieter than the day, and still it is no half of nothing
		t.Errorf("the mean falls from %v to %v", *before.In.Average, *u.In.Average)
	}
	f, err := p.Forecast(t.Context(), read, int64(main.ID), model.Focus{Time: model.TimeRange{Last: "24h"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.In) != 96 || f.Step != 900 || f.In[20] == nil || f.In[60] != nil {
		t.Errorf("%d points of %d seconds, with %v in the gap", len(f.In), f.Step, f.In[60])
	}
	if len(f.InDays.Busy) != len(f.Days) || f.Use.Circuit.Name != "S02 main" || len(f.Beside) == 0 || f.InDays.Last == nil {
		t.Errorf("%d days, %d busy hours, %s with %d beside it", len(f.Days), len(f.InDays.Busy), f.Use.Circuit.Name, len(f.Beside))
	}
}

// theOneThatKnowsMore: neither knows nine tenths of the day. The counters know 20 hours, and the flows of the silent router 12.
func (p *played) theOneThatKnowsMore(t *testing.T) {
	main := circuit(p.now, "S02 main")
	p.counters(t, main, end.Add(-20*time.Hour), end, 5*time.Minute, 0.5*float64(main.RateIn))
	u := find(t, p.circuits(t, model.Focus{Time: model.TimeRange{Last: "24h"}}).Items, "S02 main")
	if !u.FromCounters || math.Abs(*u.Coverage.Share-20.0/24) > 0.01 || u.Coverage.Status != apitypes.CoverageStatusIncomplete {
		t.Errorf("from counters %v, %+v", u.FromCounters, u.Coverage)
	}
}

// aNewFlo has nothing from before the last three days. The newest reading of the counters comes later than the flows, and that decides
// nothing: else every figure would jump each few minutes.
func (p *played) aNewFlo(t *testing.T) {
	main := circuit(p.now, "S01 main")
	begin := end.AddDate(0, 0, -3)
	for _, table := range []string{"interface_1m", "router_1m", "interface_counter", "collector_1m"} {
		if err := chdb.Exec(t.Context(), p.pool, "DELETE FROM "+table+" WHERE time < toDateTime("+strconv.FormatInt(begin.Unix(), 10)+", 'UTC')"); err != nil {
			t.Fatal(err)
		}
	}
	p.counters(t, main, begin, end.Add(-5*time.Minute), 5*time.Minute, 0.9*float64(main.RateIn))
	later := &played{Service: service(p.pool, p.now)}
	all := later.circuits(t, model.Focus{Time: model.TimeRange{Last: "14d"}})
	if u := find(t, all.Items, "S01 main"); !u.FromCounters || math.Abs(*u.In.P95/float64(main.RateIn)-0.9) > 1e-4 {
		t.Errorf("from counters %v, p95 %v", u.FromCounters, *u.In.P95)
	}
	const why = "For 11 days of this period no collector ran"
	if notes := strings.Join(all.Info.Coverage.Notes, " "); !strings.Contains(notes, why) {
		t.Errorf("%q", notes)
	}
	if notes := find(t, all.Items, "S02 main").Coverage.Notes; !strings.Contains(strings.Join(notes, " "), why) {
		t.Errorf("S02 main: %q", notes)
	}
	all = later.circuits(t, model.Focus{Time: model.TimeRange{From: end.AddDate(0, 0, -9), To: end.AddDate(0, 0, -8)}})
	if notes := all.Info.Coverage.Notes; all.Info.Coverage.Status != apitypes.CoverageStatusNone || len(notes) != 1 || !strings.HasPrefix(notes[0], "For 1 day") && !strings.HasPrefix(notes[0], "For 24 hours") {
		t.Errorf("while no collector ran: %+v", all.Info.Coverage)
	}
}

// selections: a part that says nothing about a line changes nothing, and a note says so. What a role may not see stays refused.
func (p *played) selections(t *testing.T) {
	week := model.TimeRange{Last: "7d"}
	all := p.circuits(t, model.Focus{Time: week})
	same := p.circuits(t, model.Focus{Time: week, Search: "port:443"})
	if len(same.Items) != len(all.Items) || *same.Items[0].In.P95 != *all.Items[0].In.P95 || !strings.Contains(strings.Join(same.Info.Coverage.Notes, " "), "Port in the selection changes nothing") {
		t.Errorf("by port 443: %d circuits, %q", len(same.Items), same.Info.Coverage.Notes)
	}
	some, others := p.circuits(t, model.Focus{Time: week, Search: "S01"}), p.circuits(t, model.Focus{Time: week, Search: "-S01"})
	if len(some.Items) == 0 || len(some.Items)+len(others.Items) != len(all.Items) {
		t.Errorf("%d circuits of S01, %d of others, %d of all", len(some.Items), len(others.Items), len(all.Items))
	}
	long := p.circuits(t, model.Focus{Time: model.TimeRange{Last: "90d"}, Search: "S01"})
	if got := long.Info.To.Sub(long.Info.From); got != 31*24*time.Hour || long.Info.Coverage.Status != apitypes.CoverageStatusIncomplete {
		t.Errorf("90 days are %v, %+v", got, long.Info.Coverage)
	}
	if _, err := p.Circuits(t.Context(), read, model.Focus{Time: week, Search: "threat"}); problem(err) != "refused" {
		t.Errorf("a reader selects threat ranges: %v", err)
	}
	if _, err := p.Circuits(t.Context(), operate, model.Focus{Time: week, Search: "threat"}); err != nil {
		t.Errorf("an operator selects threat ranges: %v", err)
	}
	if _, err := p.Forecast(t.Context(), read, 1, model.Focus{Time: week}); problem(err) != "not_found" {
		t.Errorf("a circuit that is not there: %v", err)
	}
}

func problem(err error) string {
	if p, ok := err.(apitypes.Problem); ok {
		return p.Code
	}
	return ""
}

// usual: the traffic of a history is the same each day, so each hour is as usual. An hour that the weeks before do not know has
// no usual value.
func (p *played) usual(t *testing.T) {
	u, err := p.Usual(t.Context(), read, apitypes.UsualQuery{Measure: "bits_per_second", Time: model.TimeRange{From: end.Add(-24 * time.Hour), To: end}})
	if err != nil {
		t.Fatal(err)
	}
	if len(u.Value) != 24 || u.Weeks != 2 {
		t.Fatalf("%d hours, %d weeks", len(u.Value), u.Weeks)
	}
	for i, v := range u.Value {
		if v == nil || u.Usual[i] == nil || math.Abs(*v-*u.Usual[i]) > 1e-6**v || *u.Low[i] > *u.Usual[i] || *u.High[i] < *u.Usual[i] {
			t.Errorf("hour %d: %v beside %v", i, v, u.Usual[i])
		}
	}
	old, err := p.Usual(t.Context(), read, apitypes.UsualQuery{Measure: "flows", Direction: "in", Search: "circuit:\"S01 main\"", Time: model.TimeRange{From: end.AddDate(0, 0, -10), To: end.AddDate(0, 0, -9)}})
	if err != nil {
		t.Fatal(err)
	}
	if old.Usual[0] != nil || old.Value[0] == nil || !strings.Contains(strings.Join(old.Info.Coverage.Notes, " "), "Nothing is usual yet") {
		t.Errorf("ten days ago: %v beside %v, %q", old.Value[0], old.Usual[0], old.Info.Coverage.Notes)
	}
	if _, err := p.Usual(t.Context(), read, apitypes.UsualQuery{Measure: "hosts", Time: model.TimeRange{Last: "24h"}}); problem(err) != "not_possible" {
		t.Errorf("hosts of both ways: %v", err)
	}
}
