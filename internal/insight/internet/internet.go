// Package internet answers the questions of the page Internet and cloud that are more than one chart: the two sides of the
// firewall beside each other, published servers joined across it, and the sites that would gain from an Internet exit of
// their own. Everything it reads of flows comes through the question layer.
package internet

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

// Page answers for the settings in force.
type Page struct {
	Questions *query.Querier
	Settings  model.SettingsSource
}

// fromOutside holds a question to the traffic between field sites and the Internet, or to that of everybody with it. Partners come
// through the firewall of a data center, mostly by a VPN, so an exit of a site takes nothing of theirs off its circuit.
var (
	fromOutside = model.Term{Field: "far.scope", Values: []string{"internet"}}
	partners    = model.Term{Field: "far.class", Values: []string{"extranet"}}
	notPartners = model.Term{Field: "far.class", Op: apitypes.TermOpNot, Values: []string{"extranet"}}
	ofFields    = model.Term{Field: "near.site_kind", Values: []string{"field"}}
)

// only refuses a selection with any other field than these, or with one about the far end.
func only(terms []model.Term, why string, fields ...string) error {
	for _, t := range terms {
		if end, f, _ := model.FindField(t.Field); !slices.Contains(fields, f.Name) || end != "" && end != "near" {
			return apitypes.NotPossible(why+". The selection has "+t.Field+".", "Take "+t.Field+" out of the selection.")
		}
	}
	return nil
}

// noRouters refuses a selection that names a router: these questions are about sites and servers as a whole.
func noRouters(terms []model.Term) error {
	for _, t := range terms {
		switch _, f, _ := model.FindField(t.Field); f.Name {
		case "router", "interface", "circuit", "role", "carrier":
			return apitypes.NotPossible("This is about whole sites, and the selection names a "+f.Name+".", "Take the "+f.Name+" out of the selection.")
		}
	}
	return nil
}

// with gives the terms and some more, without a change to the first ones.
func with(terms []model.Term, more ...model.Term) []model.Term {
	return append(append([]model.Term{}, terms...), more...)
}

// together runs some questions at once, and gives the first error of them. One account may ask six at a time, and the charts of
// the page ask too.
func together(work ...func() error) error {
	faults := make([]error, len(work))
	var all sync.WaitGroup
	for i, f := range work {
		all.Go(func() { faults[i] = f() })
	}
	all.Wait()
	return errors.Join(faults...)
}

// known is a value, or 0 where the question did not ask for it or there was nothing.
func known(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}

// unavailable says why an answer is missing, and what to do, where the rest of the page can stand without it: too many records, or a
// busy database. "": it cannot.
func unavailable(ctx context.Context, err error) string {
	p, ok := errors.AsType[apitypes.Problem](err)
	if !ok || ctx.Err() != nil || p.Status != 422 && p.Status != 503 && p.Status != 429 {
		return ""
	}
	return p.Title + " " + p.Next
}
