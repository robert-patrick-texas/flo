package main

import (
	"context"
	"maps"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/alerts"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/chstore"
	"github.com/robert-patrick-texas/flo/internal/connect"
	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/demo"
	"github.com/robert-patrick-texas/flo/internal/discover"
	"github.com/robert-patrick-texas/flo/internal/imports"
	"github.com/robert-patrick-texas/flo/internal/jobs"
	"github.com/robert-patrick-texas/flo/internal/jobs/chores"
	"github.com/robert-patrick-texas/flo/internal/jobs/rebuild"
	"github.com/robert-patrick-texas/flo/internal/jobs/servercount"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/secret"
	"github.com/robert-patrick-texas/flo/internal/service"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// worker has what the parts share.
type worker struct {
	env       *service.Env
	db        *pgxpool.Pool
	store     *settings.Store
	opener    *secret.Opener
	keyless   error // why there is no opener
	collector control.Collector
	flows     *flows
}

const day = 24 * time.Hour

// parts joins the packages that do the work. Each one gives its kinds of jobs. A new one goes into this list, and nowhere else. done ends
// what they opened.
func (w *worker) parts(ctx context.Context) (o jobs.Options, routers *discover.Service, done func(), err error) {
	c := w.env.Config
	clock := model.SystemClock{}
	where, err := chdb.OptionsFrom(c(), false)
	if err != nil {
		w.env.Log.Error("the flow database will refuse flo-worker", "error", err)
	}
	toRead := where
	toRead.Read = true // the first question connects, so a flow database that is away holds back no message about an alert
	stored, err := chdb.Open(ctx, toRead)
	if err != nil {
		return o, nil, nil, err
	}
	keep := func() chstore.Keep { return chstore.KeepFrom(c()) }
	counters := chstore.New(chstore.Options{Options: where, Name: "counters", Keep: keep, Clock: clock, WithoutTables: true})

	files := imports.New(imports.Options{DB: w.db, Store: w.store, Folder: c().Text("settings.directory"), Stop: func() int { return c().Int("worker.stop_percent") },
		Opener: w.opener, OpenErr: w.keyless, CAFile: c().Text("network.ca_file"), Files: connect.Files, Sources: w.connectors(), Flows: w.flows.open})
	counts := servercount.New(servercount.Options{Flows: w.flows.open, DB: w.db, Servers: w.store, Tunnels: servercount.TunnelsOf(w.store), Keep: keep, Collector: w.collector, Clock: clock})
	flows := rebuild.New(rebuild.Options{Flows: w.flows.open, DB: w.db, Store: w.store, Folder: c().Text("settings.directory"), Collector: w.collector,
		Counts: counts.Again, Search: query.New(query.Options{Settings: w.store, Directory: w.store})}) // it reads a search text, and asks no question
	small := chores.New(chores.Options{DB: w.db, Flows: w.flows.open, Store: w.store, Imports: files, Clock: clock, Zone: func() *time.Location { return c().Zone() },
		ByName: func() bool { return c().Bool("worker.reverse_dns") }, Servers: func() []string { return c().List("worker.dns_servers") }, Kept: func() time.Duration { return c().Duration("worker.names_kept") }})
	old := &jobs.Clean{DB: w.db, Audit: func() time.Duration { return time.Duration(c().Int("retention.audit_days")) * day }}

	rules, made := w.engine(stored), demo.NewKeeper(c, w.store.Demo)
	routers = w.discovery(counters)

	kinds := map[string]model.JobFunc{}
	for _, part := range []map[string]model.JobFunc{files.Kinds(), flows.Kinds(), small.Kinds(), old.Kinds(), rules.Kinds(), routers.Kinds(), counts.Kinds(), jobs.Remover(counters.Remove).Kinds(w.db)} {
		maps.Copy(kinds, part)
	}
	limits := map[string]time.Duration{rebuild.Kind: rebuild.Longest}
	for kind := range counts.Kinds() {
		limits[kind] = servercount.Longest
	}
	return jobs.Options{DB: w.db, Log: w.env.Log, Kinds: kinds,
		Limits:  limits,
		Repeats: append(small.Repeats(), jobs.Repeat{Kind: jobs.CleanJob, Every: func() time.Duration { return day }}),
		Ticks: append(small.Ticks(),
			jobs.Tick{Name: "corrections that the flow database lost", Every: time.Minute, Do: flows.Again},
			jobs.Tick{Name: "the traffic of the servers, Host pairs and the tunnels", Every: servercount.Every, Do: counts.Tick},
			jobs.Tick{Name: "the published settings", Every: time.Minute, Do: w.finish},
			jobs.Tick{Name: "ranges that expire", Every: time.Hour, Do: func(ctx context.Context) error { _, err := w.store.Republish(ctx); return err }},
			jobs.Tick{Name: "files and sources to import", Every: imports.BeginEvery, Do: files.Begin},
			jobs.Tick{Name: "the alert rules", Every: alerts.Every, Do: func(ctx context.Context) error { return w.judge(ctx, rules) }},
			jobs.Tick{Name: "the traffic of the demo network", Every: demo.Every, Do: made.Tick},
			jobs.Tick{Name: "counters from vakr", Every: imports.CounterStep, Do: files.Counters(counters, clock)},
		)}, routers, func() { counters.Close(); made.Close(); stored.Close() }, nil
}

// finish makes the published file and the newest version agree, and says what was wrong.
func (w *worker) finish(ctx context.Context) error {
	did, err := w.store.Finish(ctx)
	if did != "" {
		w.env.Log.Warn(did)
	}
	return err
}
