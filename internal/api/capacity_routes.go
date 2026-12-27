package api

import (
	"context"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/insight/capacity"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

func init() { add((*Server).capacityRoutes) }

func (s *Server) capacityRoutes() handlers {
	p := s.capacity()
	return handlers{
		"listCircuitUse": asked(s, func(in *model.Focus) apitypes.Focus { return *in }, p.Circuits),
		"getUsual":       asked(s, func(in *apitypes.UsualQuery) apitypes.Focus { return focusOf(in.Selection, in.Search) }, p.Usual),
		"getCircuitForecast": func(c *call) (any, error) {
			in, err := read[model.Focus](c)
			if err != nil {
				return nil, err
			}
			return p.Forecast(c.ctx(), c.who.Viewer, c.id(), in)
		},
	}
}

func (s *Server) capacity() *capacity.Service {
	return &capacity.Service{Questions: s.Questions, Settings: s.Settings, Stored: s.storedCircuits, Step: func() time.Duration { return s.Config().Duration("snmp.counters_every") }}
}

// storedCircuits gives each enabled circuit as the settings database has it.
func (s *Server) storedCircuits(ctx context.Context, v model.Viewer) (map[int64]apitypes.Circuit, error) {
	out := map[int64]apitypes.Circuit{}
	for f := (settings.Filter{Limit: 1000}); ; {
		page, err := s.Settings.Circuits.List(ctx, audit.Actor{Viewer: v}, f)
		if err != nil {
			return nil, err
		}
		for _, c := range page.Items {
			out[c.Id] = c
		}
		if f.Cursor = page.Next; f.Cursor == "" {
			return out, nil
		}
	}
}
