package demo

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/ClickHouse/ch-go/chpool"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo"
	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/chstore"
	"github.com/robert-patrick-texas/flo/internal/enrich"
	"github.com/robert-patrick-texas/flo/internal/migrate"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/spool"
)

// Days is how much the demo begins with.
const Days = 10

// How is the size of a demo. Only a test gives another one than Usual.
type How struct {
	Days   int
	Rate   int // records a second in the busiest time
	Now    func() time.Time
	Report func(string) // takes a line for the person who waits
}

// Usual is the demo that people see.
func Usual(report func(string)) How {
	return How{Days: Days, Rate: busiest, Now: time.Now, Report: report}
}

// needs is the space that Fill takes on the flow disk, in bytes. A third of it stays: the flow database removes the parts that it has
// joined some minutes later.
const needs = 3 << 30

// Fill makes the demo in an empty settings database. What an earlier demo left in the flow database goes, and so does what is there of
// this one when Fill cannot end it: a full disk would stop the real flows.
func Fill(ctx context.Context, p Place, h How) error {
	if err := folder(p.Folder); err != nil {
		return err
	}
	db, err := settings.Open(ctx, p.Postgres, "flo demo")
	if err != nil {
		return err
	}
	defer db.Close()
	var full bool // whoever made its tables: only an empty database becomes a demo
	if err := db.QueryRow(ctx, "SELECT EXISTS (SELECT FROM pg_tables WHERE schemaname NOT IN ('pg_catalog', 'information_schema'))").Scan(&full); err != nil {
		return err
	}
	if full {
		return errors.New("the settings database of the demo is not empty, so nothing was changed: run sudo flo demo, which makes it new")
	}
	if err := db.AcquireFunc(ctx, func(conn *pgxpool.Conn) error {
		_, err := migrate.Postgres(ctx, conn.Conn(), contract.Postgres)
		return err
	}); err != nil {
		return err
	}
	flows, err := tablesOf(ctx, p)
	if err != nil {
		return err
	}
	defer flows.Close()
	if err := fill(ctx, p, h, db, flows); err != nil {
		ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer stop()
		return errors.Join(err, Clear(ctx, p))
	}
	return nil
}

func fill(ctx context.Context, p Place, h How, db *pgxpool.Pool, flows *chpool.Pool) error {
	if err := room(ctx, flows, p.Fullest, needs); err != nil {
		return err
	}
	store := settings.New(db, settings.Options{Directory: p.Folder, Zone: p.Zone})
	now := h.Now().UTC()
	begin := now.Truncate(time.Hour).AddDate(0, 0, -h.Days)
	s := &story{begin: begin, zone: p.Zone, rate: h.Rate, plan: network}
	h.Report("makes the made-up network: sites, routers, address ranges and definitions")
	planned, err := define(ctx, db, store, p.Folder, s)
	if err != nil {
		return err
	}
	state := &State{Version: flo.Version(), Zone: p.Zone.String(), Rate: h.Rate, Days: h.Days, Begin: begin, UpTo: begin, Routers: map[uint32]uint32{}, Names: map[uint32]string{}}
	for _, there := range store.Current().Routers {
		for _, r := range planned.Routers {
			if r.Name == there.Name {
				state.Routers[r.ID], state.Names[there.ID] = there.ID, r.Name
			}
		}
	}
	w, err := newWriter(db, flows, p, state, s)
	if err != nil {
		return err
	}
	defer w.store.Close()
	if err := w.run(ctx, now, h.Report); err != nil {
		return err
	}
	if err := work(ctx, db, flows, p.Zone); err != nil {
		return err
	}
	if err := store.SetDemo(ctx, audit.System, true); err != nil { // the pages read it here too
		return err
	}
	state.Full = true
	return state.write(ctx, db)
}

// folder makes the folder of the published settings. flo-api and flo-worker both write there: the folder around it gives it their group.
func folder(path string) error {
	err := os.MkdirAll(path, 0o770)
	if err == nil {
		err = os.Chmod(path, 0o770|fs.ModeSetgid) // whatever the umask says
	}
	if err != nil {
		return fmt.Errorf("the folder of the demo cannot be made: %w", err)
	}
	return nil
}

// mark is a table that only a flow database of the demo has.
const mark = "demo_mark"

// Clear removes the flows of a demo, and its published settings. The settings database goes with the rights of its owner: see
// internal/cli/demo.go.
func Clear(ctx context.Context, p Place) error {
	pool, err := chdb.Open(ctx, p.Flows)
	if err != nil {
		return err
	}
	defer pool.Close()
	all, err := tables(ctx, pool, "")
	if err != nil {
		return err
	}
	ours, err := tables(ctx, pool, " AND name = '"+mark+"'")
	if err != nil {
		return err
	}
	if all > 0 && ours == 0 {
		return fmt.Errorf("the flow database %s holds something that flo demo did not write, so nothing was changed: name another one in clickhouse.demo_database", p.Flows.Database)
	}
	if err := chdb.Exec(ctx, pool, "DROP DATABASE "+p.Flows.Database+" SYNC"); err != nil {
		return err
	}
	files, err := filepath.Glob(filepath.Join(p.Folder, "*"))
	for _, f := range files {
		err = errors.Join(err, os.Remove(f))
	}
	return err
}

func tables(ctx context.Context, pool *chpool.Pool, where string) (uint64, error) {
	return chdb.Number(ctx, pool, "SELECT count() AS n FROM system.tables WHERE database = currentDatabase()"+where)
}

// tablesOf makes the flow database of a new demo, and opens it.
func tablesOf(ctx context.Context, p Place) (*chpool.Pool, error) {
	if err := Clear(ctx, p); err != nil {
		return nil, err
	}
	pool, err := chdb.Open(ctx, p.Flows)
	if err != nil {
		return nil, err
	}
	if err = chdb.Exec(ctx, pool, "CREATE TABLE "+mark+" (at DateTime) ENGINE = MergeTree ORDER BY at"); err == nil {
		_, err = migrate.ClickHouse(ctx, pool, contract.ClickHouse)
	}
	if err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}

// Room says in an error that the flow disk is too full for new traffic of the demo.
func Room(ctx context.Context, p Place) error {
	flows, err := chdb.Open(ctx, p.Flows)
	if err != nil {
		return err
	}
	defer flows.Close()
	return room(ctx, flows, p.Fullest, 0)
}

// room refuses when some more bytes would make the flow disk fuller than a percentage.
func room(ctx context.Context, flows *chpool.Pool, fullest int, more uint64) error {
	is, err := chdb.Number(ctx, flows, fmt.Sprintf("SELECT toUInt64(free_space >= intDiv(total_space, 100) * %d + %d) AS n FROM system.disks WHERE name = 'default'", 100-fullest, more))
	if err != nil || is == 1 {
		return err
	}
	return apitypes.NotPossible("The disk of the flow database has too little space for the demo network.", fmt.Sprintf("flo demo needs %d GB there, and stops when the disk is %d%% full: "+
		"soon after, flo would remove real flow records early (retention.disk_percent). Make space on that disk. If a demo is there, sudo flo demo remove takes it away.", needs>>30, fullest))
}

// writer stores the hours of the story, one batch after the other, as flod does.
type writer struct {
	db    *pgxpool.Pool
	flows *chpool.Pool
	full  int // Place.Fullest
	state *State
	story *story
	crew  *crew
	store *chstore.Store
	lists []uint32 // the provider lists
}

// begunFile holds the settings that the writer began with, beside the newest ones. A batch that was stopped ends with them, as a batch in
// the spool of flod does: with others its records would differ from those that are stored, and a summary from the records.
const begunFile = "begun.json"

// newWriter makes one with the newest settings, or with those of the batch that was stopped.
func newWriter(db *pgxpool.Pool, flows *chpool.Pool, p Place, state *State, s *story) (*writer, error) {
	begun, file := filepath.Join(p.Folder, begunFile), model.SettingsFile
	if state.stopped() {
		file = begunFile
	}
	now, err := model.ReadSettings(filepath.Join(p.Folder, file))
	if err != nil {
		return nil, err
	}
	if !state.stopped() {
		if err := model.WriteSettings(begun, now); err != nil {
			return nil, err
		}
	}
	e, err := enrich.New(now, slog.New(slog.DiscardHandler))
	if err != nil {
		return nil, err
	}
	keep := keep
	keep.DiskPercent = p.Fullest
	w := &writer{db: db, flows: flows, full: p.Fullest, state: state, story: s, crew: newCrew(now, e, state.Routers, state.Names),
		store: chstore.New(chstore.Options{Options: p.Flows, Name: "demo", Keep: func() chstore.Keep { return keep }, Clock: model.SystemClock{}, WithoutTables: true})}
	for _, x := range now.Providers {
		w.lists = append(w.lists, x.Number)
	}
	return w, nil
}

// played is an hour that is made in the background.
type played struct {
	from time.Time
	hour *hour
	err  error
	done chan struct{}
}

func (w *writer) begin(ctx context.Context, from time.Time) *played {
	x := &played{from: from, done: make(chan struct{})}
	go func() {
		defer close(x.done)
		x.hour, x.err = w.story.play(ctx, w.crew, from)
	}()
	return x
}

// run stores all that arrives before a time. Each batch ends with an hour of the clock, or at that time. Hours are made side by
// side, and stored in their order.
func (w *writer) run(ctx context.Context, to time.Time, report func(string)) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop() // of the hours that nobody takes any more
	to = to.UTC().Truncate(time.Minute)
	if w.state.stopped() { // an earlier run was stopped in the middle of a batch. It must end as it began
		to = model.Later(to, w.state.Next)
	}
	ahead := max(1, runtime.GOMAXPROCS(0)/4)
	var hours []*played
	first := w.state.UpTo.Truncate(time.Hour)
	if first.After(w.state.Begin) {
		first = first.Add(-time.Hour) // its last records arrive in the next one
	}
	for next := first; w.state.UpTo.Before(to); {
		end := w.state.UpTo.Truncate(time.Hour).Add(time.Hour)
		if end.After(to) {
			end = to
		}
		if w.state.stopped() {
			end = w.state.Next
		}
		for ; next.Before(to) && len(hours) < ahead+2; next = next.Add(time.Hour) {
			hours = append(hours, w.begin(ctx, next))
		}
		if err := room(ctx, w.flows, w.full, 0); err != nil {
			if _, w.state.Stuck = errors.AsType[apitypes.Problem](err); w.state.Stuck { // the pages say why nothing comes
				err = errors.Join(err, w.state.write(ctx, w.db))
			}
			return err
		}
		w.state.Stuck = false
		var parts []*hour
		for _, x := range hours {
			if !x.from.Before(end) {
				break
			}
			<-x.done
			if x.err != nil {
				return x.err
			}
			parts = append(parts, x.hour)
		}
		if err := w.batch(ctx, parts, end); err != nil {
			return err
		}
		for len(hours) > 0 && !hours[0].from.Add(2*time.Hour).After(end) { // nothing of it comes any more
			hours = hours[1:]
		}
		if at := end.In(w.story.zone); at.Hour() == 0 && at.Minute() == 0 {
			report("the traffic is there up to " + at.Format("Monday, January 2"))
		}
	}
	return nil
}

// batch stores what arrives up to a time. The state says first what is about to be stored, so a batch that was stopped is stored again
// with the same content, and package chstore leaves out what is there.
func (w *writer) batch(ctx context.Context, parts []*hour, end time.Time) error {
	s, again := w.state, w.state.stopped()
	from, to := s.UpTo.UnixMilli(), end.UnixMilli()
	b := &spool.Batch{Number: s.Batch + 1, Collector: 1, Lists: w.lists}
	var missed []model.Flow
	for _, h := range parts {
		b.Flows = append(b.Flows, h.between(from, to)...)
		missed = append(missed, h.missed...)
	}
	b.Health = w.story.health(w.crew, b.Flows, missed, from, to)
	if len(b.Health) > 0 && (end.Minute() == 0 || s.Batch == 0) {
		b.Health[0].States = w.crew.states(s.Begin, end)
	}
	s.Next = end
	if err := s.write(ctx, w.db); err != nil {
		return err
	}
	if again {
		if err := w.store.Begin(ctx, b.Collector); err != nil {
			return err
		}
	}
	if err := w.store.Prepare(b)(ctx, again); err != nil {
		return err
	}
	if err := w.store.PutCounters(ctx, w.counters(parts, from, to)); err != nil {
		return err
	}
	s.UpTo, s.Batch, s.Next = end, b.Number, time.Time{}
	return s.write(ctx, w.db)
}

// keep is how long the demo keeps its flows and its summaries. It needs no more than it begins with.
var keep = chstore.Keep{Flows: Days + 1, Minutes: Days + 1, Hours: 60, RangeHours: 60, Health: 60}
