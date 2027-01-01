package api

import (
	"cmp"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func init() { add((*Server).wallRoutes) }

func (s *Server) wallRoutes() handlers {
	return handlers{"getWallSites": s.wallSites, "getWallNames": s.wallNames, "getWallToday": s.wallToday}
}

// mostNotes is what a person reads in passing.
const mostNotes = 3

// wallToday gives the open alerts that need a look first. Everybody in the room sees the screen, so nobody's role shows more
// here than a read-only account sees.
func (s *Server) wallToday(c *call) (any, error) {
	who := c.who.Viewer
	who.Role = model.ReadOnly
	out := &apitypes.WallToday{NeedsALook: []apitypes.WallNote{}}
	var first []apitypes.Alert
	for in := (apitypes.ListAlertsParams{Limit: 1000}); ; {
		page, err := s.Alerts.List(c.ctx(), s.DB, who, in)
		if err != nil {
			return nil, err
		}
		out.Open = page.Total
		some := append(first, page.Items...)
		slices.SortStableFunc(some, func(a, b apitypes.Alert) int { // the list has the newest first
			return cmp.Compare(urgency(b), urgency(a))
		})
		first = slices.Clone(some[:min(len(some), mostNotes)]) // and not the whole page with them
		// No older alert comes before a critical one.
		if page.Next == "" || len(first) == mostNotes && urgency(first[mostNotes-1]) == 1 {
			break
		}
		in.Cursor = page.Next
	}
	for _, a := range first {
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
	sites, err := all(c, s.Settings.Sites, filterOf(c, nil))
	if err != nil {
		return nil, err
	}
	routers := s.Questions.RoutersThatCount()
	out := &apitypes.WallSites{Sites: make([]apitypes.WallSite, len(sites))}
	for i, x := range sites {
		by := routers[uint32(x.Id)]
		out.Sites[i] = apitypes.WallSite{Id: x.Id, Code: x.Code, Name: x.Name, Kind: apitypes.WallSiteKind(x.Kind), Latitude: x.Latitude, Longitude: x.Longitude, Routers: int64(len(by))}
		if len(x.BehindIds) > 0 {
			for _, id := range by[:min(len(by), 100)] {
				out.Sites[i].CountedBy = append(out.Sites[i].CountedBy, int64(id))
			}
		}
	}
	return out, nil
}

// named are the fields whose values are numbers of things with a name.
var named = []string{"site", "server", "region", "label", "organization", "group", "provider", "app", "tag", "router", "interface", "circuit"}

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
		terms = append(append(terms, p.Query.Selection...), askedOf(p)...)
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

// askedOf gives the selection of a panel that asks another route than the one for flows, such as that of the circuits.
func askedOf(p apitypes.Panel) []apitypes.Term {
	var ask struct{ Selection []apitypes.Term }
	raw, err := json.Marshal(p.Ask)
	if err != nil || json.Unmarshal(raw, &ask) != nil {
		return nil // flo keeps what it cannot read, and the panel shows the number
	}
	return ask.Selection
}
