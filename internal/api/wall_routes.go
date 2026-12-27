package api

import (
	"cmp"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func init() { add((*Server).wallRoutes) }

func (s *Server) wallRoutes() handlers {
	return handlers{"getWallToday": s.wallToday, "getWallSites": s.wallSites, "getWallNames": s.wallNames}
}

// mostNotes is what a person reads in passing.
const mostNotes = 3

// wallToday gives the open alerts that need a look first. Everybody in the room sees the screen, so nobody's role shows more
// here than a read-only account sees.
func (s *Server) wallToday(c *call) (any, error) {
	if s.Alerts.List == nil {
		return nil, apitypes.Problem{Code: "not_built", Status: http.StatusNotImplemented, Title: "This flo has no alerts.", Next: "Look for them in a later release."}
	}
	who := c.who.Viewer
	who.Role = model.ReadOnly
	var open []apitypes.Alert
	for in := (apitypes.ListAlertsParams{Limit: 1000}); ; {
		page, err := s.Alerts.List(c.ctx(), s.DB, who, in)
		if err != nil {
			return nil, err
		}
		if open = append(open, page.Items...); page.Next == "" {
			break
		}
		in.Cursor = page.Next
	}
	slices.SortStableFunc(open, func(a, b apitypes.Alert) int { // the list has the newest first
		return cmp.Compare(urgency(b), urgency(a))
	})
	out := &apitypes.WallToday{Open: int64(len(open)), NeedsALook: []apitypes.WallNote{}}
	for _, a := range open[:min(len(open), mostNotes)] {
		out.NeedsALook = append(out.NeedsALook, apitypes.WallNote{Severity: apitypes.WallNoteSeverity(a.Severity), Title: a.Title, Why: a.Why, OpenedAt: a.OpenedAt})
	}
	return out, nil
}

func urgency(a apitypes.Alert) int {
	if a.Severity == apitypes.AlertSeverityCritical {
		return 1
	}
	return 0
}

func (s *Server) wallSites(c *call) (any, error) {
	sites, err := all(c, s.Settings.Sites, nil)
	if err != nil {
		return nil, err
	}
	out := &apitypes.WallSites{Sites: make([]apitypes.WallSite, len(sites))}
	for i, x := range sites {
		out.Sites[i] = apitypes.WallSite{Id: x.Id, Code: x.Code, Name: x.Name, Kind: apitypes.WallSiteKind(x.Kind), Latitude: x.Latitude, Longitude: x.Longitude, Routers: x.Routers}
	}
	return out, nil
}

// named are the fields whose values are numbers of things with a name.
var named = []string{"site", "region", "label", "organization", "group", "provider", "app", "tag", "router", "interface", "circuit"}

const mostNames = 200

// wallNames names what the selections of a dashboard hold. The dashboard comes as the viewer may see it, so a read-only account
// gets no name of a watched thing.
func (s *Server) wallNames(c *call) (any, error) {
	id := c.number("dashboard")
	if c.who.Me.Display {
		id = c.who.Me.DashboardId
	}
	d, err := s.Settings.Dashboards.Get(c.ctx(), c.actor(), id)
	if err != nil {
		return nil, err
	}
	terms := slices.Clone(d.Content.Focus.Selection)
	for _, p := range d.Content.Panels {
		terms = append(terms, p.Query.Selection...)
	}
	if text := d.Content.Focus.Search; text != "" {
		if p, err := s.Questions.Parse(c.ctx(), c.who.Viewer, text); err == nil { // the page asks the same, and says what is wrong with it
			terms = append(terms, p.Terms...)
		}
	}
	out := &apitypes.WallNames{Names: []apitypes.Ref{}}
	for _, t := range terms {
		kind := t.Field[strings.LastIndexByte(t.Field, '.')+1:]
		for _, v := range t.Values {
			n, err := strconv.ParseUint(v, 10, 32)
			if err != nil || !slices.Contains(named, kind) || len(out.Names) == mostNames {
				continue
			}
			if ref := s.Questions.Ref(kind, uint32(n)); !slices.Contains(out.Names, ref) {
				out.Names = append(out.Names, ref)
			}
		}
	}
	return out, nil
}
