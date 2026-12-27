package main

import (
	"context"
	"net/http"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/alerts"
	"github.com/robert-patrick-texas/flo/internal/connect"
	"github.com/robert-patrick-texas/flo/internal/discover"
	"github.com/robert-patrick-texas/flo/internal/imports"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/network"
	"github.com/robert-patrick-texas/flo/internal/query"
)

// connectors gives the readers of the other systems, by the kind of the source. hirdir and vakr are in package imports.
func (w *worker) connectors() map[string]func(imports.Source) (model.Importer, error) {
	out := map[string]func(imports.Source) (model.Importer, error){}
	for _, kind := range connect.Kinds {
		out[kind] = func(s imports.Source) (model.Importer, error) {
			web, err := network.Client(w.env.Config())
			if err != nil {
				return nil, err
			}
			return connect.New(connect.Source{Kind: s.Kind, Name: s.Name, Address: s.Address, User: s.User, Secret: s.Secret, Options: s.Options}, web)
		}
	}
	return out
}

// engine makes what judges the alert rules, and sends the messages. The webhook leaves the server as everything else does: with the proxy and
// the certificate.
func (w *worker) engine(flows *chpool.Pool) *alerts.Engine {
	c := w.env.Config
	web, err := network.Client(c())
	if err != nil {
		w.env.Log.Error("alerts go out without the proxy and the certificate of the options network.*", "error", err)
		web = http.DefaultClient
	}
	questions := query.New(query.Options{Pool: flows, Settings: w.store, Directory: w.store, Limits: func() query.Limits { return query.LimitsFrom(c()) }, Zone: c().Zone})
	return alerts.New(alerts.Options{DB: w.db, Query: questions, Settings: w.store, Channels: w.store.Channels, Opener: w.opener, HTTP: web, Address: c().Text("api.address"), Zone: c().Zone})
}

// judge judges the rules by the newest settings, and sends what waits.
func (w *worker) judge(ctx context.Context, e *alerts.Engine) error {
	if err := w.store.Refresh(ctx); err != nil {
		return err
	}
	_, err := e.Check(ctx)
	return err
}

// discovery asks the routers for their interfaces and counters.
func (w *worker) discovery(counters model.CounterSink) *discover.Service {
	return discover.New(discover.Options{DB: w.db, Settings: w.store, Opener: w.opener, Events: discover.FlowEvents(w.flows.open), Counters: counters, Config: w.env.Config, Log: w.env.Log})
}
