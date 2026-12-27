// Package entity makes the page of one thing: a host, a server, an application, an interface or a site. It answers what no
// single question can, such as who uses a server and from which sites. The charts of a page ask internal/query themselves.
package entity

import (
	"context"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

// Questions is what the pages ask. query.Querier answers. Each one waits in the line of the account and has its limits.
type Questions interface {
	Query(context.Context, model.Viewer, model.Query) (*model.Answer, error)
	Serving(context.Context, model.Viewer, query.Serving) (*query.ServedPage, error)
	FirstContacts(context.Context, model.Viewer, netip.Addr, model.TimeRange, int) ([]apitypes.Ref, time.Time, error)
	ExplainAddress(context.Context, model.Viewer, netip.Addr) (*model.AddressExplained, error)
	Read(context.Context, model.Viewer, string, *query.Args, proto.Results, func(int) error) error
}

// Pages makes the pages.
type Pages struct {
	Questions Questions
	Settings  model.SettingsSource
}

// Limits of contract/openapi/entities.yaml.
const (
	maxServices = 50
	maxNeeds    = 100
	maxSites    = 500 // the plan has 250
	maxNew      = 50
	maxServers  = 100
	maxDepends  = 20
)

// together runs questions side by side. The first error ends the others.
func together(ctx context.Context, work ...func(context.Context) error) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var all sync.WaitGroup
	var once sync.Once
	var first error
	for _, do := range work {
		all.Go(func() {
			if err := do(ctx); err != nil {
				once.Do(func() { first = err; stop() })
			}
		})
	}
	all.Wait()
	return first
}

// about holds a selection to one thing. The page of the thing has it in its selection too: once is enough.
func about(f model.Focus, field, value string) model.Focus {
	f.Selection = slices.DeleteFunc(slices.Clone(f.Selection), func(t model.Term) bool {
		return t.Field == plain(field) && t.Op != apitypes.TermOpNot && slices.Equal(t.Values, []string{value})
	})
	f.Selection = append(f.Selection, model.Term{Field: field, Values: []string{value}})
	return f
}

func plain(field string) string {
	if _, f, ok := model.FindField(field); ok {
		return f.Name
	}
	return field
}

// ask puts a selection into a question about counted traffic, or about what the routers saw when the selection names one.
func ask(f model.Focus, in model.Query) model.Query {
	in.View = model.ViewFor(apitypes.QueryViewCounted, f.Selection)
	in.Selection, in.Search, in.Direction, in.Time = f.Selection, f.Search, apitypes.QueryDirection(f.Direction), f.Time
	return in
}

// join adds to the info of a page what the answers behind its lists lack. what names the lists.
func join(info *model.Info, what string, others ...model.Info) {
	c := &info.Coverage
	c.Notes, c.Silent = slices.Clone(c.Notes), slices.Clone(c.Silent)
	for _, o := range others {
		for _, note := range o.Coverage.Notes {
			if text := what + ": " + note; !slices.Contains(c.Notes, note) && !slices.Contains(c.Notes, text) && len(c.Notes) < 20 {
				c.Notes = append(c.Notes, text)
			}
		}
		for _, s := range o.Coverage.Silent {
			if !slices.ContainsFunc(c.Silent, func(x apitypes.Silence) bool { return x.Router.Id == s.Router.Id }) {
				c.Silent = append(c.Silent, s)
			}
		}
		if o.Coverage.Share != nil && (c.Share == nil || *o.Coverage.Share < *c.Share) {
			c.Share = o.Coverage.Share
		}
		c.Lost = max(c.Lost, o.Coverage.Lost)
		shorter := o.From.After(info.From) || o.To.Before(info.To)
		if c.Status == apitypes.CoverageStatusComplete && (shorter || o.Coverage.Status != apitypes.CoverageStatusComplete) {
			c.Status = apitypes.CoverageStatusIncomplete
		}
	}
}

// ifKnown gives a number, or nil when no router reported: then 0 means nothing.
func ifKnown(i model.Info, n int64) *int64 {
	if n == 0 && i.Coverage.Status == apitypes.CoverageStatusNone {
		return nil
	}
	return &n
}

func both(r model.Row) *float64 {
	if r.In == nil || r.Out == nil {
		return nil
	}
	return new(*r.In + *r.Out)
}
