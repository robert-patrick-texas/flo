package api

import (
	"context"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/insight/tunnels"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func init() { add((*Server).connectionRoutes) }

// connectionRoutes are the VPNs and partners (docs/DECISIONS.md, D-81).
func (s *Server) connectionRoutes() handlers {
	h := handlers{}
	crud(h, "Connection", "Connections", s.Settings.Connections, kind[apitypes.Connection]{by: texts("kind")})
	page := &tunnels.Page{Questions: s.Questions, Settings: s.Settings}
	h["compareConnections"] = asked(s, func(in *apitypes.ConnectionsCompare) apitypes.Focus { return apitypes.Focus{Time: in.Time} },
		func(ctx context.Context, v model.Viewer, in apitypes.ConnectionsCompare) (*apitypes.ConnectionsCompared, error) {
			return page.Compare(ctx, v, in)
		})
	return h
}
