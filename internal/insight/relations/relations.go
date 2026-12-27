// Package relations answers who talks to whom: a host with its neighbors. It opens one host at a time and never draws the whole
// network. The matrices of the page need nothing of their own: they are a cross of the question layer.
package relations

import (
	"cmp"
	"context"
	"net/netip"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

const (
	usual    = 12 // neighbors of each host, unless said otherwise
	most     = 50 // the same, at most
	mostOpen = 20 // hosts
)

// Asker is the part of the question layer that a graph needs.
type Asker interface {
	Parse(ctx context.Context, v model.Viewer, text string) (*model.Parsed, error)
	Neighbors(ctx context.Context, v model.Viewer, in query.NeighborsQuery) ([]query.Neighbors, model.Info, error)
}

// Graph gives the opened hosts, the largest neighbors of each, and what they share. It is one question, however many are open.
func Graph(ctx context.Context, q Asker, v model.Viewer, in apitypes.GraphQuery) (*apitypes.Graph, error) {
	open, err := addresses(in.Open)
	if err != nil {
		return nil, err
	}
	limit := cmp.Or(in.Limit, usual)
	if limit < 1 || limit > most {
		return nil, apitypes.Invalid("The limit is not possible.", "Use 1 to 50 neighbors.")
	}
	view, err := viewOf(ctx, q, v, in)
	if err != nil {
		return nil, err
	}
	hosts, info, err := q.Neighbors(ctx, v, query.NeighborsQuery{View: view, Hosts: open, Limit: int(limit), Selection: in.Selection, Search: in.Search, Time: in.Time})
	if err != nil {
		return nil, err
	}
	out := draw(hosts)
	out.Info = info
	return out, nil
}

// addresses reads the opened hosts. The same host twice is one.
func addresses(open []string) ([]netip.Addr, error) {
	var out []netip.Addr
	for _, text := range open {
		a, err := netip.ParseAddr(text)
		if err != nil || a.Zone() != "" {
			return nil, apitypes.Invalid("This is not an address: "+text+".", "Open a host by its address, such as 192.0.2.77.")
		}
		if a = a.Unmap(); !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	if len(out) == 0 || len(out) > mostOpen {
		return nil, apitypes.Invalid("The graph needs a host to begin with, and shows 20 opened hosts at most.", "Open 1 to 20 hosts.")
	}
	return out, nil
}

// viewOf follows the rule of every page: a selection that names a router asks that router.
func viewOf(ctx context.Context, q Asker, v model.Viewer, in apitypes.GraphQuery) (apitypes.QueryView, error) {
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
