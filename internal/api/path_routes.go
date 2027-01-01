package api

import (
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

func init() { add((*Server).pathRoutes) }

func (s *Server) pathRoutes() handlers {
	focus := func(in *apitypes.PathQuery) apitypes.Focus {
		ends := query.PathEnds(in) // the log of searches names a host that somebody followed
		return focusOf(append(ends[:], in.Selection...), in.Search)
	}
	return handlers{
		"getPath":             asked(s, focus, s.Questions.Path),
		"getPathGateways":     asked(s, focus, s.Questions.PathGateways),
		"listPathDifferences": asked(s, func(in *model.Focus) apitypes.Focus { return *in }, s.Questions.PathDifferences),
	}
}
