// Package relations answers who talks to whom: a host with its neighbors. It opens one host at a time and never draws the whole
// network. The matrices of the page need nothing of their own: they are a cross of the question layer.
package relations

import (
	"cmp"
	"context"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	usual    = 12  // neighbors of each host, unless said otherwise
	most     = 50  // the same, at most
	mostOpen = 20  // hosts
	atOnce   = 4   // hosts that are asked about at the same time: an account has 6 questions
	mostRows = 500 // that one question gives
)

// Graph gives the opened hosts, the largest neighbors of each, and what they share.
func Graph(ctx context.Context, q model.Querier, v model.Viewer, in apitypes.GraphQuery) (*apitypes.Graph, error) {
	open, err := addresses(in.Open)
	if err != nil {
		return nil, err
	}
	limit := cmp.Or(in.Limit, usual)
	if limit < 1 || limit > most {
		return nil, apitypes.Invalid("The limit is not possible.", "Use 1 to 50 neighbors.")
	}
	a := asker{q: q, v: v, selection: in.Selection, search: in.Search, time: in.Time}
	if a.view, err = viewOf(ctx, q, v, in); err != nil {
		return nil, err
	}
	begin := time.Now()
	// The first question fixes the period for all others. The coverage of all opened hosts together is that of the graph.
	who, err := a.rank(ctx, []string{"near.host", "near.site", "protocol"}, mostRows, term("near.host", open...))
	if err != nil {
		return nil, err
	}
	g := &graph{open: open, places: map[string]place{}}
	g.learn(who.Rows)
	if who.Info.From.Before(who.Info.To) {
		a.time = model.TimeRange{From: who.Info.From, To: who.Info.To}
		if g.stars, err = a.stars(ctx, open, limit); err != nil {
			return nil, err
		}
	}
	out := g.draw()
	out.Info = who.Info
	out.Info.TookMs = time.Since(begin).Milliseconds()
	return out, nil
}

// addresses reads the opened hosts. The same host twice is one.
func addresses(open []string) ([]string, error) {
	var out []string
	for _, text := range open {
		a, err := netip.ParseAddr(text)
		if err != nil || a.Zone() != "" {
			return nil, apitypes.Invalid("This is not an address: "+text+".", "Open a host by its address, such as 192.0.2.77.")
		}
		if id := a.Unmap().String(); !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	if len(out) == 0 || len(out) > mostOpen {
		return nil, apitypes.Invalid("The graph needs a host to begin with, and shows 20 opened hosts at most.", "Open 1 to 20 hosts.")
	}
	return out, nil
}

// viewOf follows the rule of every page: a selection that names a router asks that router.
func viewOf(ctx context.Context, q model.Querier, v model.Viewer, in apitypes.GraphQuery) (apitypes.QueryView, error) {
	terms := slices.Clone(in.Selection)
	if in.Search != "" {
		p, err := q.Parse(ctx, v, in.Search)
		if err != nil {
			return "", err
		}
		terms = append(terms, p.Terms...) // the question itself refuses a mistake
	}
	return model.ViewFor(apitypes.QueryViewCounted, terms), nil
}

// asker asks about one selection, period and view.
type asker struct {
	q         model.Querier
	v         model.Viewer
	view      apitypes.QueryView
	selection []model.Term
	search    string
	time      model.TimeRange
}

func term(field string, values ...string) model.Term {
	return model.Term{Field: field, Op: apitypes.TermOpIs, Values: values}
}

func (a *asker) rank(ctx context.Context, by []string, limit int64, more ...model.Term) (*model.Answer, error) {
	return a.q.Query(ctx, a.v, model.Query{View: a.view, Kind: apitypes.QueryKindRanking, Measure: apitypes.MeasureBytes, GroupBy: by, Limit: limit,
		Selection: slices.Concat(a.selection, more), Search: a.search, Time: a.time})
}

// star is one opened host with its neighbors.
type star struct {
	near  *model.Answer // a row for each neighbor
	parts []model.Row   // the same by site, application and who started it
}

// stars asks about each opened host by itself: in one question about two of them, what they share would show with one only.
func (a *asker) stars(ctx context.Context, open []string, limit int64) ([]star, error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	out := make([]star, len(open))
	places := make(chan struct{}, atOnce)
	var all sync.WaitGroup
	var once sync.Once
	var first error
	for i, host := range open {
		all.Go(func() {
			places <- struct{}{}
			defer func() { <-places }()
			s, err := a.star(ctx, host, limit)
			if err != nil {
				once.Do(func() { first = err }) // the others only say that they were stopped
				stop()
			}
			out[i] = s
		})
	}
	all.Wait()
	return out, first
}

func (a *asker) star(ctx context.Context, host string, limit int64) (star, error) {
	near, err := a.rank(ctx, []string{"far.host"}, limit, term("near.host", host))
	if err != nil {
		return star{}, err
	}
	s := star{near: near}
	var missing []string
	for _, r := range near.Rows {
		missing = append(missing, r.Key[0].Id)
	}
	for len(missing) > 0 { // each round gives 500 rows, so nearly always there is one
		a, err := a.rank(ctx, []string{"far.host", "far.site", "app", "initiator"}, mostRows, term("near.host", host), term("far.host", missing...))
		if err != nil {
			return star{}, err
		}
		s.parts = append(s.parts, a.Rows...)
		before := len(missing)
		missing = slices.DeleteFunc(missing, func(id string) bool {
			return slices.ContainsFunc(a.Rows, func(r model.Row) bool { return r.Key[0].Id == id })
		})
		if len(missing) == before {
			break // late flows came in between the two questions: these have no application yet
		}
	}
	return s, nil
}
