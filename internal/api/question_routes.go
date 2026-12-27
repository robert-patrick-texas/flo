package api

import (
	"context"
	"net/netip"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func init() { add((*Server).questionRoutes) }

func (s *Server) questionRoutes() handlers {
	q := s.Questions
	return handlers{
		"query":             asked(s, func(in *model.Query) apitypes.Focus { return focusOf(in.Selection, in.Search) }, q.Query),
		"listFlows":         asked(s, func(in *model.FlowQuery) apitypes.Focus { return focusOf(in.Selection, in.Search) }, q.Flows),
		"listConversations": asked(s, func(in *model.ConversationQuery) apitypes.Focus { return focusOf(in.Selection, in.Search) }, q.Conversations),
		"parseSearch": func(c *call) (any, error) {
			in, err := read[apitypes.SearchText](c)
			if err != nil {
				return nil, err
			}
			out, err := q.Parse(c.ctx(), c.who.Viewer, in.Text)
			if taken(err) {
				s.searches.note(c, in.Text)
			}
			if err == nil { // a chip says that a range is watched
				s.searches.saw(c, q.Watched(c.ctx(), c.who.Viewer, focusOf(out.Terms, ""))...)
			}
			return out, err
		},
		"suggest": func(c *call) (any, error) {
			in, err := read[apitypes.SearchText](c)
			if err != nil {
				return nil, err
			}
			return q.Suggest(c.ctx(), c.who.Viewer, in.Text)
		},
		"explainAddress": func(c *call) (any, error) {
			a, err := netip.ParseAddr(c.r.PathValue("address"))
			if err != nil {
				return nil, apitypes.Invalid("This is not an address.", "Write one such as 192.0.2.77.")
			}
			s.searches.note(c, a.String())
			out, err := q.ExplainAddress(c.ctx(), c.who.Viewer, a)
			if err == nil {
				s.searches.saw(c, q.Watched(c.ctx(), c.who.Viewer, focusOf([]model.Term{{Field: "host", Values: []string{a.String()}}}, ""))...)
			}
			return out, err
		},
		"explainInterface": func(c *call) (any, error) {
			return q.ExplainInterface(c.ctx(), c.who.Viewer, c.id(), c.moment("at"))
		},
		"createShare": func(c *call) (any, error) {
			in, err := read[apitypes.ShareInput](c)
			if err != nil {
				return nil, err
			}
			return s.Settings.CreateShare(c.ctx(), c.actor(), c.token(), in)
		},
		"getShare": func(c *call) (any, error) {
			return s.Settings.OpenShare(c.ctx(), c.actor(), c.r.PathValue("code"))
		},
		"countPageView": s.countPageView,
		"createExport":  s.createExport,
		"getExport":     s.getExport,
		"getExportFile": s.getExportFile,
	}
}

func focusOf(selection []model.Term, search string) apitypes.Focus {
	return apitypes.Focus{Selection: selection, Search: search}
}

// asked answers a question about flows, and logs a search that names a host. A question about a disabled thing counts as a
// use of it: that says whether it can go.
func asked[In, Out any](s *Server, focus func(*In) apitypes.Focus, ask func(context.Context, model.Viewer, In) (*Out, error)) handler {
	return func(c *call) (any, error) {
		in, err := read[In](c)
		if err != nil {
			return nil, err
		}
		f := focus(&in)
		out, err := ask(c.ctx(), c.who.Viewer, in)
		if taken(err) {
			s.searches.focus(c, f)
		}
		if err != nil {
			s.countDisabled(c, f, err)
			return nil, err
		}
		s.searches.saw(c, append(s.Questions.Watched(c.ctx(), c.who.Viewer, f), listed(out)...)...)
		return out, nil
	}
}

// countPageView counts by the first part of the path, without a name. A page that flo does not have is not counted.
func (s *Server) countPageView(c *call) (any, error) {
	in, err := read[apitypes.PageView](c)
	if err != nil || !pageName(in.Page) {
		return nil, err
	}
	_, err = s.DB.Exec(c.ctx(), "INSERT INTO page_view (day, page, views) VALUES (current_date, $1, 1) ON CONFLICT (day, page) DO UPDATE SET views = page_view.views + 1", in.Page)
	return nil, err
}
