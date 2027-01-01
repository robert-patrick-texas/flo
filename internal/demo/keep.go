package demo

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"sync"
	"time"

	"github.com/ClickHouse/ch-go/chpool"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/alerts"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/chstore"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/jobs"
	"github.com/robert-patrick-texas/flo/internal/jobs/chores"
	"github.com/robert-patrick-texas/flo/internal/jobs/rebuild"
	"github.com/robert-patrick-texas/flo/internal/jobs/servercount"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// Every is how often flo-worker calls Tick.
const Every = time.Minute

// Keeper adds the traffic of each minute to the demo while the pages show it, and judges its alert rules. Nothing leaves the server: the
// demo has no way to send an alert.
type Keeper struct {
	config func() *config.Config
	shown  func(context.Context) (bool, error) // whether the pages show the demo
	place  func() (Place, error)
	now    func() time.Time

	mu    sync.Mutex
	world *World // open while the demo is shown
	alert *alerts.Engine
	w     *writer
}

// NewKeeper makes one. shown is Demo of the real settings store.
func NewKeeper(c func() *config.Config, shown func(context.Context) (bool, error)) *Keeper {
	return &Keeper{config: c, shown: shown, now: time.Now, place: func() (Place, error) { return PlaceOf(c(), false) }}
}

// Close ends the connections.
func (k *Keeper) Close() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.leave()
}

func (k *Keeper) leave() {
	if k.w != nil {
		k.w.store.Close()
	}
	if k.world != nil {
		k.world.Close()
	}
	k.w, k.world, k.alert = nil, nil, nil
}

// Tick brings the demo up to the last whole minute. After a time in which nobody showed it, the hours between come first: some seconds
// for a day, and never more days than it began with.
func (k *Keeper) Tick(ctx context.Context) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	on, err := k.shown(ctx)
	if err != nil {
		return err
	}
	if !on {
		k.leave()
		k.yield(ctx)
		return nil
	}
	if err := k.step(ctx); err != nil {
		k.leave() // the next tick begins with new connections, and with what is stored
		return err
	}
	return nil
}

// yield lets a demo that nobody looks at give way as well. Its flows count against the limits of the flow disk, and must go before real ones do.
func (k *Keeper) yield(ctx context.Context) {
	p, err := k.place()
	if err != nil {
		return // there is none
	}
	db, err := chdb.Open(ctx, p.flows())
	if err != nil {
		return
	}
	defer db.Close()
	if n, err := tables(ctx, db, " AND name = '"+mark+"'"); err != nil || n == 0 {
		return
	}
	s := p.store()
	defer s.Close()
	giveWay(ctx, s)
}

// giveWay removes what is too old, and the oldest part while a limit of the flow disk is exceeded.
func giveWay(ctx context.Context, s *chstore.Store) {
	if _, err := s.Tidy(ctx); err != nil {
		slog.Warn("the demo network keeps old flows for now, so real ones can go before them", "error", err)
	}
}

func (k *Keeper) step(ctx context.Context) error {
	if k.world != nil { // sudo flo demo may have made another one since
		s, err := readState(ctx, k.world.DB)
		if err != nil || !s.Begin.Equal(k.world.State.Begin) {
			k.leave()
		}
	}
	p, err := k.place()
	if err != nil {
		return err
	}
	if k.world == nil {
		if k.world, err = Open(ctx, p); err != nil {
			return err
		}
		k.alert = alerts.New(alerts.Options{DB: k.world.DB, Settings: k.world.Store, Zone: k.config().Zone,
			Channels: func(context.Context) (*settings.Channels, error) { return &settings.Channels{}, nil },
			Query:    k.world.Questions(k.config)})
	}
	if err := k.world.Store.Refresh(ctx); err != nil {
		return err
	}
	if err := work(ctx, k.world.DB, k.world.Store, k.world.Flows, p); err != nil {
		return err
	}
	now, state := k.now(), &k.world.State
	if state.stopped() {
		if err := k.renew(p); err != nil {
			return err
		}
		giveWay(ctx, k.w.store) // first, as it can make the space for the rest of the batch
		if err := k.w.run(ctx, state.Next, func(string) {}); err != nil {
			return err
		}
	}
	if k.w == nil || k.w.crew.settings.Version != k.world.Store.Current().Version { // a change of the definitions counts from now on
		if err := k.renew(p); err != nil {
			return err
		}
	}
	k.w.place = p // an admin may have changed the limits
	// After a long pause only as many days come as it began with. Those before them would go at once, and make people wait.
	if first := now.UTC().Truncate(time.Hour).AddDate(0, 0, -state.Days); state.UpTo.Before(first) {
		state.UpTo = first
	}
	giveWay(ctx, k.w.store)
	stored := k.w.run(ctx, now, func(string) {})
	_, err = k.alert.Check(ctx) // also when the disk is full: a rule can still be judged, or says why not
	return errors.Join(stored, err)
}

// renew makes the writer again.
func (k *Keeper) renew(p Place) error {
	if k.w != nil {
		k.w.store.Close()
	}
	s := &k.world.State
	zone, err := time.LoadLocation(s.Zone)
	if err != nil {
		return err
	}
	k.w, err = newWriter(k.world.DB, k.world.Flows, p, s, &story{begin: s.Begin, zone: zone, rate: s.Rate, plan: network})
	return err
}

// work counts the new traffic by server, by host pair and by tunnel, and does the jobs that the changes in the demo have made: flo-worker looks at those of the real network only.
func work(ctx context.Context, db *pgxpool.Pool, store *settings.Store, flows *chpool.Pool, p Place) error {
	open := func(context.Context) (*chpool.Pool, error) { return flows, nil }
	small := chores.New(chores.Options{DB: db, Flows: open, Clock: model.SystemClock{}, Zone: func() *time.Location { return p.Zone }})
	counts := servercount.New(servercount.Options{Flows: open, DB: db, Servers: store, Tunnels: servercount.TunnelsOf(store), Keep: p.keep, Clock: model.SystemClock{}})
	if err := counts.Tick(ctx); err != nil {
		return err
	}
	kinds := map[string]model.JobFunc{
		settings.SearchBackward: small.Kinds()[settings.SearchBackward],
		rebuild.Kind: func(context.Context, []byte, func(float64)) (any, error) {
			return jobs.Result{Summary: "The demo network corrects no stored flows. The change counts for the flows that come after it."}, nil
		},
	}
	maps.Copy(kinds, counts.Kinds())
	return jobs.New(jobs.Options{DB: db, Log: slog.With("network", "demo"), Kinds: kinds}).Once(ctx)
}

// Questions gives the question layer of the demo. Its answers say that they are made up.
func (w *World) Questions(c func() *config.Config) *query.Querier {
	return query.New(query.Options{Pool: w.Flows, Settings: w.Store, Directory: w.Store, Limits: func() query.Limits { return query.LimitsFrom(c()) }, Zone: c().Zone,
		Clock: model.SystemClock{}, Demo: func() bool { return true }})
}
