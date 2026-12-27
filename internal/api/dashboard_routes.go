package api

import (
	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

func init() { add((*Server).dashboardRoutes) }

func (s *Server) dashboardRoutes() handlers {
	h := handlers{}
	crud(h, "Dashboard", "Dashboards", s.Settings.Dashboards, kind[apitypes.Dashboard]{by: texts("of"), open: func(c *call) (*apitypes.Dashboard, error) {
		return s.Settings.OpenDashboard(c.ctx(), c.actor(), c.id())
	}})
	h["listTemplates"] = func(c *call) (any, error) {
		b, err := contract.Dashboards()
		if err != nil {
			return nil, err
		}
		return &listOf[apitypes.Template]{Items: b.Templates, Total: int64(len(b.Templates))}, nil
	}
	return h
}
