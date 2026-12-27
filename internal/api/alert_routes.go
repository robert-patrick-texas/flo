package api

import (
	"bytes"
	"context"
	"io"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

func init() { add((*Server).alertRoutes) }

// Alerts is what internal/alerts does for flo-api: it knows what flo-worker stores of an alert.
type Alerts struct {
	List  func(context.Context, *pgxpool.Pool, model.Viewer, apitypes.ListAlertsParams) (*apitypes.AlertList, error)
	Seen  func(ctx context.Context, db *pgxpool.Pool, who audit.Actor, id int64) error
	Dress func(context.Context, *pgxpool.Pool, ...*apitypes.AlertRule) error // puts a rule into words
	Test  func(context.Context, *pgxpool.Pool, *settings.Store, audit.Actor) error
}

// understood refuses a rule whose search text means nothing, while the person who writes it is there. A rule that is off may keep its text.
func (s *Server) understood(c *call) error {
	raw, err := io.ReadAll(c.r.Body)
	if err != nil {
		return err
	}
	c.r.Body = io.NopCloser(bytes.NewReader(raw))
	in, err := read[apitypes.AlertRuleInput](c)
	c.r.Body = io.NopCloser(bytes.NewReader(raw))
	if err != nil || !in.Enabled || in.Content.Focus.Search == "" {
		return err
	}
	p, err := s.Questions.Parse(c.ctx(), c.who.Viewer, in.Content.Focus.Search)
	if err != nil || len(p.Mistakes) == 0 {
		return err
	}
	return apitypes.Mistakes([]apitypes.FieldProblem{{Field: "content.focus.search", Message: "has a word that flo does not know. " + p.Mistakes[0].Message}})
}

func (s *Server) alertRoutes() handlers {
	h := handlers{}
	crud(h, "AlertRule", "AlertRules", s.Settings.AlertRules, kind[apitypes.AlertRule]{fill: func(c *call, items []*apitypes.AlertRule) error {
		if s.Alerts.Dress == nil {
			return nil
		}
		return s.Alerts.Dress(c.ctx(), s.DB, items...)
	}})
	for _, name := range []string{"createAlertRule", "updateAlertRule"} {
		next := h[name]
		h[name] = func(c *call) (any, error) {
			if err := s.understood(c); err != nil {
				return nil, err
			}
			return next(c)
		}
	}
	h["getAlertChannels"] = func(c *call) (any, error) {
		x, err := s.Settings.Channels(c.ctx())
		if err != nil {
			return nil, err
		}
		return x.AlertChannels, nil // without the sealed parts
	}
	h["setAlertChannels"] = func(c *call) (any, error) {
		in, err := read[apitypes.AlertChannels](c)
		if err != nil {
			return nil, err
		}
		in.Revision = c.number("revision")
		x, err := s.Settings.SetChannels(c.ctx(), c.actor(), in)
		if err != nil {
			return nil, err
		}
		return x.AlertChannels, nil
	}
	if s.Alerts.List != nil {
		h["listAlerts"] = func(c *call) (any, error) {
			return s.Alerts.List(c.ctx(), s.DB, c.who.Viewer, apitypes.ListAlertsParams{State: apitypes.ListAlertsParamsState(c.text("state")), Kind: c.text("kind"),
				From: c.moment("from"), To: c.moment("to"), Cursor: c.text("cursor"), Limit: c.number("limit")})
		}
	}
	if s.Alerts.Seen != nil {
		h["markAlertSeen"] = func(c *call) (any, error) { return nil, s.Alerts.Seen(c.ctx(), s.DB, c.actor(), c.id()) }
	}
	if s.Alerts.Test != nil {
		h["testAlertChannels"] = func(c *call) (any, error) { return nil, s.Alerts.Test(c.ctx(), s.DB, s.Settings, c.actor()) }
	}
	return h
}
