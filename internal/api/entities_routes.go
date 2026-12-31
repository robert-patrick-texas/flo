package api

import (
	"context"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/insight/entity"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func init() { add((*Server).entitiesRoutes) }

func (s *Server) entitiesRoutes() handlers {
	pages, st := &entity.Pages{Questions: s.Questions, Settings: s.Settings, Capacity: s.capacity()}, s.Settings
	return handlers{
		"getHost":   atAddress(s, pages.Host),
		"getServer": atAddress(s, pages.Server),
		"getEnterpriseServerPage": focused(s, func(c *call, f model.Focus) (*apitypes.EnterpriseServerPage, error) {
			x, err := s.enterpriseServer(c)
			if err != nil {
				return nil, err
			}
			return pages.EnterpriseServer(c.ctx(), c.who.Viewer, x, entity.About(f, "server", strconv.FormatInt(x.Id, 10))) // the web page has it in its selection too
		}),
		"getInterfacePage": focused(s, func(c *call, f model.Focus) (*apitypes.InterfacePage, error) {
			x, err := st.Interfaces.Get(c.ctx(), c.actor(), c.id())
			if err != nil {
				return nil, err
			}
			if err := s.fillInterfaces(c, []*apitypes.Interface{x}); err != nil {
				return nil, err
			}
			var circuit *apitypes.Circuit
			if id, _ := strconv.ParseInt(x.Circuit.Id, 10, 64); id != 0 {
				if circuit, err = st.Circuits.Get(c.ctx(), c.actor(), id); err != nil {
					return nil, err
				}
			}
			return pages.Interface(c.ctx(), c.who.Viewer, *x, circuit, f)
		}),
		"getRouterPage": focused(s, s.routerPage),
		"getSitePage": focused(s, func(c *call, f model.Focus) (*apitypes.SitePage, error) {
			x, err := st.Sites.Get(c.ctx(), c.actor(), c.id())
			if err != nil {
				return nil, err
			}
			return pages.Site(c.ctx(), c.who.Viewer, *x, f)
		}),
		"getApplicationPage": focused(s, func(c *call, f model.Focus) (*apitypes.ApplicationPage, error) {
			x, err := st.Categories.Get(c.ctx(), c.actor(), c.id())
			if err != nil {
				return nil, err
			}
			return pages.Application(c.ctx(), c.who.Viewer, *x, f)
		}),
	}
}

// focused answers a page about one thing for the selection and the period of the page. It counts and logs a search as a
// question does.
func focused[Out any](s *Server, page func(*call, model.Focus) (*Out, error)) handler {
	return func(c *call) (any, error) {
		f, err := read[apitypes.Focus](c)
		if err != nil {
			return nil, err
		}
		out, err := page(c, f)
		return searched(s, c, f, out, err)
	}
}

// searched logs what a page was asked for, once flo has taken the question, and which watched and threat ranges its answer
// shows. Then it gives the answer.
func searched[Out any](s *Server, c *call, f model.Focus, out *Out, err error) (any, error) {
	if taken(err) {
		s.searches.focus(c, f)
	}
	if err != nil {
		s.countDisabled(c, f, err)
		return nil, err
	}
	s.searches.saw(c, append(s.Questions.Watched(c.ctx(), c.who.Viewer, f), s.searches.listed(c, out)...)...)
	return out, nil
}

func atAddress[Out any](s *Server, page func(context.Context, model.Viewer, netip.Addr, model.Focus) (*Out, error)) handler {
	return func(c *call) (any, error) {
		f, err := read[apitypes.Focus](c)
		if err != nil {
			return nil, err
		}
		a, err := netip.ParseAddr(c.r.PathValue("address"))
		if err != nil || a.Zone() != "" {
			return nil, apitypes.Invalid("This is not an address.", "Write one such as 192.0.2.77.")
		}
		f = entity.About(f, "host", a.Unmap().String()) // the web page has it in its selection too, and it is one search
		out, err := page(c.ctx(), c.who.Viewer, a.Unmap(), f)
		return searched(s, c, f, out, err)
	}
}

// maxInterfaces is the most that a router page lists (contract/openapi/entities.yaml).
const maxInterfaces = 5000

// routerPage puts together what flo knows of a router: how it does, what it sends, its interfaces, and what happened to it in
// the period.
func (s *Server) routerPage(c *call, f model.Focus) (*apitypes.RouterPage, error) {
	r, err := s.Settings.Routers.Get(c.ctx(), c.actor(), c.id())
	if err != nil {
		return nil, err
	}
	id := strconv.FormatInt(r.Id, 10)
	total, err := s.Questions.Query(c.ctx(), c.who.Viewer, model.Query{View: apitypes.QueryViewInterface, Kind: apitypes.QueryKindTotal, Time: f.Time, Selection: []model.Term{{Field: "router", Values: []string{id}}}})
	if err != nil {
		return nil, err
	}
	if err := s.fillRouters(c, []*apitypes.Router{r}); err != nil {
		return nil, err
	}
	of := c.about(url.Values{"router": {id}, "from": {total.Info.From.Format(time.RFC3339)}, "to": {total.Info.To.Format(time.RFC3339)}, "limit": {"100"}})
	interfaces, err := all(of, s.Settings.Interfaces, filterOf(of, numbers("router")))
	if err != nil {
		return nil, err
	}
	more := len(interfaces) > maxInterfaces
	interfaces = interfaces[:min(len(interfaces), maxInterfaces)]
	if err := s.fillInterfaces(c, pointers(interfaces)); err != nil {
		return nil, err
	}
	report, err := s.routerReport(of)
	if err != nil {
		return nil, err
	}
	list, err := s.routerEvents(of)
	if err != nil {
		return nil, err
	}
	events := list.(*listOf[apitypes.RouterEvent])
	return &apitypes.RouterPage{Router: *r, Report: *report.(*apitypes.RouterReport), Interfaces: interfaces, MoreInterfaces: more, Events: events.Items, MoreEvents: events.Next != "", Info: total.Info}, nil
}

// about is the same call with other parameters, for the handler of a list that a page shows a part of.
func (c *call) about(parameters url.Values) *call {
	of := *c
	of.r = c.r.Clone(c.ctx())
	of.r.Method, of.r.URL.RawQuery = http.MethodGet, parameters.Encode()
	return &of
}
