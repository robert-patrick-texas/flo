// Package demo makes a whole network that nobody has: 40 field sites, 4 data centers and 2 clouds, with ten days of traffic that
// goes on from then on. People try every page with it before a router sends, and it tells them how flo looks at work.
//
// It has two databases of its own, one for settings and one for flows, both with the name flo_demo. The real ones are never
// touched, and real flows are stored all the time. While an admin shows the demo, flo-api answers from the two (package api,
// welcome_demo.go), every page says so, and flo-worker adds the traffic of each minute (Keep).
//
// The traffic comes from package flogen, hour by hour (story.go), and goes into the flow database as the flows of flod do
// (package chstore). So every total on a page is the total of what flogen sent.
package demo

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/ClickHouse/ch-go/chpool"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/chstore"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// Database is the name of the settings database of the demo. That of the flow database is the option clickhouse.demo_database.
const Database = "flo_demo"

// Place says where the demo lives.
type Place struct {
	Postgres string       // connection to its settings database
	Flows    chdb.Options // of the user who writes. The user who reads has another one
	Folder   string       // where its settings are published. No collector reads them
	Zone     *time.Location
	// Limits has those of the flow disk, as flod has them, and Beside: the flow database of the real network. Where flod would remove real data
	// soon, the demo writes nothing more.
	Limits chstore.Keep
}

// apart is how many percent the demo stays away from each limit, so that its own days go before real ones do.
const apart = 2

// keep is how long the demo keeps its flows and its summaries, and how much space they may take. It needs no more days than it begins with. Whoever
// turns Host pairs off has none here either.
func (p Place) keep() chstore.Keep {
	k := p.Limits
	k.Flows, k.Minutes, k.Hours, k.RangeHours, k.Health, k.Pairs, k.Apart = Days+1, Days+1, 60, 60, 60, min(k.Pairs, 60), apart
	return k
}

// flows reaches the flow database of a demo that is filled. Only flo demo makes that database. When flo demo remove took it away a moment ago, it must
// not come back: flo demo refuses one that it did not make.
func (p Place) flows() chdb.Options {
	o := p.Flows
	o.There = true
	return o
}

// store writes to the flow database, and removes what is too old or too much, by the limits that p has at that time. It brings the tables of an
// older demo to the form of this version: no flod does.
func (p *Place) store() *chstore.Store {
	return chstore.New(chstore.Options{Options: p.flows(), Name: "demo", Keep: func() chstore.Keep { return p.keep() }, Clock: model.SystemClock{}})
}

// PlaceOf reads the options. An error is a Problem, which says what is wrong with them: such as one database for the demo
// and for the real network. read takes the user of the flow database who may only read.
func PlaceOf(c *config.Config, read bool) (Place, error) {
	o, err := chdb.OptionsFrom(c, read)
	if err != nil {
		return Place{}, apitypes.NotPossible("The demo network cannot be opened: "+err.Error()+".", "On the server, run: sudo flo doctor")
	}
	real := o.Database
	if real == c.Text("clickhouse.demo_database") {
		return Place{}, apitypes.NotPossible("clickhouse.database and clickhouse.demo_database are both "+o.Database+".", "Give the demo a flow database of its own: sudo flo config edit")
	}
	o.Database = c.Text("clickhouse.demo_database")
	db, err := ownDatabase(c.Text("postgres.connection"))
	if err != nil {
		return Place{}, err
	}
	limits := chstore.KeepFrom(c)
	limits.Beside = real
	return Place{Postgres: db, Flows: o, Folder: filepath.Join(c.Text("settings.directory"), "demo"), Zone: c.Zone(), Limits: limits}, nil
}

// ownDatabase gives the connection to the settings database of the demo, on the server of the real one. pgx reads both strings here as it
// does when it connects. So no form of the option leads the demo to the real settings.
func ownDatabase(real string) (string, error) {
	c, err := pgx.ParseConfig(real)
	if err != nil {
		return "", apitypes.NotPossible("postgres.connection cannot be read.", "Correct it with sudo flo config edit.")
	}
	if cmp.Or(c.Database, c.User) == Database { // without a name, PostgreSQL takes that of the user
		return "", apitypes.NotPossible("postgres.connection names the database "+Database+", and flo demo makes that one new each time.", "Keep your own settings in a database with another name.")
	}
	own := settings.InDatabase(real, Database)
	if c, err = pgx.ParseConfig(own); err != nil || c.Database != Database {
		return "", apitypes.NotPossible("postgres.connection has a form that flo demo cannot give another database.", "Write it in the form host=/var/run/postgresql dbname=flo")
	}
	return own, nil
}

// State is what the demo knows of itself. It stands in the table setting of its own database.
type State struct {
	Version string    `json:"version"` // of flo, when it was filled. Another version has other tables: fill it again
	Zone    string    `json:"zone"`    // people work by its clock
	Rate    int       `json:"rate"`    // records a second in the busiest time
	Days    int       `json:"days"`    // how many it began with. After a long pause it goes on with as many
	Begin   time.Time `json:"begin"`
	UpTo    time.Time `json:"up_to"` // the flows that arrived before it are stored
	Batch   uint64    `json:"batch"` // the number of the last batch
	Next    time.Time `json:"next"`  // a batch up to here may be stored in part. Zero: none
	Full    bool      `json:"full"`  // the first days are there
	Stuck   bool      `json:"stuck"` // the disk is too full for new traffic

	Routers map[uint32]uint32 `json:"routers"` // from the number of package flogen to the one here. People may rename a router
	Names   map[uint32]string `json:"names"`   // of package flogen, by the number here
}

// stopped says that a batch may be stored in part.
func (s *State) stopped() bool { return !s.Next.IsZero() }

const stateName = "demo-state"

// Missing is the answer of the API when nobody has filled the demo, or another version of flo did.
func Missing(why string) error {
	return apitypes.NotPossible(why, "On the server, run: sudo flo demo")
}

// World is the open demo.
type World struct {
	State State
	DB    *pgxpool.Pool
	Store *settings.Store
	Flows *chpool.Pool
	stuck atomic.Bool // State.Stuck when Know read it last
}

// Faults says why the demo stands still.
func (w *World) Faults() []string {
	if w.stuck.Load() {
		return []string{"The demo network gets no new traffic: the disk of the flow database has too little space for it."}
	}
	return nil
}

// Open connects to a demo that is filled. Else the error is a Problem that says what to do.
func Open(ctx context.Context, p Place) (*World, error) {
	db, err := settings.Open(ctx, p.Postgres, "flo demo")
	if noDatabase(err) {
		return nil, Missing("There is no demo network yet.")
	}
	if err != nil {
		return nil, err
	}
	w := &World{DB: db, Store: settings.New(db, settings.Options{Directory: p.Folder, Zone: p.Zone})}
	if err := w.open(ctx, p); err != nil {
		w.Close()
		return nil, err
	}
	return w, nil
}

func (w *World) open(ctx context.Context, p Place) (err error) {
	if w.State, err = readState(ctx, w.DB); err != nil {
		return err
	}
	switch {
	case !w.State.Full:
		return Missing("The demo network is not filled.")
	case w.State.Version != flo.Version():
		return Missing("Another version of flo filled the demo network (" + w.State.Version + ").")
	}
	if err := w.Store.Refresh(ctx); err != nil {
		return err
	}
	w.Flows, err = chdb.Open(ctx, p.flows())
	return err
}

// Know copies the people of the real settings database, so that the demo can say who changed something. Their passwords stay where they are.
// It fails when somebody has made another demo since Open, and learns whether this one gets new traffic.
func (w *World) Know(ctx context.Context, real *pgxpool.Pool) error {
	s, err := readState(ctx, w.DB)
	if err != nil {
		return err
	}
	if !s.Full || !s.Begin.Equal(w.State.Begin) {
		return errors.New("another demo network was made")
	}
	w.stuck.Store(s.Stuck)
	rows, err := real.Query(ctx, "SELECT jsonb_agg(jsonb_build_object('id', id, 'sign_in', sign_in, 'name', name, 'role', role, 'deleted_at', deleted_at)) FROM account")
	if err != nil {
		return err
	}
	people, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[[]byte])
	if err != nil || people == nil {
		return err
	}
	return pgx.BeginFunc(ctx, w.DB, func(tx pgx.Tx) error {
		// PostgreSQL compares the names at each row, and a name can go from one person to another. So those that change are free first.
		if _, err := tx.Exec(ctx, `UPDATE account a SET sign_in = 'moving-' || a.id FROM jsonb_to_recordset($1) AS q (id bigint, sign_in text) WHERE q.id = a.id AND q.sign_in <> a.sign_in`, people); err != nil {
			return err
		}
		// Those who are gone first: a new person may have the name of one.
		_, err := tx.Exec(ctx, `INSERT INTO account (id, sign_in, name, role, password_hash, deleted_at) OVERRIDING SYSTEM VALUE
			SELECT id, sign_in, name, role, $2, deleted_at FROM jsonb_to_recordset($1) AS q (id bigint, sign_in text, name text, role text, deleted_at timestamptz) ORDER BY deleted_at NULLS LAST, id
			ON CONFLICT (id) DO UPDATE SET sign_in = EXCLUDED.sign_in, name = EXCLUDED.name, role = EXCLUDED.role, deleted_at = EXCLUDED.deleted_at
			WHERE (account.sign_in, account.name, account.role, account.deleted_at) IS DISTINCT FROM (EXCLUDED.sign_in, EXCLUDED.name, EXCLUDED.role, EXCLUDED.deleted_at)`, people, settings.NoPassword)
		return err
	})
}

// Close ends the connections.
func (w *World) Close() {
	w.DB.Close()
	if w.Flows != nil {
		w.Flows.Close()
	}
}

func noDatabase(err error) bool {
	p, ok := errors.AsType[*pgconn.PgError](err)
	return ok && p.Code == "3D000" // invalid_catalog_name
}

func readState(ctx context.Context, db *pgxpool.Pool) (s State, err error) {
	var raw []byte
	err = db.QueryRow(ctx, "SELECT value FROM setting WHERE name = $1", stateName).Scan(&raw)
	p, _ := errors.AsType[*pgconn.PgError](err)
	if errors.Is(err, pgx.ErrNoRows) || p != nil && p.Code == "42P01" { // undefined_table
		return s, nil
	}
	if err != nil {
		return s, err
	}
	return s, json.Unmarshal(raw, &s)
}

func (s *State) write(ctx context.Context, db *pgxpool.Pool) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, "INSERT INTO setting (name, value) VALUES ($1, $2) ON CONFLICT (name) DO UPDATE SET value = EXCLUDED.value, updated_at = now()", stateName, raw)
	return err
}
