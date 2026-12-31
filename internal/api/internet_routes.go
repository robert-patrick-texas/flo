package api

import (
	"context"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/insight/internet"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func init() { add((*Server).internetRoutes) }

func (s *Server) internetRoutes() handlers {
	page := &internet.Page{Questions: s.Questions, Settings: s.Settings}
	focus := func(in *model.Focus) apitypes.Focus { return *in }
	return handlers{
		"getBothSides": asked(s, focus, page.Sides),
		"getSiteExits": asked(s, focus, page.Exits),
		"getServersJoined": func(c *call) (any, error) {
			list, err := all(c, s.Settings.PublishedServers, filterOf(c, nil))
			if err != nil {
				return nil, err
			}
			return asked(s, focus, func(ctx context.Context, v model.Viewer, in model.Focus) (*apitypes.ServersJoined, error) {
				return page.Servers(ctx, v, in, list)
			})(c)
		},
	}
}
