package api

import (
	"context"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func init() { add((*Server).talkerRoutes) }

// talkerRoutes answers for Top talkers.
func (s *Server) talkerRoutes() handlers {
	return handlers{"getTopTalkers": func(c *call) (any, error) {
		return asked(s, func(in *apitypes.TopTalkersQuery) apitypes.Focus { return focusOf(in.Selection, in.Search) },
			func(ctx context.Context, v model.Viewer, in apitypes.TopTalkersQuery) (*apitypes.TopTalkers, error) {
				out, err := s.Questions.TopTalkers(ctx, v, in)
				if err == nil && in.By == apitypes.TopTalkersQueryByHost { // a host can be in a watched range: who saw it stands in the audit
					s.searches.saw(c, s.Questions.Watched(ctx, v, focusOf([]model.Term{{Field: "host", Values: hostsOf(out)}}, ""))...)
				}
				return out, err
			})(c)
	}}
}

func hostsOf(t *apitypes.TopTalkers) (out []string) {
	for _, l := range []apitypes.TalkerList{t.Volume, t.Received, t.Sent, t.Packets, t.Connections, t.Clients, t.Destinations, t.Grew} {
		for _, r := range l.Rows {
			out = append(out, r.Key.Id)
		}
	}
	return out
}
