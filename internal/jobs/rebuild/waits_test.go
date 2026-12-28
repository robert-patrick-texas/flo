package rebuild

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/jobs"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// Flows that wait in the spool with the marks of the old role are stored before the rebuild, and not behind it. Here they wait because a
// flo-worker that was killed left its hold.
func TestWhatWaitsInTheSpoolIsRebuiltToo(t *testing.T) {
	t.Parallel()
	run := scenario(t, "case-not-set")
	right := run.Network.Settings
	wrong := clone(t, right)
	ids := without("s03-wan-r01", model.RoleNotSet)(wrong)
	a, b := collected(t, run, wrong), collected(t, scenario(t, "case-not-set"), right)
	b.deliver(0)
	all, first := a.sorted(), *a.waiting[0] // four batches, as after a stop of the flow database
	a.waiting, a.number = nil, 0
	for i := range 4 {
		part := first
		if a.number++; i > 0 {
			part.Health = nil
		}
		part.Number, part.Flows = a.number, all[i*len(all)/4:(i+1)*len(all)/4]
		a.waiting = append(a.waiting, &part)
	}
	f := &flod{world: a, version: right.Version, holding: true, until: time.Now().Add(time.Hour)}
	a.rebuild(a.rebuilder(testdb.Postgres(t), right, f), settings.RoleRebuild{Interfaces: ids, Rebuild: apitypes.Rebuild{Kind: "role", From: run.Scenario.From.Add(-time.Hour), To: run.Scenario.From.Add(2 * time.Hour)}})
	a.deliver(0)
	a.same(b)
}

// A hold that is nearly over after the records gives way to a new one, so that the totals follow them.
func TestTheTotalsTakeAHoldOfTheirOwn(t *testing.T) {
	t.Parallel()
	run := scenario(t, "case-not-set")
	right := run.Network.Settings
	wrong := clone(t, right)
	ids := without("s03-wan-r01", model.RoleNotSet)(wrong)
	a := collected(t, run, wrong)
	a.deliver(0)
	f := &flod{world: a, version: right.Version, short: true}
	a.rebuild(a.rebuilder(testdb.Postgres(t), right, f), settings.RoleRebuild{Interfaces: ids, Rebuild: apitypes.Rebuild{Kind: "role", From: run.Scenario.From.Add(-time.Hour), To: run.Scenario.From.Add(2 * time.Hour)}})
	if f.holds != 2 || f.holding {
		t.Errorf("%d holds", f.holds)
	}
	a.agrees()
}

// metered is a router whose interfaces have the role hosts, and one record for each interface and minute. marks gives the marks of a minute.
func metered(t *testing.T, from time.Time, minutes, ports int, marks func(minute int) []model.Mark) (*world, *model.Settings) {
	t.Helper()
	w := empty(t, model.SystemClock{})
	s := &model.Settings{Format: model.SettingsFormat, Version: 3, Sites: []model.Site{{ID: 101, Code: "S01"}}, Routers: []model.Router{{ID: 301, Name: "r1", Site: 101}}}
	for i := range uint32(ports) {
		s.Interfaces = append(s.Interfaces, model.Interface{ID: 501 + i, Router: 301, Name: fmt.Sprint("LAN", i), Role: model.RoleHosts, Indexes: []model.IndexPeriod{{Index: i + 1}}})
	}
	var rows []string
	for m := range minutes {
		for _, mark := range marks(m) {
			rows = append(rows, fmt.Sprintf("(%d, %d)", m, mark))
		}
	}
	must(t, chdb.Exec(t.Context(), w.db, fmt.Sprintf(`INSERT INTO flow (time, start, end, received, exported, router, src_addr, dst_addr, ip_version, protocol, in_if, out_if, in_role, mark, bytes, packets, src_site, dst_site, src_scope, dst_scope, category, rule, batch, collector, settings)
		SELECT toDateTime(%[1]d + 60 * m), toDateTime64(%[1]d + 60 * m, 3), toDateTime64(%[1]d + 60 * m + 1, 3), toDateTime64(%[1]d + 60 * m + 1, 3), toDateTime64(%[1]d + 60 * m + 1, 3), 301, toIPv6('198.18.0.9'), toIPv6('198.18.1.9'), 4, 6, i + 1, 99, %[2]d, k, 1000, 1, 101, 0, 1, 1, 1, 1, 1, 1, 2
		FROM values('m UInt32, k UInt8', %[3]s) AS a CROSS JOIN (SELECT number AS i FROM numbers(%[4]d)) AS b`, from.Unix(), model.RoleHosts, strings.Join(rows, ", "), ports)))
	must(t, chdb.Exec(t.Context(), w.db, fmt.Sprintf("INSERT INTO router_1m (time, router, site, collector, domain, reporting, records) SELECT toDateTime(%d + 60 * number), 301, 101, 1, 0, 1, 12 FROM numbers(%d)", from.Unix(), minutes)))
	w.number = 1
	return w, s
}

// A whole day in which twelve interfaces meter only what leaves gives a list that is longer than a statement may be.
func TestADayWithoutMetering(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	w, s := metered(t, at, 1440, 12, func(int) []model.Mark { return []model.Mark{model.Extra} })
	w.rebuild(w.rebuilder(testdb.Postgres(t), s, &flod{world: w, version: 3}), settings.RoleRebuild{Interfaces: []int64{501}, Rebuild: apitypes.Rebuild{Kind: "role", From: at, To: at.Add(day)}})
	if n := w.count("SELECT count() AS n FROM router_1m FINAL WHERE unmetered"); n != 1440 {
		t.Errorf("%d of 1440 minutes are known as not metered", n)
	}
}

// Two quiet minutes before now are no sign that the router does not meter what arrives: flod waits for ten.
func TestTheLastMinutesAreMetered(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC().Truncate(time.Minute)
	w, s := metered(t, now.Add(-30*time.Minute), 30, 1, func(m int) []model.Mark {
		if m >= 28 {
			return []model.Mark{model.Extra}
		}
		return []model.Mark{model.Counted, model.Extra}
	})
	w.rebuild(w.rebuilder(testdb.Postgres(t), s, &flod{world: w, version: 3}), settings.RoleRebuild{Interfaces: []int64{501}, Rebuild: apitypes.Rebuild{Kind: "role", From: now.Add(-20 * time.Minute), To: now.Add(10 * time.Second)}})
	if n := w.count("SELECT count() AS n FROM router_1m FINAL WHERE unmetered"); n != 0 {
		t.Errorf("%d minutes count as not metered", n)
	}
	// The router is new in its first minute, so nobody expects it there.
	if got := w.text(fmt.Sprintf("SELECT toString(min(share)) AS n FROM coverage_1m FINAL WHERE direction = 2 AND site = 101 AND time > %d", now.Add(-30*time.Minute).Unix())); got != "1" {
		t.Errorf("the coverage is %s", got)
	}
}

const wholeHour = `{"kind":"role","from":"2026-12-14T10:00:00Z","to":"2026-12-14T11:00:00Z"}`

// ends runs the only job until it waits for a later time, or ends.
func ends(t *testing.T, db *pgxpool.Pool, r *Rebuilder) (state, text string, attempts int) {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		_ = jobs.New(jobs.Options{DB: db, Log: slog.New(slog.DiscardHandler), Kinds: r.Kinds(), Poll: 10 * time.Millisecond}).Run(ctx)
		close(done)
	}()
	defer func() { stop(); <-done }()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		var later bool
		must(t, db.QueryRow(t.Context(), "SELECT state, coalesce(error, ''), attempts, run_at > now() FROM job").Scan(&state, &text, &attempts, &later))
		if state == "done" || state == "failed" || state == "waiting" && later {
			return state, text, attempts
		}
	}
	t.Fatalf("the job is still %s", state)
	return "", "", 0
}

// What is away for a while costs no attempt: the flow database, a flod that cannot hold its delivery now, and space on a full disk.
func TestARebuildOutlivesWhatIsAway(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	w, s := metered(t, at, 5, 1, func(int) []model.Mark { return []model.Mark{model.Counted} })
	db := testdb.Postgres(t)
	f := &flod{world: w, version: 3}
	r := w.rebuilder(db, s, f)
	_, err := db.Exec(t.Context(), `INSERT INTO job (kind, input, attempts) VALUES ('rebuild', $1, 2)`, wholeHour)
	must(t, err)
	away := true
	r.o.Flows = func(context.Context) (*chpool.Pool, error) {
		if away {
			return nil, errors.New("connection refused")
		}
		return w.db, nil
	}
	again := func(says string) {
		t.Helper()
		if state, text, attempts := ends(t, db, r); state != "waiting" || attempts != 2 || !strings.Contains(text, says) {
			t.Errorf("%s after %d attempts: %s", state, attempts, text)
		}
		_, err := db.Exec(t.Context(), "UPDATE job SET run_at = now()")
		must(t, err)
	}
	again("connection refused")
	away, f.refuses = false, true
	again("does not take flows")
	again("does not take flows")
	f.refuses, r.o.copies = false, 1<<40
	again("of free space to correct this day")
	r.o.copies = usualCopies
	if state, text, _ := ends(t, db, r); state != "done" {
		t.Errorf("%s: %s", state, text)
	}
}

// Whoever adds the job of a new role cannot know when flod has it. The rebuild goes up to then, and a period that a person gave stays.
func TestARebuildGoesUpToTheChange(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC().Truncate(time.Minute)
	for _, x := range []struct {
		to      time.Duration // from when the job was made
		changed uint64
	}{{10 * time.Second, 30}, {-time.Second, 10}} {
		w, s := metered(t, now.Add(-30*time.Minute), 30, 1, func(int) []model.Mark { return []model.Mark{model.Counted} })
		s.Interfaces[0].Role = model.RoleWAN
		db := testdb.Postgres(t)
		made := now.Add(-20 * time.Minute)
		raw, err := json.Marshal(settings.RoleRebuild{Interfaces: []int64{501}, Rebuild: apitypes.Rebuild{Kind: "role", From: now.Add(-time.Hour), To: made.Add(x.to)}})
		must(t, err)
		_, err = db.Exec(t.Context(), "INSERT INTO job (kind, input, created_at) VALUES ('rebuild', $1, $2)", raw, made)
		must(t, err)
		if state, text, _ := ends(t, db, w.rebuilder(db, s, &flod{world: w, version: 3})); state != "done" {
			t.Fatalf("%s: %s", state, text)
		}
		if n := w.records(fmt.Sprintf("in_role = %d", model.RoleWAN)); n != x.changed {
			t.Errorf("a period to %s after the job was made: %d records have the new role, want %d", x.to, n, x.changed)
		}
	}
}
