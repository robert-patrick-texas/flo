// Flo-worker does the work that nobody waits for: imports, rebuilds, names, and what repeats. It alone can open the stored secrets,
// and it alone writes to the flow database beside flod.
package main

import (
	"context"
	"flag"
	"fmt"
	"sync"
	"time"

	"github.com/ClickHouse/ch-go/chpool"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/jobs"
	"github.com/robert-patrick-texas/flo/internal/jobs/rebuild"
	"github.com/robert-patrick-texas/flo/internal/secret"
	"github.com/robert-patrick-texas/flo/internal/service"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

func main() {
	socket := flag.String("control", control.Socket, "socket of flod")
	service.Main("flo-worker", func(ctx context.Context, env *service.Env) error { return work(ctx, env, *socket) })
}

// work runs until ctx ends. A database that is away stops nothing: what needs it waits, and says so once in the log.
func work(ctx context.Context, env *service.Env, socket string) error {
	c := env.Config()
	env.Ready() // it waits for its databases, and nobody waits for it
	flod, stored := control.Dial(socket), &flows{env: env}
	defer stored.close()
	if err := rebuild.Free(ctx, flod, stored.open); err != nil { // the next rebuild tries it again
		env.Log.Info("flod does not say whether a rebuild that was killed still holds its delivery", "error", err)
	}
	db := settingsDatabase(ctx, env)
	if db == nil {
		return nil
	}
	defer db.Close()
	opener, keyless := secret.NewOpener(c.Text("worker.secret_key_file"))
	if keyless != nil {
		env.Log.Warn("flo-worker cannot open the stored secrets, so it asks no other system. flo setup makes the key", "error", keyless)
	}
	store := settings.New(db, settings.Options{Directory: c.Text("settings.directory"), Keep: func() time.Duration { return env.Config().LongestKept() }, Zone: c.Zone()})
	w := &worker{env: env, db: db, store: store, opener: opener, keyless: keyless, collector: flod, flows: stored}
	o, routers, done, err := w.parts(ctx)
	if err != nil {
		return err
	}
	defer done()
	var all sync.WaitGroup
	defer all.Wait()
	all.Go(func() { store.Run(ctx, env.Log) })
	all.Go(func() { routers.Run(ctx) })
	return jobs.New(o).Run(ctx)
}

// settingsDatabase opens the settings database, and tries until it answers. nil: ctx ended before.
func settingsDatabase(ctx context.Context, env *service.Env) *pgxpool.Pool {
	for said := false; ; said = true {
		db, err := settings.Open(ctx, env.Config().Text("postgres.connection"), "flo-worker")
		if err == nil {
			return db
		}
		if !said && ctx.Err() == nil {
			env.Log.Warn("flo-worker waits for the settings database", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(connectAgain):
		}
	}
}

const connectAgain = 5 * time.Second

// flows opens the flow database when something needs it first.
type flows struct {
	env  *service.Env
	mu   sync.Mutex
	pool *chpool.Pool
}

func (f *flows) open(ctx context.Context) (*chpool.Pool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pool != nil {
		return f.pool, nil
	}
	o, err := chdb.OptionsFrom(f.env.Config(), false)
	if err != nil {
		return nil, err
	}
	pool, err := chdb.Open(context.WithoutCancel(ctx), o)
	if err != nil {
		return nil, fmt.Errorf("the flow database: %w", err)
	}
	f.pool = pool
	return pool, nil
}

func (f *flows) close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pool != nil {
		f.pool.Close()
	}
}
