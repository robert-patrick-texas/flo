package api

import (
	"bytes"
	"context"
	"io"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/format"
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
	Would func(context.Context, apitypes.AlertRuleInput) (alerts int, problem string)
}

// manyAlerts is how many alerts a rule has at once before flo warns of it. More than these, nobody looks at one by one.
const manyAlerts = 10

// would adds to a dry run how many alerts there are by the rule now.
func (s *Server) would(c *call, e *apitypes.Effect) error {
	in, err := read[apitypes.AlertRuleInput](c)
	if err != nil || !in.Enabled {
		return err
	}
	n, problem := s.Alerts.Would(c.ctx(), in)
	switch {
	case n > manyAlerts:
		e.Warnings = append(e.Warnings, format.Count(float64(n))+" things are wrong now by this rule, and each one is an alert. Choose a higher limit, or less traffic.")
	case problem != "":
		e.Warnings = append(e.Warnings, "How many alerts there are by this rule is not known. "+problem)
	case n == 1:
		e.Summary += " 1 thing is wrong now by this rule."
	default:
		e.Summary += " " + format.Count(float64(n)) + " things are wrong now by this rule."
	}
	return nil
}

// understood refuses a rule whose search text means nothing, while the person who writes it is there. A rule that is off may keep its text.
// It gives the body, for who reads it again.
func (s *Server) understood(c *call) (raw []byte, err error) {
	if raw, err = io.ReadAll(c.r.Body); err != nil {
		return nil, err
	}
	c.r.Body = io.NopCloser(bytes.NewReader(raw))
	in, err := read[apitypes.AlertRuleInput](c)
	c.r.Body = io.NopCloser(bytes.NewReader(raw))
	if err != nil || !in.Enabled || in.Content.Focus.Search == "" {
		return raw, err
	}
	p, err := s.Questions.Parse(c.ctx(), c.who.Viewer, in.Content.Focus.Search)
	if err != nil || len(p.Mistakes) == 0 {
		return raw, err
	}
	return nil, apitypes.Mistakes([]apitypes.FieldProblem{{Field: "content.focus.search", Message: "has a word that flo does not know. " + p.Mistakes[0].Message}})
}

func (s *Server) alertRoutes() handlers {
	h := handlers{}
	crud(h, "AlertRule", "AlertRules", s.Settings.AlertRules, kind[apitypes.AlertRule]{fill: func(c *call, items []*apitypes.AlertRule) error {
		return s.Alerts.Dress(c.ctx(), s.DB, items...)
	}})
	for _, name := range []string{"createAlertRule", "updateAlertRule"} {
		next := h[name]
		h[name] = func(c *call) (any, error) {
			raw, err := s.understood(c)
			if err != nil {
				return nil, err
			}
			out, err := next(c)
			if e, dry := out.(*apitypes.Effect); dry && err == nil {
				c.r.Body = io.NopCloser(bytes.NewReader(raw))
				err = s.would(c, e)
			}
			return out, err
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
	h["listAlerts"] = func(c *call) (any, error) {
		list, err := s.Alerts.List(c.ctx(), s.DB, c.who.Viewer, apitypes.ListAlertsParams{State: apitypes.ListAlertsParamsState(c.text("state")), Kind: c.text("kind"),
			From: c.moment("from"), To: c.moment("to"), Cursor: c.text("cursor"), Limit: c.number("limit")})
		if err == nil {
			s.searches.saw(c, s.searches.listed(c, list)...)
		}
		return list, err
	}
	h["markAlertSeen"] = func(c *call) (any, error) { return nil, s.Alerts.Seen(c.ctx(), s.DB, c.actor(), c.id()) }
	h["testAlertChannels"] = func(c *call) (any, error) { return nil, s.Alerts.Test(c.ctx(), s.DB, s.Settings, c.actor()) }
	return h
}
