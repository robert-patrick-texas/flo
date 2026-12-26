package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/chstore"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/enrich"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spool"
)

// environment is what a service gets from the package service. A test makes its own.
type environment struct {
	Config func() *config.Config // the options in force. Call it each time
	Log    *slog.Logger
	Reload <-chan struct{}
	Ready  func()
}

// storage is what flod needs of the spool.
type storage interface {
	model.FlowSink
	model.HealthSink
	Run(context.Context) error // until the context ends, after the last Put
	Measure(*model.CollectorMinute)
	Status() control.SpoolStatus
	Faults() []string
	Hold(context.Context, time.Duration) (*control.Hold, error)
	Held(context.Context, string) (*control.Hold, error)
	Release(context.Context, string) error
	Drain(context.Context) error
	Replay(context.Context, time.Time) error
}

// parts are what other packages do for flod.
type parts struct {
	enricher model.Enricher
	storage  storage
}

// makeParts builds them with the first settings.
type makeParts func(context.Context, environment, model.Clock, model.SettingsSource) (parts, error)

// newParts joins the packages enrich, spool and chstore to flod.
func newParts(ctx context.Context, env environment, clock model.Clock, settings model.SettingsSource) (parts, error) {
	enricher, err := enrich.New(settings.Current(), env.Log)
	if err != nil {
		return parts{}, err
	}
	c := env.Config()
	where, err := chdb.OptionsFrom(c, false)
	if err != nil { // flod collects all the same: the flows wait in the spool
		env.Log.Error("flows wait in the spool until flod starts again with a password for the flow database", "error", err)
	}
	db := chstore.New(chstore.Options{Options: where, Name: "main", Keep: func() chstore.Keep { return chstore.KeepFrom(env.Config()) }, Clock: clock})
	s, err := spool.Open(ctx, spool.Options{Directory: c.Text("spool.directory"), Collector: uint16(c.Int("node.collector")), Databases: []spool.Database{db},
		Settings: settings, Limits: func() spool.Limits { return spool.LimitsFrom(env.Config()) }, Clock: clock, Log: env.Log})
	if err != nil {
		db.Close()
		return parts{}, err
	}
	return parts{enricher: enricher, storage: stored{s, db}}, nil
}

// stored is the spool with the database that it feeds.
type stored struct {
	*spool.Spool
	db *chstore.Store
}

// Run feeds the database until ctx ends, and then ends the connections.
func (s stored) Run(ctx context.Context) error {
	defer s.db.Close()
	return s.Spool.Run(ctx)
}
