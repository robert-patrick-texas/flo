package api

import (
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

func init() { add((*Server).pathRoutes) }

func (s *Server) pathRoutes() handlers {
	return handlers{
		"getPath": asked(s, func(in *apitypes.PathQuery) apitypes.Focus {
			ends := query.PathEnds(in) // the log of searches names a host that somebody followed
			return focusOf(append(ends[:], in.Selection...), in.Search)
		}, s.Questions.Path),
		"listPathDifferences": asked(s, func(in *model.Focus) apitypes.Focus { return *in }, s.Questions.PathDifferences),
	}
}
