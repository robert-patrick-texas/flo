package rebuild

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// After a rebuild every table says what it would say if the collector had had the right settings from the start: the records, each summary,
// the measures of the routers and the coverage.
func TestARebuildIsAsIfTheRoleHadBeenRight(t *testing.T) {
	for _, x := range []struct {
		scenario string
		spoil    func(*model.Settings) (changed []int64)
	}{
		{"case-not-set", without("s03-wan-r01", model.RoleNotSet)},     // nobody had set the role
		{"case-not-set", without("s03-wan-r01", model.RoleWAN)},        // a wrong one
		{"case-egress-only", without("s03-wan-r01", model.RoleNotSet)}, // and the router meters nothing that arrives
		{"case-renumber", func(s *model.Settings) (ids []int64) { // the new numbers after a restart were known late
			for i := range s.Interfaces {
				if x := &s.Interfaces[i]; len(x.Indexes) > 1 {
					x.Indexes = x.Indexes[:1]
					x.Indexes[0].To = nil
					ids = append(ids, int64(x.ID))
				}
			}
			return ids
		}},
	} {
		t.Run(x.scenario, func(t *testing.T) {
			t.Parallel()
			run := scenario(t, x.scenario)
			right := run.Network.Settings
			wrong := clone(t, right)
			ids := x.spoil(wrong)
			if len(ids) == 0 {
				t.Fatal("nothing is wrong")
			}
			a, b := collected(t, run, wrong), collected(t, scenario(t, x.scenario), right)
			b.deliver(0)
			a.deliver(1) // the last batch is still on its way when the rebuild begins
			const old = "INSERT INTO site_pair_1h (time, src_site, dst_site, category, initiator, collector, bytes, packets, flows, batch) VALUES ('2026-12-03 10:00:00', 101, 102, 101, 1, 1, 77, 7, 1, 1)"
			for _, w := range []*world{a, b} { // of a day whose records are gone
				must(t, chdb.Exec(t.Context(), w.db, old))
			}
			if !a.differs(b, "site_pair_1m") {
				t.Fatal("the wrong role made no difference")
			}
			f := &flod{world: a, version: right.Version}
			from := run.Scenario.From
			out := a.rebuild(a.rebuilder(testdb.Postgres(t), right, f), settings.RoleRebuild{Interfaces: ids, Rebuild: apitypes.Rebuild{Kind: "role", From: from.Add(-time.Hour), To: from.Add(2 * time.Hour)}})
			if out.Changed == 0 || out.Days != 1 || f.holds != 1 || f.holding {
				t.Errorf("%+v, %d holds", out, f.holds)
			}
			a.same(b)
			for table, which := range map[string]string{"interface_1m": "mark != 4", "site_pair_1m": "mark = 1", "site_pair_1h": "mark = 1", "range_pair_1h": "mark = 1"} {
				if n, want := a.count("SELECT toUInt64(max(batch)) AS n FROM "+table), a.count("SELECT toUInt64(max(batch)) AS n FROM flow WHERE "+which); n < want {
					t.Errorf("the highest batch of %s is %d, and it has flows of batch %d: flod would send that one again", table, n, want)
				}
			}
			if left := a.text("SELECT name AS n FROM system.tables WHERE database = currentDatabase() AND name LIKE 'rebuild%'"); left != "" {
				t.Errorf("tables stay: %s", left)
			}
		})
	}
}

// without takes the entry roles of a router away.
func without(router string, role model.Role) func(*model.Settings) []int64 {
	return func(s *model.Settings) (ids []int64) {
		for i := range s.Interfaces {
			x := &s.Interfaces[i]
			for _, r := range s.Routers {
				if r.ID == x.Router && r.Name == router && x.Role.Entry() {
					x.Role = role
					ids = append(ids, int64(x.ID))
				}
			}
		}
		return ids
	}
}

// A hold that ends too early stops the job before it replaces anything, and the job can begin again.
func TestALostHoldReplacesNothing(t *testing.T) {
	t.Parallel()
	run := scenario(t, "case-not-set")
	right := run.Network.Settings
	wrong := clone(t, right)
	ids := without("s03-wan-r01", model.RoleNotSet)(wrong)
	a := collected(t, run, wrong)
	a.deliver(0)
	before := a.text("SELECT toString((count(), sum(mark), sum(cityHash64(*)))) AS n FROM flow")
	f := &flod{world: a, lost: true, version: right.Version}
	r := a.rebuilder(testdb.Postgres(t), right, f)
	raw := `{"kind":"role","interfaces":[` + strings.Trim(strings.Join(strings.Fields(fmt.Sprint(ids)), ","), "[]") + `],"from":"2026-12-14T10:00:00Z","to":"2026-12-14T11:00:00Z"}`
	if _, err := r.run(t.Context(), []byte(raw), func(float64) {}); err == nil || !strings.Contains(err.Error(), "hold is over") {
		t.Fatalf("got %v", err)
	}
	if a.text("SELECT toString((count(), sum(mark), sum(cityHash64(*)))) AS n FROM flow") != before || f.holding {
		t.Error("the table changed, or flod still waits")
	}
}

// records counts those that a condition holds for.
func (w *world) records(where string) uint64 {
	return w.count("SELECT count() AS n FROM flow WHERE " + where)
}

// A range that came later takes its flows from the range around it, in the records and in the summaries.
func TestARangeThatCameLater(t *testing.T) {
	t.Parallel()
	run := scenario(t, "case-not-set")
	right := run.Network.Settings
	i := slices.IndexFunc(right.Ranges, func(r model.Range) bool {
		return r.Parent >= model.FirstNumber && r.Scope == model.ScopePrivate && r.Prefix.Addr().Is4()
	})
	late := right.Ranges[i]
	wrong := clone(t, right)
	wrong.Ranges = slices.Delete(wrong.Ranges, i, i+1)
	a, b := collected(t, run, wrong), collected(t, scenario(t, "case-not-set"), right)
	a.deliver(0)
	b.deliver(0)
	f := &flod{world: a, version: right.Version}
	r := a.rebuilder(testdb.Postgres(t), right, f)
	in := settings.RoleRebuild{Rebuild: apitypes.Rebuild{Kind: "range", Id: int64(late.Number), From: run.Scenario.From.Add(-time.Hour), To: run.Scenario.From.Add(2 * time.Hour)}}
	would, err := r.Count(t.Context(), in)
	must(t, err)
	out := a.rebuild(r, in)
	if out.Changed == 0 || out.Changed != would {
		t.Errorf("%d records changed, and a dry run said %d", out.Changed, would)
	}
	a.same(b)
	if from := r.o.Store.(*published).from[late.Number]; from.IsZero() || from.Before(in.From) {
		t.Errorf("the summaries know the range from %v on", from)
	}
	if would, err = r.Count(t.Context(), in); err != nil || would != 0 {
		t.Errorf("a second time %d records would change: %v", would, err)
	}
}

func TestCategoriesAndTagsOfThePast(t *testing.T) {
	t.Parallel()
	run := scenario(t, "case-not-set")
	right := run.Network.Settings
	right.Tags = append(right.Tags, model.Tag{ID: 900, Name: "Web", Slug: "web", Rules: []model.Rule{{Number: 9000, Protocols: []uint8{6}, Ports: []model.PortRange{{From: 443, To: 443}}}}}, model.Tag{ID: 899, Name: "Case", Slug: "case", Rules: []model.Rule{{Number: 9001, DSCP: []uint8{63}}}})
	wrong := clone(t, right)
	wrong.Tags = wrong.Tags[:len(wrong.Tags)-2]
	wrong.Categories = wrong.Categories[1:]
	a, b := collected(t, run, wrong), collected(t, scenario(t, "case-not-set"), right)
	a.deliver(0)
	b.deliver(0)
	f := &flod{world: a, version: right.Version}
	r := a.rebuilder(testdb.Postgres(t), right, f)
	r.o.Search = query.New(query.Options{Pool: a.db, Settings: fake.Settings{S: right}, Directory: fake.Directory{}, Limits: func() query.Limits { return query.Limits{} }})
	all := apitypes.Rebuild{From: run.Scenario.From.Add(-time.Hour), To: run.Scenario.From.Add(2 * time.Hour), Reason: "Case 1234"}
	do := func(kind string, id int64, match string) Result {
		in := settings.RoleRebuild{Rebuild: all}
		in.Kind, in.Id, in.Match = apitypes.RebuildKind(kind), id, match
		return a.rebuild(r, in)
	}
	if out := do("category", 0, ""); out.Changed == 0 {
		t.Error("no category changed")
	}
	if out := do("tag", 900, ""); out.Changed == 0 {
		t.Error("no tag was set")
	}
	a.same(b)
	web := a.records("has(tags, 900)")
	if web == 0 {
		t.Fatal("no flow is of the web")
	}
	if out := do("tag-remove", 900, ""); out.Changed != web || a.records("has(tags, 900)") != 0 {
		t.Errorf("%+v, want %d", out, web)
	}
	// A search finds the same records as the query layer: each word at either end.
	site := func(code string) uint32 {
		return right.Sites[slices.IndexFunc(right.Sites, func(s model.Site) bool { return s.Code == code })].ID
	}
	where := fmt.Sprintf("(src_site = %[1]d OR dst_site = %[1]d) AND protocol IN (6, 17) AND (src_port = 443 OR dst_port = 443) AND NOT (src_site = %[2]d OR dst_site = %[2]d)", site("S01"), site("S02"))
	want := a.records(where)
	if out := do("tag-add", 899, "site:S01 port:443 -site:S02"); want == 0 || out.Changed != want || a.records("tags = [899] AND "+where) != want {
		t.Errorf("%+v, want %d", out, want)
	}
	for _, x := range []struct{ match, says string }{{"", "Nothing says"}, {"nonsense:x", "mistake"}, {"far.site:S01", "does not go with tag-add"}, {">1GB", "does not go with tag-add"}} {
		if _, err := r.Count(t.Context(), settings.RoleRebuild{Rebuild: apitypes.Rebuild{Kind: "tag-add", Id: 899, Match: x.match, From: all.From, To: all.To}}); err == nil || !strings.Contains(err.Error(), x.says) {
			t.Errorf("%q: %v", x.match, err)
		}
	}
	db := r.o.DB
	var n int
	must(t, db.QueryRow(t.Context(), "SELECT count(*) FROM audit WHERE action = 'corrected' AND reason = 'Case 1234' AND (after->>'records_changed')::int > 0").Scan(&n))
	if n != 4 {
		t.Errorf("%d of 4 runs are in the audit", n)
	}
}

// A record counts in the hour after its start too, also past midnight. Where the day before is gone, its part in the first hour stays.
func TestARebuildPastMidnight(t *testing.T) {
	t.Parallel()
	night := func() *flogen.Run {
		run := scenario(t, "case-not-set")
		run.Scenario.From = time.Date(2026, 12, 31, 23, 58, 0, 0, time.UTC) // it is a new month too
		return run
	}
	run := night()
	right := run.Network.Settings
	wrong := clone(t, right)
	ids := without("s03-wan-r01", model.RoleNotSet)(wrong)
	a, b := collected(t, run, wrong), collected(t, night(), right)
	a.deliver(0)
	b.deliver(0)
	c := collected(t, night(), wrong)
	c.deliver(0)
	db := testdb.Postgres(t)
	in := settings.RoleRebuild{Interfaces: ids, Rebuild: apitypes.Rebuild{Kind: "role", From: run.Scenario.From.Add(-time.Hour), To: run.Scenario.From.Add(2 * time.Hour)}}
	f := &flod{world: a, version: right.Version}
	if out := a.rebuild(a.rebuilder(db, right, f), in); out.Days != 2 || f.holds != 2 {
		t.Errorf("%+v", out)
	}
	a.same(b)
	// A period that ends at midnight leaves the records of the next day alone, and yet corrects what the evening gave it.
	e := collected(t, night(), wrong)
	e.deliver(0)
	evening := in
	evening.To = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	if out := e.rebuild(e.rebuilder(db, right, &flod{world: e, version: right.Version}), evening); out.Days != 1 || out.Changed == 0 {
		t.Errorf("%+v", out)
	}
	e.agrees()
	const total = "SELECT toString((sum(bytes), sum(flows))) AS n FROM site_pair_1h"
	before := c.text(total)
	must(t, chdb.Exec(t.Context(), c.db, "ALTER TABLE flow DROP PARTITION 20261231"))
	out := c.rebuild(c.rebuilder(db, right, &flod{world: c, version: right.Version}), in)
	if after := c.text(total); after != before || !strings.Contains(out.Summary, "The records of 1 days are gone") {
		t.Errorf("%s, and before %s: %+v", after, before, out)
	}
}

// What cannot be done now is tried again later, and changes nothing.
func TestARebuildWaits(t *testing.T) {
	t.Parallel()
	run := scenario(t, "case-not-set")
	right := run.Network.Settings
	a := collected(t, run, right)
	a.deliver(0)
	f := &flod{world: a, version: right.Version - 1}
	r := a.rebuilder(testdb.Postgres(t), right, f)
	const raw = `{"kind":"role","from":"2026-12-14T10:00:00Z","to":"2026-12-14T11:00:00Z"}`
	if _, err := r.run(t.Context(), []byte(raw), func(float64) {}); err == nil || !strings.Contains(err.Error(), "the newest is") {
		t.Errorf("flod has older settings: %v", err)
	}
	f.version, f.holding = right.Version, true
	if _, err := r.run(t.Context(), []byte(raw), func(float64) {}); err == nil || !strings.Contains(err.Error(), "another job holds") {
		t.Errorf("another job holds the delivery: %v", err)
	}
	if !f.holding {
		t.Error("the hold of another job was released")
	}
	for _, bad := range []string{`{"kind":"role","from":"2026-12-14T11:00:00Z","to":"2026-12-14T11:00:00Z"}`, `{"kind":"tag","id":12345,"from":"2026-12-14T10:00:00Z","to":"2026-12-14T11:00:00Z"}`, `{"kind":"range","id":12345,"from":"2026-12-14T10:00:00Z","to":"2026-12-14T11:00:00Z"}`, `{"kind":"x","from":"2026-12-14T10:00:00Z","to":"2026-12-14T11:00:00Z"}`} {
		if _, err := r.run(t.Context(), []byte(bad), func(float64) {}); err == nil {
			t.Errorf("%s was done", bad)
		}
	}
}

// arriving is the delivery of a real spool.
type arriving struct {
	fake.Collector
	spool   *spool.Spool
	version uint32
}

func (a *arriving) Status(context.Context) (*control.Status, error) {
	return &control.Status{Settings: a.version}, nil
}
func (a *arriving) Hold(ctx context.Context, limit time.Duration) (*control.Hold, error) {
	return a.spool.Hold(ctx, limit)
}
func (a *arriving) Held(ctx context.Context, id string) (*control.Hold, error) {
	return a.spool.Held(ctx, id)
}
func (a *arriving) Release(ctx context.Context, id string) error { return a.spool.Release(ctx, id) }

// Flows go on arriving while the day is copied and swapped, through the real spool. None is lost, and none is there twice.
func TestARebuildWhileFlowsArrive(t *testing.T) {
	t.Parallel()
	run := scenario(t, "case-not-set")
	right := run.Network.Settings
	wrong := clone(t, right)
	ids := without("s03-wan-r01", model.RoleNotSet)(wrong)
	a, b := collected(t, run, wrong), collected(t, scenario(t, "case-not-set"), right)
	flows := func(w *world) (out []model.Flow) {
		for _, x := range w.waiting {
			out = append(out, x.Flows...)
		}
		slices.SortFunc(out, func(x, y model.Flow) int { // the routers hand their flows over side by side, so each run has another order
			return cmp.Or(cmp.Compare(x.Received, y.Received), cmp.Compare(x.Router, y.Router), cmp.Compare(x.Start, y.Start), x.Src.Compare(y.Src), x.Dst.Compare(y.Dst), cmp.Compare(x.SrcPort, y.SrcPort), cmp.Compare(x.DstPort, y.DstPort),
				cmp.Compare(x.Protocol, y.Protocol), cmp.Compare(x.InIf, y.InIf), cmp.Compare(x.Bytes, y.Bytes))
		})
		return out
	}
	before, after := flows(a), flows(b)
	half := len(before) / 2
	b.deliver(0)
	s, err := spool.Open(t.Context(), spool.Options{Directory: t.TempDir(), Collector: 1, Databases: []spool.Database{a.store}, Settings: fake.Settings{S: right}, Clock: model.SystemClock{}, Log: slog.New(slog.DiscardHandler),
		Limits: func() spool.Limits { return spool.Limits{Bytes: 1 << 30, Records: 700, Wait: 10 * time.Millisecond} }})
	must(t, err)
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- s.Run(ctx) }()
	put := func(list []model.Flow, wait time.Duration) {
		for some := range slices.Chunk(list, 300) {
			if err := s.Put(ctx, some); err != nil {
				t.Error(err)
			}
			time.Sleep(wait) // the pace of the arrival, not a wait for something
		}
	}
	must(t, s.PutHealth(ctx, a.waiting[0].Health[0]))
	put(before[:half], 0)
	for end := time.Now().Add(20 * time.Second); a.records("true") < uint64(half); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the first half is not stored")
		}
	}
	arrived := make(chan struct{})
	go func() { put(after[half:], 30*time.Millisecond); close(arrived) }()
	c := &arriving{spool: s, version: right.Version}
	r := New(Options{Flows: func(context.Context) (*chpool.Pool, error) { return a.db, nil }, DB: testdb.Postgres(t), Store: &published{fake.Settings{S: right}, map[uint32]time.Time{}}, Collector: c})
	in := settings.RoleRebuild{Interfaces: ids, Rebuild: apitypes.Rebuild{Kind: "role", From: run.Scenario.From.Add(-time.Hour), To: run.Scenario.From.Add(2 * time.Hour)}}
	runs := 0
	for more := true; more; runs++ { // at least once while flows arrive
		a.rebuild(r, in)
		select {
		case <-arrived:
			more = false
		default:
		}
	}
	must(t, s.Drain(ctx))
	stop()
	must(t, <-ended)
	t.Logf("%d rebuilds while %d flows arrived", runs, len(after)-half)
	a.only = []string{"flow", "interface_1m", "interface_1h", "site_pair_1m", "site_pair_1h", "range_pair_5m", "range_pair_1h", "outside_5m", "outside_1h", "host_5m"} // the measures did not go this way
	a.same(b)
}

// The newest batch may have nothing in a summary any more. Its number stays there all the same, or flod would send it again.
func TestTheHighestBatchStays(t *testing.T) {
	t.Parallel()
	run := scenario(t, "case-not-set")
	first := run.Network.Settings
	then := clone(t, first)
	ids := without("s03-wan-r01", model.RoleWAN)(then)
	a := collected(t, run, first)
	router := first.Routers[slices.IndexFunc(first.Routers, func(r model.Router) bool { return r.Name == "s03-wan-r01" })].ID
	var last model.Flow
	for _, x := range a.waiting {
		for _, f := range x.Flows {
			if f.Router == router && f.Mark == model.Counted {
				last = f
			}
		}
	}
	a.number++
	a.waiting = append(a.waiting, &spool.Batch{Number: a.number, Collector: 1, Flows: []model.Flow{last}})
	a.deliver(0)
	in := settings.RoleRebuild{Interfaces: ids, Rebuild: apitypes.Rebuild{Kind: "role", From: run.Scenario.From.Add(-time.Hour), To: run.Scenario.From.Add(2 * time.Hour)}}
	a.rebuild(a.rebuilder(testdb.Postgres(t), then, &flod{world: a, version: then.Version}), in)
	a.agrees()
	for _, table := range []string{"flow", "interface_1m", "site_pair_1m", "site_pair_1h", "range_pair_5m", "range_pair_1h", "host_5m"} {
		if n := a.count("SELECT toUInt64(max(batch)) AS n FROM " + table); n != a.number {
			t.Errorf("the highest batch of %s is %d, and flod has stored %d", table, n, a.number)
		}
	}
}

// The role of one router changes what another one of its site counts: the packet that R1 hands to R2 over the LAN counts at R2 alone.
func TestARoleReachesTheOtherRouter(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	lan := func(id, router uint32, address string) model.Interface {
		return model.Interface{ID: id, Router: router, Name: "LAN", Role: model.RoleHosts, Addresses: []netip.Addr{netip.MustParseAddr(address)}, Indexes: []model.IndexPeriod{{Index: 1}}}
	}
	s := &model.Settings{Format: model.SettingsFormat, Version: 3, Sites: []model.Site{{ID: 101, Code: "S01"}, {ID: 102, Code: "S02"}},
		Routers:    []model.Router{{ID: 301, Name: "r1", Site: 101}, {ID: 302, Name: "r2", Site: 101}, {ID: 303, Name: "elsewhere", Site: 102}},
		Interfaces: []model.Interface{lan(501, 301, "198.18.0.1"), lan(502, 302, "198.18.0.2"), lan(503, 303, "198.18.1.1")}}
	w := empty(t, model.SystemClock{})
	flow := func(router uint32) model.Flow {
		return model.Flow{Record: model.Record{Router: router, Start: at.UnixMilli(), End: at.UnixMilli() + 1000, Exported: at.UnixMilli() + 1000, Received: at.UnixMilli() + 1000, Src: netip.MustParseAddr("198.18.0.9"), Dst: netip.MustParseAddr("198.18.1.9"),
			Protocol: 6, NextHop: netip.MustParseAddr("198.18.0.2"), Bytes: 1000, Packets: 1, InIf: 1, OutIf: 1}, SrcFacts: model.Facts{Range: 2, Site: 101, Scope: model.ScopePrivate, Class: model.ClassInternal},
			DstFacts: model.Facts{Range: 2, Site: 102, Scope: model.ScopePrivate, Class: model.ClassInternal}, InRole: model.RoleHosts, Mark: model.Counted, Category: 1, Rule: 1, Initiator: 1, Settings: 2}
	}
	w.waiting, w.number = []*spool.Batch{{Number: 1, Collector: 1, Flows: []model.Flow{flow(301), flow(302), flow(303)}}}, 1
	w.deliver(0)
	// The record of R2 stays counted. R1 counted the same packet too, while the LAN of R2 had no role. The router elsewhere is not looked at.
	out := w.rebuild(w.rebuilder(testdb.Postgres(t), s, &flod{world: w, version: 3}), settings.RoleRebuild{Interfaces: []int64{502}, Rebuild: apitypes.Rebuild{Kind: "role", From: at.Add(-time.Hour), To: at.Add(time.Hour)}})
	if got := w.text("SELECT toString(groupArray((router, mark))) AS n FROM (SELECT router, mark FROM flow ORDER BY router)"); got != "[(301,2),(302,1),(303,1)]" || out.Changed != 1 || out.Read != 2 {
		t.Errorf("%s: %+v", got, out)
	}
	w.agrees()
	// Without any role nothing counts, and the summaries are empty.
	for i := range s.Interfaces {
		s.Interfaces[i].Role = model.RoleNotSet
	}
	out = w.rebuild(w.rebuilder(testdb.Postgres(t), s, &flod{world: w, version: 3}), settings.RoleRebuild{Rebuild: apitypes.Rebuild{Kind: "role", From: at.Add(-time.Hour), To: at.Add(time.Hour)}})
	if n := w.count("SELECT count() AS n FROM site_pair_1h"); n != 0 || out.Changed != 3 || w.records("mark = 1") != 0 {
		t.Errorf("%d rows count what no router counts: %+v", n, out)
	}
}
