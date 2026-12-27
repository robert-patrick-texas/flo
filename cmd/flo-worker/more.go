package main

import (
	"context"
	"net/http"
	"sync"

	"github.com/robert-patrick-texas/flo/internal/alerts"
	"github.com/robert-patrick-texas/flo/internal/connect"
	"github.com/robert-patrick-texas/flo/internal/discover"
	"github.com/robert-patrick-texas/flo/internal/imports"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/update"
)

// connectors gives the readers of the other systems, by the kind of the source. hirdir and vakr are in package imports.
func (w *worker) connectors() map[string]func(imports.Source) (model.Importer, error) {
	out := map[string]func(imports.Source) (model.Importer, error){}
	for _, kind := range connect.Kinds {
		out[kind] = func(s imports.Source) (model.Importer, error) {
			web, err := update.Client(w.env.Config())
			if err != nil {
				return nil, err
			}
			return connect.New(connect.Source{Kind: s.Kind, Name: s.Name, Address: s.Address, User: s.User, Secret: s.Secret, Options: s.Options}, web)
		}
	}
	return out
}

// alerting judges the rules each minute.
type alerting struct {
	w      *worker
	mu     sync.Mutex
	engine *alerts.Engine // since the flow database answered once
}

// options are those of an engine. The webhook leaves the server as everything else does: with the proxy and the certificate.
func (a *alerting) options() alerts.Options {
	c := a.w.env.Config
	web, err := update.Client(c())
	if err != nil {
		a.w.env.Log.Error("alerts go out without the proxy and the certificate of the options network.*", "error", err)
		web = http.DefaultClient
	}
	return alerts.Options{DB: a.w.db, Settings: a.w.store, Channels: a.w.store.Channels, Opener: a.w.opener, HTTP: web, Address: c().Text("api.address"), Zone: c().Zone}
}

func (a *alerting) check(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.engine == nil {
		flows, err := a.w.flows.open(ctx)
		if err != nil {
			return err
		}
		o, c := a.options(), a.w.env.Config
		o.Flows = flows
		o.Query = query.New(query.Options{Pool: flows, Settings: a.w.store, Directory: a.w.store, Limits: func() query.Limits { return query.LimitsFrom(c()) }, Zone: c().Zone})
		a.engine = alerts.New(o)
	}
	if err := a.w.store.Refresh(ctx); err != nil {
		return err
	}
	_, err := a.engine.Check(ctx)
	return err
}

// discovery asks the routers for their interfaces and counters.
func (w *worker) discovery(counters model.CounterSink) *discover.Service {
	return discover.New(discover.Options{DB: w.db, Settings: w.store, Opener: w.opener, Events: discover.FlowEvents(w.flows.open), Counters: counters, Config: w.env.Config, Log: w.env.Log})
}
