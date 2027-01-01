package rebuild

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/jobs"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// asked gives the total of all counted traffic, as a page shows it.
func (w *world) asked(run *flogen.Run) (bytes uint64, c model.Coverage) {
	w.t.Helper()
	clock := new(model.TestClock)
	clock.Set(run.Scenario.From.Add(time.Hour))
	q := query.New(query.Options{Pool: w.db, Settings: fake.Settings{S: run.Network.Settings}, Clock: clock, Limits: func() query.Limits {
		return query.Limits{Timeout: time.Minute, Memory: 16 << 30, ReadRecords: 1e10, AtOnce: 8, PerAccount: 8, Cores: 8, ExportRows: 1e6, ExportSize: 1 << 30}
	}})
	ask := func(length time.Duration) *model.Answer {
		out, err := q.Query(w.t.Context(), model.Viewer{Key: "account:1", Account: 1, Name: "Example Admin", Role: model.Admin},
			model.Query{Kind: "total", View: "counted", Measure: "bytes", Time: model.TimeRange{From: run.Scenario.From, To: run.Scenario.From.Add(length)}})
		must(w.t, err)
		return out
	}
	out := ask(4 * time.Minute)
	for _, x := range []*float64{out.Total.In, out.Total.Out} {
		if x != nil {
			bytes += uint64(*x)
		}
	}
	// The routers are silent after the scenario. So nobody knows whether the last reports of its last 15 seconds came: contract/query.md.
	return bytes, ask(4*time.Minute - 15*time.Second).Info.Coverage
}

const countedBytes = "SELECT toUInt64(sum(bytes)) AS n FROM flow WHERE mark = 1"

// twice gives the WAN side of a router the role hosts: its traffic counts twice.
func twice(s *model.Settings) (ids []int64) {
	for i := range s.Interfaces {
		x := &s.Interfaces[i]
		if s.Routers[slices.IndexFunc(s.Routers, func(r model.Router) bool { return r.ID == x.Router })].Name == "s03-wan-r01" && !x.Role.Entry() && x.Role != model.RoleNotSet {
			x.Role = model.RoleHosts
			ids = append(ids, int64(x.ID))
		}
	}
	return ids
}

func roleJob(t *testing.T, run *flogen.Run, ids []int64) (in settings.RoleRebuild, raw []byte) {
	t.Helper()
	in = settings.RoleRebuild{Interfaces: ids, Rebuild: apitypes.Rebuild{Kind: "role", From: run.Scenario.From.Add(-time.Hour), To: run.Scenario.From.Add(2 * time.Hour)}}
	raw, err := json.Marshal(in)
	must(t, err)
	return in, raw
}

// A rebuild that ends between the records and their totals leaves a total that is wrong. Each answer says so, until a rebuild of that day,
// also a smaller one, makes all of its totals again.
func TestAHalfDayIsNotComplete(t *testing.T) {
	t.Parallel()
	run := scenario(t, "case-not-set")
	right := run.Network.Settings
	wrong := clone(t, right)
	_, raw := roleJob(t, run, twice(wrong))
	a := collected(t, run, wrong)
	a.deliver(0)
	if _, c := a.asked(run); c.Status != apitypes.CoverageStatusComplete {
		t.Fatalf("before the rebuild the answer is %s: %q", c.Status, c.Notes)
	}
	must(t, chdb.Exec(t.Context(), a.db, "ALTER TABLE interface_1m ADD CONSTRAINT refuses CHECK 0"))
	r := a.rebuilder(testdb.Postgres(t), right, &flod{world: a, version: right.Version})
	for range 2 {
		if _, err := r.run(t.Context(), raw, func(float64) {}); err == nil || !strings.Contains(err.Error(), "A part of its totals is not") {
			t.Fatalf("got %v", err)
		}
	}
	want := a.count(countedBytes)
	got, c := a.asked(run)
	if got == want || c.Status != apitypes.CoverageStatusIncomplete || len(c.Notes) != 1 || !strings.Contains(c.Notes[0], "is not finished") {
		t.Errorf("the total is %d, the records have %d, and the answer is %s: %q", got, want, c.Status, c.Notes)
	}
	must(t, chdb.Exec(t.Context(), a.db, "ALTER TABLE interface_1m DROP CONSTRAINT refuses"))
	a.rebuild(r, settings.RoleRebuild{Rebuild: apitypes.Rebuild{Kind: "category", From: run.Scenario.From, To: run.Scenario.From.Add(time.Minute)}})
	if got, c := a.asked(run); got != want || c.Status != apitypes.CoverageStatusComplete {
		t.Errorf("after the next rebuild the total is %d, the records have %d, and the answer is %s: %q", got, want, c.Status, c.Notes)
	}
	a.agrees()
}

// Nothing counts any more after a correction. What flod then sends again, after a replay or without its cursor, stays out of the totals.
func TestAnEmptyTotalKeepsItsBatches(t *testing.T) {
	t.Parallel()
	run := scenario(t, "case-not-set")
	then := clone(t, run.Network.Settings)
	var ids []int64
	for i := range then.Interfaces {
		if x := &then.Interfaces[i]; x.Role.Entry() {
			x.Role = model.RoleNotSet
			ids = append(ids, int64(x.ID))
		}
	}
	a := collected(t, run, run.Network.Settings)
	all := slices.Clone(a.waiting)
	a.deliver(0)
	in, _ := roleJob(t, run, ids)
	a.rebuild(a.rebuilder(testdb.Postgres(t), then, &flod{world: a, version: then.Version}), in)
	for _, table := range []string{"site_pair_1m", "site_pair_1h", "range_pair_5m", "range_pair_1h", "outside_5m", "outside_1h", "host_5m"} {
		must(t, chdb.Exec(t.Context(), a.db, "OPTIMIZE TABLE "+table+" FINAL")) // a merge removes rows without any amount
	}
	for _, b := range all {
		must(t, a.store.Prepare(b)(t.Context(), true))
	}
	if n := a.records("mark = 1"); n != 0 {
		t.Fatalf("%d records count", n)
	}
	a.agrees()
	if n := a.count("SELECT toUInt64(sum(bytes)) AS n FROM host_5m"); n != 0 {
		t.Errorf("the hosts have %d bytes", n)
	}
}

// lateProxy stands between a rebuild and the flow database. The connection breaks at the exchange of the records, and the database gets that
// statement only when the test says so.
type lateProxy struct {
	net.Listener
	goes, ran chan struct{}
}

func lateExchange(t *testing.T) *lateProxy {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	p := &lateProxy{l, make(chan struct{}), make(chan struct{})}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			server, err := net.Dial("tcp", os.Getenv("FLO_TEST_CLICKHOUSE"))
			if err != nil {
				_ = c.Close()
				return
			}
			go p.send(c, server)
		}
	}()
	return p
}

func (p *lateProxy) send(c, server net.Conn) {
	defer server.Close()
	answered := make(chan struct{})
	go func() {
		_, _ = io.Copy(c, server) // it ends with the first answer that nobody takes
		_ = c.Close()
		close(answered)
	}()
	b := make([]byte, 64<<10)
	for {
		n, err := c.Read(b)
		if bytes.Contains(b[:n], []byte("EXCHANGE TABLES flow AND")) {
			_ = c.Close()
			<-p.goes
			_, _ = server.Write(b[:n])
			<-answered
			close(p.ran)
			return
		}
		if _, bad := server.Write(b[:n]); bad != nil || err != nil {
			return
		}
	}
}

// The answer to the exchange is lost, and the database runs it only after flod has its delivery back. It takes no flow away.
func TestAnExchangeThatComesLate(t *testing.T) {
	t.Parallel()
	run := scenario(t, "case-not-set")
	right := run.Network.Settings
	wrong := clone(t, right)
	in, raw := roleJob(t, run, without("s03-wan-r01", model.RoleNotSet)(wrong))
	a := collected(t, run, wrong)
	all := 0
	for _, b := range a.waiting {
		all += len(b.Flows)
	}
	last := a.waiting[len(a.waiting)-1]
	a.waiting = a.waiting[:len(a.waiting)-1]
	a.deliver(0)
	p := lateExchange(t)
	db, err := chdb.Open(t.Context(), chdb.Options{Address: p.Addr().String(), Database: a.reach.Database, User: "default"})
	must(t, err)
	defer db.Close()
	f := &flod{world: a, version: right.Version}
	f.asked = func(what string) {
		if what == "release" {
			f.asked = nil
			must(t, a.store.Prepare(last)(t.Context(), false)) // flod goes on
			close(p.goes)
			<-p.ran
		}
	}
	r := a.rebuilder(testdb.Postgres(t), right, f)
	r.o.Flows = func(context.Context) (*chpool.Pool, error) { return db, nil }
	if _, err := r.run(t.Context(), raw, func(float64) {}); err == nil || f.asked != nil {
		t.Fatalf("the exchange had an answer: %v", err)
	}
	a.rebuild(a.rebuilder(testdb.Postgres(t), right, f), in)
	if n := a.records("true"); n != uint64(all) {
		t.Errorf("%d records are there, and flod stored %d", n, all)
	}
	a.agrees()
}

// A flo-worker that was killed may have left such an exchange too.
func TestAHoldThatWasLeft(t *testing.T) {
	t.Parallel()
	a := empty(t, new(model.TestClock))
	must(t, chdb.Exec(t.Context(), a.db, "CREATE TABLE rebuild_flow AS flow"))
	f, tables := &flod{world: a, holding: true}, uint64(9)
	f.asked = func(what string) {
		if what == "release" {
			tables = a.count("SELECT count() AS n FROM system.tables WHERE database = currentDatabase() AND name LIKE 'rebuild%'")
		}
	}
	must(t, Free(t.Context(), f, func(context.Context) (*chpool.Pool, error) { return a.db, nil }))
	if f.holding || tables != 0 {
		t.Errorf("flod still waits: %v. As it went on, %d tables were left", f.holding, tables)
	}
}

// begin opens the real spool of a folder, and gives what stops it.
func (a *arriving) begin(w *world, dir string, set *model.Settings, clock model.Clock) (stop func()) {
	s, err := spool.Open(w.t.Context(), spool.Options{Directory: dir, Collector: 1, Databases: []spool.Database{w.store}, Settings: fake.Settings{S: set}, Clock: clock, Log: slog.New(slog.DiscardHandler),
		Limits: func() spool.Limits { return spool.Limits{Bytes: 1 << 30, Records: 5000, Wait: 10 * time.Millisecond} }})
	must(w.t, err)
	ctx, end := context.WithCancel(w.t.Context())
	ended := make(chan error, 1)
	go func() { ended <- s.Run(ctx) }()
	a.spool = s
	return func() { end(); must(w.t, <-ended) }
}

// The flow database loses all that it has, and flod sends its flows again, with the roles that they had on their arrival. A correction that
// was done before begins again, once.
func TestALossUndoesNoCorrection(t *testing.T) {
	t.Parallel()
	run := scenario(t, "case-not-set")
	right := run.Network.Settings
	wrong := clone(t, right)
	_, raw := roleJob(t, run, twice(wrong))
	a, dir, db := collected(t, run, wrong), t.TempDir(), testdb.Postgres(t)
	health, flows, want := a.waiting[0].Health, a.sorted(), uint64(0)
	for _, x := range collected(t, scenario(t, "case-not-set"), right).sorted() {
		if x.Mark == model.Counted {
			want += x.Bytes
		}
	}
	c, clock := &arriving{version: right.Version}, new(model.TestClock)
	clock.Set(run.Scenario.From.Add(5 * time.Minute))
	begin := func() func() { return c.begin(a, dir, wrong, clock) }
	stop := begin()
	for _, h := range health {
		must(t, c.spool.PutHealth(t.Context(), h))
	}
	must(t, c.spool.Drain(t.Context())) // so the measures have a batch of their own, as in a quiet minute
	put := func(list []model.Flow) {
		for some := range slices.Chunk(list, 300) {
			must(t, c.spool.Put(t.Context(), some))
		}
		must(t, c.spool.Drain(t.Context()))
	}
	put(flows[:len(flows)-300])
	_, err := db.Exec(t.Context(), "INSERT INTO job (kind, input) VALUES ($1, $2)", Kind, raw)
	must(t, err)
	r := New(Options{Flows: func(context.Context) (*chpool.Pool, error) { return a.db, nil }, DB: db, Store: &published{fake.Settings{S: right}, map[uint32]time.Time{}}, Collector: c, poll: 10 * time.Millisecond})
	work := func(want string) {
		t.Helper()
		var state string
		must(t, r.Again(t.Context()))
		must(t, db.QueryRow(t.Context(), "SELECT state FROM job").Scan(&state))
		if state != want {
			t.Errorf("the job is %s, want %s", state, want)
		}
		must(t, jobs.New(jobs.Options{DB: db, Log: slog.New(slog.DiscardHandler), Kinds: r.Kinds()}).Once(t.Context()))
	}
	work("waiting")
	work("done")
	stop()
	for table := range contents {
		must(t, chdb.Exec(t.Context(), a.db, "TRUNCATE TABLE "+table))
	}
	stop = begin()
	put(flows[len(flows)-300:]) // flod finds the loss
	stop()
	defer begin()() // it starts again before flo-worker has looked
	if got, _ := a.asked(run); got == want {
		t.Fatal("the loss changed nothing")
	}
	work("waiting")
	if got, cov := a.asked(run); got != want || got != a.count(countedBytes) || cov.Status != apitypes.CoverageStatusComplete {
		t.Errorf("the total is %d, want %d. The answer is %s: %q", got, want, cov.Status, cov.Notes)
	}
	work("done")
}
