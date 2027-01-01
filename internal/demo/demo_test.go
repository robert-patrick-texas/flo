package demo

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/alerts"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// now is a Wednesday, 23 minutes after 10 in New York.
var now = time.Date(2026, 12, 16, 15, 23, 0, 0, time.UTC)

func oneDay(t testing.TB) How {
	return How{Days: 1, Rate: 24, Now: func() time.Time { return now }, Report: func(line string) { t.Log(line) }}
}

func filled(t *testing.T) (Place, *World) {
	t.Helper()
	p := place(t)
	must(t, Fill(t.Context(), p, oneDay(t)))
	w, err := Open(t.Context(), p)
	must(t, err)
	t.Cleanup(w.Close)
	return p, w
}

// again plays the hours of a demo once more, and adds up what counts of what arrives before a time.
func again(t *testing.T, p Place, w *World, upTo time.Time) (counted model.Amount) {
	t.Helper()
	wr, err := newWriter(w.DB, w.Flows, p, &w.State, &story{begin: w.State.Begin, zone: p.Zone, rate: w.State.Rate, plan: network})
	must(t, err)
	defer wr.store.Close()
	for at := w.State.Begin; at.Before(upTo); at = at.Add(time.Hour) {
		h, err := wr.story.play(t.Context(), wr.crew, at)
		must(t, err)
		for _, f := range h.between(0, upTo.UnixMilli()) {
			if f.Mark == model.Counted {
				counted.Add(model.Amount{Bytes: f.Bytes, Packets: f.Packets, Flows: 1})
			}
		}
	}
	return counted
}

func settingsOf(t *testing.T) func() *config.Config {
	t.Helper()
	dir := t.TempDir()
	must(t, os.WriteFile(dir+"/config.toml", nil, 0o600))
	c, err := config.Load(dir)
	must(t, err)
	return func() *config.Config { return c }
}

// total asks for all traffic as a page does.
func total(t *testing.T, w *World, c func() *config.Config, from, to time.Time) *model.Answer {
	t.Helper()
	a, err := w.Questions(c).Query(t.Context(), model.Viewer{Key: "test", Role: model.Admin},
		model.Query{View: apitypes.QueryViewCounted, Kind: apitypes.QueryKindTotal, Time: model.TimeRange{From: from, To: to}})
	must(t, err)
	return a
}

// TestADemoOfOneDay: every total is that of the flows that were made, each answer says that it is the demo, and a silent router leaves a gap.
func TestADemoOfOneDay(t *testing.T) {
	p, w := filled(t)
	want := again(t, p, w, now)
	if want.Bytes < 1<<38 {
		t.Fatalf("the day has %d bytes only", want.Bytes)
	}
	for _, table := range []string{"(SELECT bytes, packets, 1 AS flows FROM flow WHERE mark = 1)", "site_pair_1m", "site_pair_1h", "range_pair_5m", "range_pair_1h"} {
		if got := testdb.Text(t, w.Flows, "SELECT concat(toString(sum(bytes)), ' ', toString(sum(packets)), ' ', toString(sum(flows))) AS n FROM "+table); got != fmt.Sprintf("%d %d %d", want.Bytes, want.Packets, want.Flows) {
			t.Errorf("%s has %s, and the hours have %+v", table, got, want)
		}
	}
	a := total(t, w, settingsOf(t), w.State.Begin.Add(-2*time.Hour), now)
	if !a.Info.Demo {
		t.Error("the answer does not say that it is the demo")
	}
	if a.Info.Coverage.Share == nil || *a.Info.Coverage.Share >= 1 {
		t.Errorf("a router was silent for half an hour, and the coverage is %v", a.Info.Coverage.Share)
	}
	if got := testdb.Text(t, w.Flows, "SELECT toString(countIf(intDiv(buffer_got, 2) < buffer_asked)) AS n FROM collector_1m"); got != "0" { // the kernel tells twice what it gives
		t.Errorf("in %s minutes the collector says that its receive buffer is too small", got)
	}
	if got := testdb.Text(t, w.Flows, "SELECT toString(countIf(records > 0 AND packets = 0)) AS n FROM router_1m"); got != "0" {
		t.Errorf("%s minutes have records that came in no packet", got)
	}
	w.whole(t, now)
	// A new demo has its servers at once: every batch is counted, and so are the days.
	if got := testdb.Text(t, w.Flows, "SELECT toString((batch, taken, servers != 0, until > 0)) AS n FROM server_counted FINAL"); got != fmt.Sprintf("(%d,%d,1,1)", w.State.Batch, w.State.Batch) {
		t.Errorf("batch %d is the last one, and the count by server is at %s", w.State.Batch, got)
	}
	// The night of day 350: one of the two routers of S31.
	where := fmt.Sprintf("FROM coverage_1m FINAL WHERE site = %d AND direction = 2 AND share < 1", site(w, "S31"))
	if got := testdb.Text(t, w.Flows, "SELECT toString((count(), min(share), min(time), max(time))) AS n "+where); got != "(32,0.5,'2026-12-16 07:08:00','2026-12-16 07:39:00')" {
		t.Errorf("the gap of S31 is %s", got)
	}
}

// whole checks the counters: each circuit has one for each step up to a time, and they fit the flows wherever no record is
// missing.
func (w *World) whole(t *testing.T, upTo time.Time) {
	t.Helper()
	steps := upTo.Add(-settling*time.Millisecond).Sub(w.State.Begin) / (5 * time.Minute)
	ports, routers := 0, map[uint32]uint32{}
	for _, x := range w.Store.Current().Interfaces {
		routers[x.ID] = x.Router
	}
	for _, c := range w.Store.Current().Circuits {
		if w.State.Names[routers[c.Interface]] != "" {
			ports++
		}
	}
	if got := testdb.Text(t, w.Flows, "SELECT toString((count(), uniqExact(router, interface))) AS n FROM interface_counter FINAL"); got != fmt.Sprintf("(%d,%d)", ports*int(steps), ports) {
		t.Errorf("%d interfaces have counted in %d steps, and there are (rows, interfaces) %s", ports, steps, got)
	}
	const flows = "(SELECT toStartOfFiveMinutes(time) AS time, router, interface, sumIf(bytes + 18 * packets, direction = 1) AS i, sumIf(bytes + 18 * packets, direction = 2) AS o FROM interface_1m GROUP BY ALL) AS f"
	const missing = "router IN (SELECT router FROM router_1m WHERE NOT reporting OR lost_records > 0)"
	if got := testdb.Text(t, w.Flows, "SELECT toString((countIf(NOT "+missing+" AND (in_bytes != i OR out_bytes != o)), countIf("+missing+" AND (in_bytes < i OR out_bytes < o)), countIf("+missing+" AND in_bytes > i) > 0)) AS n FROM interface_counter AS c FINAL LEFT JOIN "+flows+" USING (time, router, interface)"); got != "(0,0,1)" {
		t.Errorf("counters that do not fit the flows, counters below the flows where records are missing, and whether any is above: %s", got)
	}
}

func site(w *World, code string) uint32 {
	for _, s := range w.Store.Current().Sites {
		if s.Code == code {
			return s.ID
		}
	}
	return 0
}

// TestTheDemoKnowsItsFlows: flo finds for each address and each flow what the plan of the network says.
func TestTheDemoKnowsItsFlows(t *testing.T) {
	_, w := filled(t)
	for what, sql := range map[string]string{
		"flows from a place that flo does not know": "SELECT toString(countIf(src_site = 2 AND src_addr < toIPv6('::ffff:172.31.255.0') AND src_addr >= toIPv6('::ffff:198.18.0.0'))) AS n FROM flow WHERE mark = 1",
		"records on an interface without a role":    "SELECT toString(countIf(in_role = 0)) AS n FROM flow",
	} {
		if got := testdb.Text(t, w.Flows, sql); got != "0" {
			t.Errorf("%s: %s", what, got)
		}
	}
	threat := "toIPv6('::ffff:" + blockedAddress.String() + "')"
	if got := testdb.Text(t, w.Flows, "SELECT toString((countIf(mark = 1) > 0, countIf(mark = 3))) AS n FROM flow WHERE dst_addr = "+threat); got != "(1,0)" {
		t.Errorf("the address on the threat list was seen inside and outside: %s", got)
	}
	names, err := w.Store.HostNames(t.Context(), []netip.Addr{netip.MustParseAddr("198.18.3.16"), netip.MustParseAddr("198.19.4.10"), netip.MustParseAddr("198.18.12.18"), netip.MustParseAddr("2001:db8:c:1::12")})
	must(t, err)
	if four, six := names[netip.MustParseAddr("198.18.12.18")], names[netip.MustParseAddr("2001:db8:c:1::12")]; four != "pc-s12-009.example.com" || six != four { // the page Welcome names it
		t.Errorf("the host at S12 is called %q and %q", four, six)
	}
	if names[netip.MustParseAddr("198.18.3.16")] != "pc-s03-007.example.com" {
		t.Errorf("the names are %v", names)
	}
	var rules string // the page Security calls contacts with a watched range allowed
	must(t, w.DB.QueryRow(t.Context(), "SELECT string_agg(DISTINCT r.severity || ' ' || w.class, ', ') FROM alert_rule r, jsonb_array_elements_text(r.content->'ranges') n JOIN watch_range w ON w.id = n::bigint WHERE r.kind = 'contact'").Scan(&rules))
	if rules != "critical threat, warning watched" {
		t.Errorf("the alerts about contacts are %q", rules)
	}
	s := w.Store.Current()
	if len(s.Providers) != 4 || len(s.Routers) != 60 || s.ASFile == "" {
		t.Errorf("%d provider lists, %d routers, the AS data %q", len(s.Providers), len(s.Routers), s.ASFile)
	}
	w.alert(t)
}

// TestTheDemoGoesOn: each tick adds what has arrived since, once, also after a stop in the middle of a batch.
func TestTheDemoGoesOn(t *testing.T) {
	p, w := filled(t)
	c, on, clock := settingsOf(t), false, now
	k := NewKeeper(c, func(context.Context) (bool, error) { return on, nil })
	k.place, k.now = func() (Place, error) { return p, nil }, func() time.Time { return clock }
	defer k.Close()
	stored := func() string { return testdb.Text(t, w.Flows, "SELECT toString(sum(flows)) AS n FROM site_pair_1h") }
	before := stored()
	clock = clock.Add(time.Minute)
	must(t, k.Tick(t.Context()))
	if stored() != before {
		t.Error("the demo went on while nobody showed it")
	}
	on = true
	for _, step := range []time.Duration{0, time.Minute, 42 * time.Minute, 3 * time.Hour} { // over an hour of the clock too
		clock = clock.Add(step)
		must(t, k.Tick(t.Context()))
		if want := fmt.Sprint(again(t, p, w, clock).Flows); stored() != want {
			t.Errorf("at %s there are %s flows, want %s", clock.Format(time.TimeOnly), stored(), want)
		}
	}
	w.whole(t, clock)
	// The batch is stored, and flo-worker stops before it can say so.
	end := clock.Add(7 * time.Minute)
	state := k.world.State
	h, err := k.w.story.play(t.Context(), k.w.crew, clock.Truncate(time.Hour))
	must(t, err)
	earlier, err := k.w.story.play(t.Context(), k.w.crew, clock.Truncate(time.Hour).Add(-time.Hour))
	must(t, err)
	must(t, k.w.batch(t.Context(), []*hour{earlier, h}, end))
	state.Next = end
	must(t, state.write(t.Context(), w.DB))
	k.leave()
	clock = clock.Add(2 * time.Minute)
	must(t, k.Tick(t.Context()))
	if want := fmt.Sprint(again(t, p, w, end).Flows); stored() != want {
		t.Errorf("after the stop there are %s flows, want %s", stored(), want)
	}
	if got := testdb.Text(t, w.Flows, "SELECT toString(uniqExact(time)) AS n FROM collector_1m"); got != fmt.Sprint(int(end.Sub(w.State.Begin).Minutes())) {
		t.Errorf("the collector measured %s minutes", got)
	}
}

// TestADemoNeverTouchesOtherFlows: a flow database that flo demo did not make stays as it is.
func TestADemoNeverTouchesOtherFlows(t *testing.T) {
	p := place(t)
	pool, err := chdb.Open(t.Context(), p.Flows)
	must(t, err)
	defer pool.Close()
	must(t, chdb.Exec(t.Context(), pool, "CREATE TABLE flow (a UInt8) ENGINE = MergeTree ORDER BY a"))
	if err := Fill(t.Context(), p, oneDay(t)); err == nil || !strings.Contains(err.Error(), "did not write") {
		t.Errorf("filling it gives %v", err)
	}
	if err := Clear(t.Context(), p); err == nil || !strings.Contains(err.Error(), "nothing was changed") {
		t.Errorf("clearing it gives %v", err)
	}
	if got := testdb.Text(t, pool, "SELECT toString(count()) AS n FROM system.tables WHERE database = currentDatabase()"); got != "1" {
		t.Errorf("it has %s tables", got)
	}
	_, err = Open(t.Context(), p)
	if x, ok := errors.AsType[apitypes.Problem](err); !ok || !strings.Contains(x.Next, "flo demo") {
		t.Errorf("opening it gives %v", err)
	}
	p.Postgres = settings.InDatabase(p.Postgres, "flo_test_that_is_not_there")
	if _, err = Open(t.Context(), p); err == nil || !strings.Contains(err.Error(), "no demo network yet") {
		t.Errorf("without a database: %v", err)
	}
}

func TestTheStory(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	must(t, err)
	s := &story{begin: now.Truncate(time.Hour), zone: zone, rate: busiest, plan: network}
	noon, night := time.Date(2026, 12, 16, 12, 0, 0, 0, zone), time.Date(2026, 12, 16, 2, 0, 0, 0, zone)
	sunday := time.Date(2026, 12, 20, 12, 0, 0, 0, zone)
	if s.load(noon) < 3*s.load(night) || s.load(noon) < 2*s.load(sunday) {
		t.Errorf("the load is %.2f at noon, %.2f at night and %.2f on a Sunday", s.load(noon), s.load(night), s.load(sunday))
	}
	has := func(at time.Time, to string) bool {
		return slices.ContainsFunc(s.hour(at).Flows, func(f flogenSpec) bool { return strings.HasPrefix(f.To, to) })
	}
	if has(noon, "internet 78") || !has(noon.AddDate(0, 0, 9), "internet 78") {
		t.Error("the new server is not new on the ninth day")
	}
	if has(noon, "DC1 storage") || !has(night, "DC1 storage") {
		t.Error("the backups do not run at night")
	}
	silence := s.trouble(map[uint32]string{1: "s07-wan-r01", 2: "s14-wan-r01"})
	seventh := s.begin.In(zone).AddDate(0, 0, 6)
	at := func(hour int) int64 {
		return time.Date(seventh.Year(), seventh.Month(), seventh.Day(), hour, 10, 0, 0, zone).UnixMilli()
	}
	if silence(1, at(13)) != silent || silence(1, at(15)) != good || silence(1, at(12)) != good || silence(2, at(10)) != losing || silence(2, at(13)) != good {
		t.Error("the routers are silent at other times")
	}
}

// TestThePlacesOfTheStory: nobody asks the new server before the ninth day, and then only S05 does. Only the host at S08 calls the threat
// range, and nothing comes back. Else the lists of new and of dangerous places would show the traffic that is made at random.
func TestThePlacesOfTheStory(t *testing.T) {
	p, w := filled(t)
	wr, err := newWriter(w.DB, w.Flows, p, &w.State, &story{begin: w.State.Begin, zone: p.Zone, rate: busiest, plan: network})
	must(t, err)
	defer wr.store.Close()
	who := func(at time.Time, there func(model.Flow) bool) string {
		h, err := wr.story.play(t.Context(), wr.crew, at)
		must(t, err)
		sites := map[string]bool{}
		for _, f := range h.flows {
			if there(f) && f.Mark == model.Counted {
				sites[fmt.Sprintf("%s to %s", w.siteOf(f.SrcFacts.Site), w.siteOf(f.DstFacts.Site))] = true
			}
		}
		return strings.Join(slices.Sorted(maps.Keys(sites)), ", ")
	}
	asks := func(f model.Flow) bool { return f.SrcFacts.AS == newNetwork || f.DstFacts.AS == newNetwork } // Security judges the network
	threat := func(f model.Flow) bool { return (f.SrcFacts.Class|f.DstFacts.Class)&model.ClassThreat != 0 }
	day := w.State.Begin
	if got := who(day, asks); got != "" {
		t.Errorf("on the first day the new server has traffic: %s", got)
	}
	if got := who(day.AddDate(0, 0, 9), asks); got != "S05 to outside, outside to S05" {
		t.Errorf("on the tenth day the new server has traffic: %s", got)
	}
	h, err := wr.story.play(t.Context(), wr.crew, day.AddDate(0, 0, 9))
	must(t, err)
	if !slices.ContainsFunc(h.flows, func(f model.Flow) bool { return f.Dst == netip.MustParseAddr("203.0.113.248") }) {
		t.Error("nobody asks the address that docs/guide/start.md names")
	}
	tried, answered := map[netip.Addr]bool{}, map[netip.Addr]bool{}
	for i := range 3 { // every third hour
		h, err := wr.story.play(t.Context(), wr.crew, day.Add(time.Duration(i)*time.Hour))
		must(t, err)
		for _, f := range h.flows {
			if f.Src == netip.MustParseAddr("198.18.12.18") { // docs/guide/start.md names it
				tried[f.Dst] = true
			} else if f.Dst == netip.MustParseAddr("198.18.12.18") {
				answered[f.Src] = true
			}
		}
	}
	if len(tried) < 240 || 10*len(answered) > len(tried) { // the page Welcome says over 200, and that the answers show the scan
		t.Errorf("the host at S12 tries %d others, and %d answer", len(tried), len(answered))
	}
	if got := who(day, threat); got != "S08 to outside" {
		t.Errorf("the threat range has traffic: %s", got)
	}
	w.fits(t, wr)
}

// fits checks that no line carries more than its rate. These hours had up to 383% before.
func (w *World) fits(t *testing.T, wr *writer) {
	t.Helper()
	rates := map[string]float64{}
	for _, c := range w.Store.Current().Circuits {
		if site, line, _ := strings.Cut(c.Name, " "); line == "main" {
			rates[site] = float64(c.RateIn)
		}
	}
	for _, from := range []time.Time{time.Date(2026, 12, 10, 16, 0, 0, 0, time.UTC), time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC), time.Date(2026, 12, 13, 21, 0, 0, 0, time.UTC), time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)} {
		h, err := wr.story.play(t.Context(), wr.crew, from)
		must(t, err)
		sums := map[string]float64{}
		for _, f := range h.flows {
			if f.Mark == model.Counted {
				window := time.UnixMilli(f.Received).Truncate(5 * time.Minute).Format(time.TimeOnly)
				sums[w.siteOf(f.SrcFacts.Site)+" out "+window] += float64(f.Bytes) * 8 / 300
				sums[w.siteOf(f.DstFacts.Site)+" in "+window] += float64(f.Bytes) * 8 / 300
			}
		}
		for what, rate := range sums {
			if site, _, _ := strings.Cut(what, " "); rates[site] > 0 && rate > rates[site] {
				t.Errorf("%s: %s has %.0f%% of the rate", from, what, 100*rate/rates[site])
			}
		}
	}
}

type fixed time.Time

func (f fixed) Now() time.Time { return time.Time(f) }

// alert checks that a wall of the demo has something to show: all day and all night the circuit of S27 is nearly full, and seldom more than
// full. So its alert is open, and everybody may see it.
func (w *World) alert(t *testing.T) {
	t.Helper()
	n := w.Store.Current()
	line := n.Circuits[slices.IndexFunc(n.Circuits, func(c model.Circuit) bool { return c.Name == "S27 main" })]
	port := n.Interfaces[slices.IndexFunc(n.Interfaces, func(x model.Interface) bool { return x.ID == line.Interface })]
	from, to := w.State.Begin.Add(5*time.Minute), now.Add(-5*time.Minute) // the first and the last flows come in part
	got := testdb.Text(t, w.Flows, fmt.Sprintf(`SELECT toString((count(), min(rate) > 0.8, quantile(0.95)(rate) <= 1)) AS n FROM (SELECT sumIf(bytes, direction = 1) * 8 / 60 / %d AS rate
		FROM interface_1m WHERE router = %d AND interface = %d AND time >= %d AND time < %d GROUP BY time)`, line.RateIn, port.Router, port.Indexes[0].Index, from.Unix(), to.Unix()))
	if want := fmt.Sprintf("(%.0f,1,1)", to.Sub(from).Minutes()); got != want {
		t.Errorf("the circuit has (minutes, nearly full, seldom more than full) %s, want %s", got, want)
	}
	_, err := alerts.New(alerts.Options{DB: w.DB, Settings: w.Store, Zone: func() *time.Location { return time.UTC }, Clock: fixed(now), Query: w.Questions(settingsOf(t)),
		Channels: func(context.Context) (*settings.Channels, error) { return &settings.Channels{}, nil }}).Check(t.Context())
	must(t, err)
	open, err := alerts.List(t.Context(), w.DB, model.Viewer{Role: model.ReadOnly}, apitypes.ListAlertsParams{})
	must(t, err)
	if len(open.Items) != 1 || !strings.HasPrefix(open.Items[0].Title, "S27 main is ") {
		t.Errorf("everybody sees these alerts: %+v", open.Items)
	}
}

func (w *World) siteOf(id uint32) string {
	for _, s := range w.Store.Current().Sites {
		if s.ID == id {
			return s.Code
		}
	}
	return "outside"
}
