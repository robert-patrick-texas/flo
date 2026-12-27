package query

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// own is a router of S05 with a line to the Internet of its own.
const own = 306

func december(day, hour, minute int) time.Time {
	return time.Date(2026, 12, day, hour, minute, 0, 0, time.UTC)
}

// within says that a moment is in one of some stretches of time: from, to, from, to.
func within(when time.Time, ends ...time.Time) bool {
	for i := 0; i < len(ends); i += 2 {
		if !when.Before(ends[i]) && when.Before(ends[i+1]) {
			return true
		}
	}
	return false
}

// trouble is a history of 13 days with all that coverage knows: a collector that was off, silent routers, one of them before the history
// begins and one until now, a site that nobody counts and one that somebody counted for a while, loss, sampling, traffic that was not
// metered, two domains and two collectors. first is what the collector said at first, and else what it said later.
type trouble struct{ first bool }

func (x trouble) site(site uint32, d model.Direction, at time.Time) (expected, reporting int, share float64) {
	expected, reporting, share = 1, 1, 1
	odd := at.Minute()%2 == 1
	switch {
	case site == s99:
		if d == model.In || at.Before(december(20, 0, 0)) {
			return -1, 0, 0
		}
		if !within(at, december(22, 0, 0), december(22, 12, 0)) {
			return 0, 0, 0
		}
	case site == s02 && d == model.Out && within(at, december(26, 12, 10), december(26, 12, 20), december(18, 0, 0), december(19, 7, 3)), site == s02 && d == model.Out && odd && within(at, december(23, 0, 0), december(23, 6, 0)):
		if !x.first {
			reporting, share = 0, 0
		}
	case site == s01 && d == model.Out && within(at, december(25, 10, 0), december(25, 10, 30)):
		if share = 0.9987; x.first {
			share = 0.5
		}
	case site == dc1 && d == model.In && within(at, december(25, 18, 0), december(25, 18, 5)):
		expected, reporting, share = 3, 2, 2./3
	case site == s05 && d == model.Out && within(at, december(25, 8, 0), december(26, 9, 0)):
		share = 0.01
	case site == s05 && d == model.Out && at.Before(december(16, 6, 0)):
		reporting, share = 0, 0
	case site == s05 && d == model.In && within(at, december(26, 13, 0), december(26, 13, 20)):
		expected, reporting, share = 2, 1, 0.5
	}
	return expected, reporting, share
}

// router gives the columns of router_1m from reporting to sampling. Each share is a whole number of 1/16384: the database adds up the
// shares in any order, and other ones differ in their last digit from one run to the next.
func (x trouble) router(id uint32, at time.Time) string {
	reporting, lost, noTemplate, notStored, notSet, unmetered, sampling := true, 0, 0, 0, 0, false, 1
	switch {
	case id == r02 && within(at, december(26, 12, 10), december(26, 12, 20), december(18, 0, 0), december(19, 7, 3)), id == r02 && at.Minute()%2 == 1 && within(at, december(23, 0, 0), december(23, 6, 0)):
		reporting = x.first
	case id == r01 && within(at, december(25, 10, 0), december(25, 10, 30)):
		lost = 16
	case id == r05 && at.Before(december(16, 6, 0)), id == edge && !at.Before(december(26, 14, 0)), id == own && within(at, december(26, 13, 0), december(26, 13, 20)), id == hub && within(at, december(21, 2, 0), december(21, 9, 0)):
		reporting = false
	case id == r05 && within(at, december(25, 8, 0), december(26, 9, 0)):
		sampling = 128
	case id == inside && within(at, december(26, 10, 0), december(26, 10, 15)):
		unmetered = true
	case id == hub && within(at, december(24, 10, 0), december(24, 10, 45)):
		noTemplate, notStored, notSet = 32, 8, 8
	}
	records := 1<<14 - lost - noTemplate
	if !reporting {
		records = 0
	}
	return row(reporting, records, lost, noTemplate, notStored, notSet, unmetered, sampling)
}

// store writes the measures of a stretch of time. With changed, only those that differ from what was said first.
func (x trouble) store(t *testing.T, p *chpool.Pool, from, to time.Time, changed bool) {
	t.Helper()
	first := trouble{first: true}
	var cov, health, ran []string
	for at := from; at.Before(to); at = at.Add(time.Minute) {
		if within(at, december(24, 3, 0), december(24, 5, 0), december(26, 9, 0), december(26, 9, 7)) {
			continue // the collector was off
		}
		if !changed {
			ran = append(ran, row(at.Unix(), 1))
		}
		for _, site := range []uint32{s01, s02, s05, s99, dc1} {
			for _, d := range []model.Direction{model.In, model.Out} {
				a, b, c := x.site(site, d, at)
				if e, f, g := first.site(site, d, at); a >= 0 && (!changed || a != e || b != f || c != g) {
					cov = append(cov, row(at.Unix(), site, uint8(d), 1, a, b, c))
				}
			}
		}
		for i, router := range []uint32{r01, r02, r05, hub, inside, edge, own} {
			if state := x.router(router, at); !changed || state != first.router(router, at) {
				health = append(health, row(at.Unix(), router, []uint32{s01, s02, s05, dc1, dc1, dc1, s05}[i], 0, 1, state))
			}
		}
		if !changed && within(at, december(25, 20, 0), december(25, 20, 30)) { // a second domain, and the rows of a second collector
			health = append(health, row(at.Unix(), r01, s01, 256, 1, row(false, 0, 0, 0, 0, 0, false, 1)), row(at.Unix(), r02, s02, 0, 2, row(true, 1<<14-16, 16, 0, 0, 0, false, 1)))
		}
	}
	load(t, p, "collector_1m", "time UInt32, collector UInt16", ran)
	load(t, p, "coverage_1m", "time UInt32, site UInt32, direction UInt8, collector UInt16, expected UInt16, reporting UInt16, share Float32", cov)
	load(t, p, "router_1m", "time UInt32, router UInt32, site UInt32, domain UInt32, collector UInt16, reporting Bool, records UInt64, lost_records UInt64, no_template UInt64, not_stored UInt64, not_set UInt64, unmetered Bool, sampling UInt32", health)
}

// troubled fills a database with it, and gives the settings: those of every test, and the same with the line of S05.
func troubled(t *testing.T) (*chpool.Pool, *model.Settings, *model.Settings) {
	t.Helper()
	p, s, more := database(t), settings(), settings()
	more.Version++
	more.Routers = append(more.Routers, model.Router{ID: own, Name: "s05-inet-r02", Site: s05})
	more.Interfaces = append(more.Interfaces, line(3061, own, "Te0/0/1", model.RoleFirewall))
	store(t, p, counted(talks(s, 1500, 12*24*time.Hour, 23)))
	trouble{first: true}.store(t, p, time.Date(2026, 11, 30, 22, 0, 0, 0, time.UTC), december(1, 2, 0), false) // the turn of a month
	trouble{first: true}.store(t, p, december(14, 0, 0), december(26, 12, 0), false)
	trouble{}.store(t, p, december(14, 0, 0), december(26, 12, 0), true)
	trouble{first: true}.store(t, p, december(26, 12, 0), december(26, 15, 0), false)
	trouble{}.store(t, p, december(26, 12, 0), december(26, 15, 0), true)
	load(t, p, "router_state", "router UInt32, domain UInt32, collector UInt16, time UInt32, state String", []string{
		row(r01, 0, 1, at(15, 0).Unix(), `{"active_ms":1800000}`), row(r02, 0, 1, at(15, 0).Unix(), `{"active_ms":61000}`)})
	return p, s, more
}

// probe is one question of any kind, with its answer as text.
type probe struct {
	name string
	ask  func(*Querier) (any, *model.Info, error)
}

// many are questions of every kind, for many selections and periods.
func many(t *testing.T) (out []probe) {
	selections := []struct {
		name  string
		terms []model.Term
		view  apitypes.QueryView
	}{
		{name: "all"}, {name: "S01", terms: []model.Term{is("site", "101")}}, {name: "S02", terms: []model.Term{is("site", "102")}}, {name: "S05", terms: []model.Term{is("site", "105")}},
		{name: "S99", terms: []model.Term{is("site", "199")}}, {name: "DC1", terms: []model.Term{is("site", "201")}}, {name: "S01 or S02", terms: []model.Term{is("site", "101", "102")}},
		{name: "S01 to S02", terms: []model.Term{is("near.site", "101"), is("far.site", "102")}}, {name: "sent to S05", terms: []model.Term{is("dst.site", "105")}}, {name: "West", terms: []model.Term{is("region", "101")}},
		{name: "contractors", terms: []model.Term{is("label", "101")}}, {name: "operations", terms: []model.Term{is("organization", "101")}}, {name: "a host", terms: []model.Term{is("host", "198.18.2.10")}},
		{name: "web", terms: []model.Term{is("app", "101")}}, {name: "business", terms: []model.Term{is("group", "101")}},
		{name: "a router", terms: []model.Term{is("router", "305")}}, {name: "a circuit", terms: []model.Term{is("circuit", "801")}}, {name: "WAN", terms: []model.Term{is("role", "wan")}},
		{name: "outside", view: apitypes.QueryViewOutside}, {name: "outside of DC1", terms: []model.Term{is("site", "201")}, view: apitypes.QueryViewOutside},
	}
	periods := []struct {
		name string
		time model.TimeRange
	}{
		{"last hour", model.TimeRange{Last: "1h"}}, {"last 5m", model.TimeRange{Last: "5m"}}, {"two days", model.TimeRange{Preset: "today-and-yesterday"}}, {"seven days", model.TimeRange{Last: "7d"}},
		{"the hour of a silence", model.TimeRange{From: at(12, 0), To: at(13, 0)}}, {"parts of minutes", model.TimeRange{From: at(8, 58).Add(1500 * time.Millisecond), To: at(12, 15).Add(20 * time.Second)}},
		{"thirteen days", model.TimeRange{From: december(14, 0, 0), To: at(15, 0)}}, {"the turn of a month", model.TimeRange{From: december(1, 0, 0).Add(-time.Hour), To: december(1, 1, 30)}},
		{"before all", model.TimeRange{From: december(2, 0, 0), To: december(3, 0, 0)}}, {"in a silence", model.TimeRange{From: december(18, 3, 0), To: december(18, 6, 0)}}, {"no collector", model.TimeRange{From: december(24, 2, 30), To: december(24, 4, 0)}},
	}
	kinds := []struct {
		name string
		in   model.Query
	}{
		{"total", model.Query{Kind: "total"}}, {"rate", model.Query{Kind: "total", Measure: "bits_per_second"}}, {"series", model.Query{Kind: "series", Measure: "bits_per_second"}},
		{"series by app", model.Query{Kind: "series", GroupBy: []string{"app"}, Limit: 2, Step: 3600}}, {"ranking", model.Query{Kind: "ranking", GroupBy: []string{"near.site"}, Measure: "bits_per_second", Compare: apitypes.Compare{With: "previous"}}},
		{"trend", model.Query{Kind: "ranking", GroupBy: []string{"app"}, Trend: true, Measure: "bits_per_second"}}, {"cross", model.Query{Kind: "cross", GroupBy: []string{"app", "far.site"}, Compare: apitypes.Compare{With: "day-before"}}},
		{"clock", model.Query{Kind: "ranking", GroupBy: []string{"hour"}, Measure: "bits_per_second", Limit: 24}}, {"hosts", model.Query{Kind: "ranking", GroupBy: []string{"near.host"}, Measure: "hosts"}},
	}
	directions := []apitypes.QueryDirection{"", "in", "out"}
	n := 0
	for _, s := range selections {
		for _, when := range periods {
			for range 2 {
				k, dir, v := kinds[n%len(kinds)], directions[n/2%len(directions)], []model.Viewer{operator, reader}[n/3%2]
				in := k.in
				in.Selection, in.Time, in.Direction, in.View = s.terms, when.time, dir, model.ViewFor("counted", s.terms)
				if s.view != "" {
					in.View = s.view
				}
				out = append(out, probe{fmt.Sprintf("%s, %s, %s, %q, %s", s.name, when.name, k.name, dir, v.Key), func(q *Querier) (any, *model.Info, error) {
					a, err := q.Query(t.Context(), v, in)
					if err != nil {
						return nil, nil, err
					}
					a.Info.TookMs, a.Before.TookMs = 0, 0
					return a, &a.Info, nil
				}})
				n++
			}
			n++ // so that a kind meets every selection
		}
		list := model.FlowQuery{View: apitypes.FlowQueryView(model.ViewFor("counted", s.terms)), Selection: s.terms, Time: model.TimeRange{Last: "3h"}, Limit: 5}
		out = append(out, probe{s.name + ", records", func(q *Querier) (any, *model.Info, error) {
			a, err := q.Flows(t.Context(), operator, list)
			if err != nil {
				return nil, nil, err
			}
			a.Info.TookMs = 0
			return a, &a.Info, nil
		}})
	}
	for _, when := range periods[2:7] {
		out = append(out, probe{"each site, " + when.name, func(q *Querier) (any, *model.Info, error) {
			from, to, err := model.Resolve(when.time, model.Settled(now), time.UTC)
			if err != nil {
				return nil, nil, err
			}
			a, err := q.MeasuredSites(t.Context(), operator, from, to, []time.Time{from.Truncate(time.Hour)}, 3600)
			return fmt.Sprint(a), nil, err
		}})
	}
	return out
}

// answers asks them all, and gives one line for each: its name, how complete the answer is, and a hash of all of it.
func answers(t *testing.T, q *Querier, list []probe) []string {
	t.Helper()
	out := make([]string, len(list))
	places := make(chan int)
	var all sync.WaitGroup
	for range 6 {
		all.Go(func() {
			for i := range places {
				out[i] = list[i].name + "\t" + answerText(list[i].ask(q))
			}
		})
	}
	for i := range list {
		places <- i
	}
	close(places)
	all.Wait()
	return out
}

func answerText(a any, info *model.Info, err error) string {
	var known apitypes.Problem
	if errors.As(err, &known) {
		return known.Title
	}
	if err != nil {
		return "a fault: " + err.Error()
	}
	whole, err := json.Marshal(a, json.Deterministic(true))
	if err != nil {
		return "a fault: " + err.Error()
	}
	sum, said := sha256.Sum256(whole), ""
	if info != nil {
		c := info.Coverage
		share := "-"
		if c.Share != nil {
			share = fmt.Sprint(*c.Share)
		}
		said = fmt.Sprintf("%s, share %s, lost %v, %d and %d seconds, %d silent, %d notes", c.Status, share, c.Lost, info.SecondsIn, info.SecondsOut, len(c.Silent), len(c.Notes))
	}
	return fmt.Sprintf("%s\t%.16s", said, hex.EncodeToString(sum[:]))
}

// differences compares two lists of answers line by line, and shows the first few that differ.
func differences(t *testing.T, what string, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: %d answers, want %d", what, len(got), len(want))
	}
	n := 0
	for i := range got {
		if got[i] != want[i] {
			if n++; n <= 5 {
				t.Errorf("%s:\n got %s\nwant %s", what, got[i], want[i])
			}
		}
	}
	if n > 5 {
		t.Errorf("%s: %d answers of %d differ", what, n, len(got))
	}
}

const keptAnswers = "testdata/coverage.txt"

// TestTheSameAnswers keeps the answers of many questions on a history full of gaps. They were written before the first change that made
// coverage faster, and no such change may move one digit. FLO_TEST_WRITE=1 writes them new: only after a rule of
// contract/query.md changed.
func TestTheSameAnswers(t *testing.T) {
	p, s, more := troubled(t)
	list := many(t)
	got := answers(t, querier(p, s), list)
	for _, line := range answers(t, querier(p, more), list) {
		got = append(got, "with a line of S05: "+line)
	}
	text := strings.Join(got, "\n") + "\n"
	if os.Getenv("FLO_TEST_WRITE") == "1" {
		if err := os.WriteFile(keptAnswers, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(keptAnswers)
	if err != nil {
		t.Fatal(err)
	}
	differences(t, keptAnswers, got, strings.Split(strings.TrimSuffix(string(want), "\n"), "\n"))
}

// TestNoOldAnswer: one Querier answers through every change of the flow database and of the settings, and says at once what one that
// was made a moment ago says.
func TestNoOldAnswer(t *testing.T) {
	p, s, more := troubled(t)
	var list []probe
	for i, x := range many(t) {
		if i%6 == 0 {
			list = append(list, x)
		}
	}
	source := &changing{s: s}
	kept := querier(p, s, func(o *Options) { o.Settings = source })
	before := answers(t, kept, list)
	exec := func(statements ...string) func() {
		return func() {
			for _, sql := range statements {
				if err := chdb.Exec(t.Context(), p, sql); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	flows := func(when time.Time) func() {
		return func() {
			store(t, p, counted([]talk{between(s, "198.18.1.10", "203.0.113.200", when, 1<<44), between(s, "198.18.2.10", "198.18.5.10", when, 1<<43), between(s, "198.18.200.5", "198.18.1.11", when, 1<<42)}))
		}
	}
	const rows = "INSERT INTO coverage_1m (time, site, direction, collector, expected, reporting, share) "
	for _, step := range []struct {
		name   string
		change func()
	}{
		{"flod corrects a minute that was complete", exec(rows+"VALUES ('2026-12-26 14:50:00', 101, 2, 1, 1, 0, 0)", "INSERT INTO router_1m (time, router, domain, collector, site, reporting, sampling) VALUES ('2026-12-26 14:50:00', 301, 0, 1, 101, false, 1)")},
		{"and says that it was complete", exec(rows + "VALUES ('2026-12-26 14:50:00', 101, 2, 1, 1, 1, 1)")},
		{"the parts are joined", exec("OPTIMIZE TABLE coverage_1m FINAL", "OPTIMIZE TABLE router_1m FINAL")},
		{"a rebuild puts another month in place", exec("CREATE TABLE rebuild_coverage_1m AS coverage_1m", "INSERT INTO rebuild_coverage_1m SELECT * REPLACE (if(site = 102 AND toHour(time) = 12, 0.25, share) AS share) FROM coverage_1m FINAL WHERE toYYYYMM(time) = 202612",
			"ALTER TABLE coverage_1m REPLACE PARTITION 202612 FROM rebuild_coverage_1m")},
		{"a router reports less often", exec(`INSERT INTO router_state (router, domain, collector, time, state) VALUES (305, 0, 1, '2026-12-26 15:00:00', '{"active_ms":900000}')`)},
		{"the collector was off after all", exec("ALTER TABLE collector_1m DELETE WHERE time >= '2026-12-26 11:00:00' AND time < '2026-12-26 11:30:00' SETTINGS mutations_sync = 2", "ALTER TABLE coverage_1m DELETE WHERE time >= '2026-12-26 11:00:00' AND time < '2026-12-26 11:30:00' SETTINGS mutations_sync = 2")},
		{"new settings", func() { source.set(more) }},
		{"flows arrive that begin after the newest full minute", flows(at(15, 1))},
		{"a flow arrives late", flows(at(14, 58))},
		{"a flow of two days ago arrives", flows(december(24, 12, 30))},
		{"a rebuild puts a day of flows in place", exec("CREATE TABLE rebuild_flow AS flow", "INSERT INTO rebuild_flow SELECT * REPLACE (bytes * 3 AS bytes) FROM flow WHERE toYYYYMMDD(time) = 20261226", "ALTER TABLE flow REPLACE PARTITION 20261226 FROM rebuild_flow",
			"CREATE TABLE rebuild_site_pair_1m AS site_pair_1m", "INSERT INTO rebuild_site_pair_1m SELECT * REPLACE (bytes * 3 AS bytes) FROM site_pair_1m WHERE toYYYYMMDD(time) = 20261226", "ALTER TABLE site_pair_1m REPLACE PARTITION 20261226 FROM rebuild_site_pair_1m")},
		{"the oldest month goes", exec("ALTER TABLE coverage_1m DROP PARTITION 202611", "ALTER TABLE router_1m DROP PARTITION 202611")},
	} {
		step.change()
		got := answers(t, kept, list)
		fresh := answers(t, querier(p, source.Current()), list)
		differences(t, step.name, got, fresh)
		moved := 0
		for i := range fresh {
			if fresh[i] != before[i] {
				moved++
			}
		}
		t.Logf("%s: %d of %d answers changed", step.name, moved, len(list))
		if moved == 0 && step.name != "the parts are joined" {
			t.Errorf("%s: no answer changed, so this proves nothing", step.name)
		}
		before = fresh
	}
}

// changing is a source of settings that a test changes.
type changing struct {
	mu sync.Mutex
	s  *model.Settings
}

func (c *changing) set(s *model.Settings) { c.mu.Lock(); defer c.mu.Unlock(); c.s = s }

func (c *changing) Current() *model.Settings { c.mu.Lock(); defer c.mu.Unlock(); return c.s }
