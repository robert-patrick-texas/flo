package main

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// rolesOnly knows the role of each interface and nothing of addresses. It stands in for the package enrich, and flod
// read uses it: a capture has no settings.
type rolesOnly struct {
	roles atomic.Pointer[map[[2]uint32][]rolePeriod] // by router and index
}

type rolePeriod struct {
	model.IndexPeriod
	role model.Role
}

func (e *rolesOnly) Use(s *model.Settings) error {
	roles := map[[2]uint32][]rolePeriod{}
	for _, i := range s.Interfaces {
		for _, x := range i.Indexes {
			k := [2]uint32{i.Router, x.Index}
			roles[k] = append(roles[k], rolePeriod{x, i.Role})
		}
	}
	e.roles.Store(&roles)
	return nil
}

func (e *rolesOnly) Enrich(r *model.Record, f *model.Flow) {
	role := model.RoleNotSet
	if r.InIf == 0 {
		role = model.RoleUnused
	}
	at := time.UnixMilli(r.Exported + r.ClockShift)
	for _, p := range (*e.roles.Load())[[2]uint32{r.Router, r.InIf}] {
		if !p.From.After(at) && (p.To == nil || at.Before(*p.To)) {
			role = p.role
		}
	}
	unknown := model.Facts{Range: model.RangeUnassigned, Site: model.SiteUnknown, Scope: model.ScopePrivate, Class: model.ClassInternal}
	*f = model.Flow{Record: *r, InRole: role, Mark: model.Kept, Category: model.Unclassified, Rule: model.RuleNone, Initiator: model.ByUnknown,
		SrcFacts: unknown, DstFacts: unknown}
	if r.Leaving {
		f.Mark = model.Extra
	}
}

// noStorage drops every flow.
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
