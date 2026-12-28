package rebuild

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/capture"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/chstore"
	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/enrich"
	"github.com/robert-patrick-texas/flo/internal/exporter"
	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

var must = testdb.Must

// scenario loads a case of flogen and prepares its network.
func scenario(t *testing.T, name string) *flogen.Run {
	t.Helper()
	s, err := flogen.Load(filepath.Join("..", "..", "..", "testdata", "scenarios", name+".toml"))
	must(t, err)
	if name == "case-not-set" {
		s.Faults, s.Minutes = nil, 4 // a test takes the role away itself, and needs the right settings too
	}
	r := &flogen.Run{Scenario: s}
	must(t, r.Prepare())
	r.Network.Settings.ASFile = "" // the collector of these tests has no AS data
	return r
}

func clone(t *testing.T, s *model.Settings) *model.Settings {
	t.Helper()
	raw, err := json.Marshal(s)
	must(t, err)
	out := new(model.Settings)
	must(t, json.Unmarshal(raw, out))
	return out
}

// world is a flow database that the collector filled, by the settings that it had.
type world struct {
	t       *testing.T
	db      *chpool.Pool
	name    string
	store   *chstore.Store
	waiting []*spool.Batch // not delivered yet
	number  uint64         // the newest batch
	only    []string       // the tables that same compares. nil: all
}

// empty makes a world without flows.
func empty(t *testing.T, clock model.Clock) *world {
	t.Helper()
	w := &world{t: t, db: testdb.ClickHouse(t)}
	w.name = w.text("SELECT currentDatabase() AS n")
	w.store = chstore.New(chstore.Options{Options: chdb.Options{Address: os.Getenv("FLO_TEST_CLICKHOUSE"), Database: w.name, User: "default"}, Name: "main", Clock: clock, WithoutTables: true,
		Keep: func() chstore.Keep {
			return chstore.Keep{Flows: 10, Minutes: 30, Hours: 400, RangeHours: 90, Health: 400, DiskPercent: 95}
		}})
	t.Cleanup(w.store.Close)
	return w
}

// collected plays the packets of a scenario to the collector with some settings, and stores what comes out.
func collected(t *testing.T, r *flogen.Run, s *model.Settings) *world {
	t.Helper()
	clock := new(model.TestClock)
	w := empty(t, clock)
	rules, err := enrich.New(s, slog.New(slog.DiscardHandler))
	must(t, err)
	sink := new(fake.Sink)
	clock.Set(r.Scenario.From.Add(-150 * time.Second)) // the routers are registered in the middle of a minute
	group := exporter.New(exporter.Config{Clock: clock, Log: slog.New(slog.DiscardHandler), Enricher: rules, Flows: sink, Health: sink, Limits: exporter.Limits{TemplateWait: 90 * time.Second, Senders: 10}})
	group.Use(s)
	pass := func(to time.Time) {
		for clock.Now().Before(to) {
			group.Settle()
			clock.Add(time.Second)
			group.Tick()
		}
	}
	r.OnPacket = func(p flogen.Packet) error {
		pass(time.Unix(p.Seconds, 0))
		group.Receive(capture.Datagram{At: clock.Now(), From: netip.AddrPortFrom(p.Router.Address, 5000), Data: slices.Clone(p.Data)})
		group.Settle()
		return nil
	}
	_, err = r.Play(t.Context())
	must(t, err)
	pass(clock.Now().Add(15 * time.Minute))
	must(t, group.Close()) // it gives away the flows that it still holds
	var lists []uint32
	for _, p := range s.Providers {
		lists = append(lists, p.Number)
	}
	for some := range slices.Chunk(sink.Flows(), 5000) {
		w.number++
		w.waiting = append(w.waiting, &spool.Batch{Number: w.number, Collector: 1, Flows: some, Lists: lists})
	}
	w.waiting[0].Health = sink.Health()
	return w
}

// deliver stores all but the last n batches that wait.
func (w *world) deliver(but int) {
	w.t.Helper()
	for len(w.waiting) > but {
		must(w.t, w.store.Prepare(w.waiting[0])(w.t.Context(), false))
		w.waiting = w.waiting[1:]
	}
}

func (w *world) text(sql string) (out string) {
	w.t.Helper()
	var n proto.ColStr
	err := w.db.Do(w.t.Context(), ch.Query{Body: sql, Result: proto.Results{{Name: "n", Data: &n}}, OnResult: func(context.Context, proto.Block) error {
		for i := range n.Rows() {
			out += n.Row(i) + "\n"
		}
		return nil
	}})
	if err != nil {
		w.t.Fatalf("%s: %v", sql, err)
	}
	return strings.TrimSuffix(out, "\n")
}

func (w *world) count(sql string) uint64 {
	w.t.Helper()
	n, err := chdb.Number(w.t.Context(), w.db, sql)
	if err != nil {
		w.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// flod is like the real one: it stores one batch after the other, and a hold waits for the one that is on its way only.
type flod struct {
	*world
	fake.Collector
	version uint32
	holds   int
	holding bool
	until   time.Time
	refuses bool              // to hold
	lost    bool              // the hold is over before its time
	short   bool              // the first hold is nearly over after its first swap
	asked   func(what string) // sees each question about the hold
}

func (f *flod) Status(context.Context) (*control.Status, error) {
	var hold *control.Hold
	if f.holding {
		hold = &control.Hold{ID: "x", Ends: f.until}
	} else {
		f.deliver(max(0, len(f.waiting)-1))
	}
	stored := f.number
	if len(f.waiting) > 0 {
		stored = f.waiting[0].Number - 1
	}
	return &control.Status{Settings: f.version, Spool: control.SpoolStatus{Batch: f.number, Hold: hold, Databases: []control.Feed{{Name: "main", Stored: stored}}}}, nil
}

func (f *flod) Hold(context.Context, time.Duration) (*control.Hold, error) {
	if f.holding || f.refuses {
		return nil, errors.New("the flow database does not take flows now")
	}
	f.see("hold")
	f.deliver(max(0, len(f.waiting)-1))
	f.holds, f.holding, f.until = f.holds+1, true, time.Now().Add(time.Hour)
	return &control.Hold{ID: "x", Ends: f.until}, nil
}

func (f *flod) see(what string) {
	if f.asked != nil {
		f.asked(what)
	}
}

func (f *flod) Held(_ context.Context, id string) (*control.Hold, error) {
	f.see("held")
	if !f.holding || f.lost || id != "x" {
		return nil, errors.New("this hold is over")
	}
	h := &control.Hold{ID: id, Ends: f.until}
	if f.short {
		f.short, f.until = false, time.Now().Add(swapTime/2)
	}
	return h, nil
}

func (f *flod) Release(context.Context, string) error {
	f.see("release")
	f.holding = false
	return nil
}

type published struct {
	fake.Settings
	from map[uint32]time.Time
}

func (p *published) Refresh(context.Context) error { return nil }
func (p *published) NoteRebuilt(_ context.Context, number uint32, from time.Time) error {
	p.from[number] = from
	return nil
}

func (w *world) rebuilder(db *pgxpool.Pool, s *model.Settings, f *flod) *Rebuilder {
	return New(Options{Flows: func(context.Context) (*chpool.Pool, error) { return w.db, nil }, DB: db, Store: &published{fake.Settings{S: s}, map[uint32]time.Time{}}, Collector: f, poll: time.Millisecond})
}

func (w *world) rebuild(r *Rebuilder, in settings.RoleRebuild) Result {
	w.t.Helper()
	raw, err := json.Marshal(in)
	must(w.t, err)
	out, err := r.run(w.t.Context(), raw, func(float64) {})
	must(w.t, err)
	return out.(Result)
}

// contents has a query for each table that a rebuild writes: what the table says, without the numbers of batches and settings.
var contents = map[string]string{
	"flow":         "SELECT * EXCEPT (batch, stored, settings) FROM %s.flow",
	"interface_1m": sums("router, interface, time, direction, category, dscp"), "interface_1h": sums("router, interface, time, direction, category, dscp"),
	"site_pair_1m": sums("src_site, dst_site, time, category, initiator"), "site_pair_1h": sums("src_site, dst_site, time, category, initiator"),
	"range_pair_5m": sums("time, * EXCEPT (time, collector, batch, bytes, packets, flows)"), "range_pair_1h": sums("time, * EXCEPT (time, collector, batch, bytes, packets, flows)"),
	"outside_5m": sums("mark, site, direction, provider, asn, category, time"), "outside_1h": sums("mark, site, direction, provider, asn, category, time"),
	"host_5m":     sums("site, host, direction, far_site, time"),
	"router_1m":   "SELECT * FROM %s.router_1m FINAL",
	"coverage_1m": "SELECT * FROM %s.coverage_1m FINAL",
}

func sums(keys string) string {
	return "SELECT " + keys + ", collector, sum(bytes), sum(packets), sum(flows) FROM %s.TABLE GROUP BY ALL HAVING sum(flows) > 0 OR sum(bytes) > 0 OR sum(packets) > 0"
}

// same holds every table of two databases against each other.
func (w *world) same(other *world) {
	w.t.Helper()
	for table, sql := range contents {
		if w.only != nil && !slices.Contains(w.only, table) {
			continue
		}
		sql = strings.ReplaceAll(sql, "TABLE", table)
		one, two := fmt.Sprintf(sql, w.name), fmt.Sprintf(sql, other.name)
		if n := w.count("SELECT count() AS n FROM (" + two + ")"); n == 0 {
			w.t.Errorf("%s: there is nothing to compare", table)
		}
		for what, q := range map[string]string{"is not right": one + " EXCEPT ALL " + two, "is missing": two + " EXCEPT ALL " + one} {
			if n := w.count("SELECT count() AS n FROM (" + q + ")"); n > 0 {
				w.t.Errorf("%s: %d rows of what %s, such as\n%s", table, n, what, w.text("SELECT toString(tuple(*)) AS n FROM ("+q+") ORDER BY n LIMIT 3"))
			}
		}
	}
}

func (w *world) differs(other *world, table string) bool {
	sql := strings.ReplaceAll(contents[table], "TABLE", table)
	one, two := fmt.Sprintf(sql, w.name), fmt.Sprintf(sql, other.name)
	return w.count("SELECT count() AS n FROM (("+one+" EXCEPT ALL "+two+") UNION ALL ("+two+" EXCEPT ALL "+one+"))") > 0
}

// agrees holds the totals of the summaries against the records of the same database.
func (w *world) agrees() {
	w.t.Helper()
	const total = "SELECT toString((sum(bytes), sum(packets), sum(flows))) AS n FROM "
	want := w.text("SELECT toString((sum(bytes), sum(packets), count())) AS n FROM flow WHERE mark = 1")
	for _, table := range []string{"site_pair_1m", "site_pair_1h", "range_pair_5m", "range_pair_1h"} {
		if got := w.text(total + table); got != want {
			w.t.Errorf("%s has %s, and the records %s", table, got, want)
		}
	}
}
