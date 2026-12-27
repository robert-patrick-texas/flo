package api

import (
	"context"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/insight/relations"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func init() { add((*Server).relationsRoutes) }

func (s *Server) relationsRoutes() handlers {
	graph := func(ctx context.Context, v model.Viewer, in apitypes.GraphQuery) (*apitypes.Graph, error) {
		// One graph is many questions. Together they get the time of one.
		ctx, stop := context.WithTimeout(ctx, s.Config().Duration("query.timeout"))
		defer stop()
		return relations.Graph(ctx, s.Questions, v, in)
	}
	return handlers{"getGraph": asked(s, func(in *apitypes.GraphQuery) apitypes.Focus {
		opened := model.Term{Field: "near.host", Values: in.Open} // so the log of searches names them
		return focusOf(append(slices.Clone(in.Selection), opened), in.Search)
	}, graph)}
}
