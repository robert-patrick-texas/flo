package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/model"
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
//
// They are not here yet: until they are joined, flod receives, reads and measures, and stores no flow. Its status says
// so. The Joiner puts enrich.New, chstore.New and spool.Open here, and takes standin.go away.
func newParts(_ context.Context, _ environment, _ model.Clock, s model.SettingsSource) (parts, error) {
	e := new(rolesOnly)
	return parts{enricher: e, storage: noStorage{}}, e.Use(s.Current())
}
