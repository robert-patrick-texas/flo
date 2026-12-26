package main

import (
	"context"
	"errors"
	"time"

	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// noStorage drops every flow. The tests build theirs on it.
type noStorage struct{}

var errNoStorage = errors.New("this build of flod stores nothing")

func (noStorage) Put(context.Context, []model.Flow) error       { return nil }
func (noStorage) PutHealth(context.Context, model.Health) error { return nil }
func (noStorage) Run(ctx context.Context) error                 { <-ctx.Done(); return nil }
func (noStorage) Measure(*model.CollectorMinute)                {}
func (noStorage) Status() control.SpoolStatus                   { return control.SpoolStatus{} }
func (noStorage) Faults() []string {
	return []string{errNoStorage.Error() + ": it only measures the routers"}
}
func (noStorage) Hold(context.Context, time.Duration) (*control.Hold, error) {
	return nil, errNoStorage
}
func (noStorage) Held(context.Context, string) (*control.Hold, error) { return nil, errNoStorage }
func (noStorage) Release(context.Context, string) error               { return errNoStorage }
func (noStorage) Drain(context.Context) error                         { return nil }
func (noStorage) Replay(context.Context, time.Time) error             { return errNoStorage }
