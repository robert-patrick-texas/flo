package internet

import (
	"context"
	"net/netip"
	"slices"
	"strconv"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
	"github.com/robert-patrick-texas/flo/internal/servers"
)

// Why one side of the firewall cannot answer for a selection.
const (
	translated = "The firewall translates addresses, so what flo sees outside belongs to no one site, host or range of the enterprise. Take that part out of the selection to see the outside view."
	byName     = "flo cannot tell on which side of the firewall a host name is. Select the host by its address."
	onlyOut    = "This address exists only outside the firewall."
	tunnelled  = "A partner can come through a tunnel. Outside the firewall, flo then sees only the two ends of the tunnel, and not whose traffic is in it. Take that part out of the selection to see the outside view."
)

// maxProviders is how many providers each side names. The rest is in the total.
const maxProviders = 12

// Sides asks the same twice: about the traffic with the Internet as the enterprise counts it, and as it is seen outside the
// firewall. A side that cannot know the selection is missing, with the reason: a total of something else would mislead.
func (p *Page) Sides(ctx context.Context, v model.Viewer, f apitypes.Focus) (*apitypes.InsideOutside, error) {
	terms, err := p.Questions.Terms(ctx, v, f)
	if err != nil {
		return nil, err
	}
	if err := noRouters(terms); err != nil {
		return nil, err
	}
	out := &apitypes.InsideOutside{}
	table := ranges.TableOf(p.Settings.Current())
	entries, _, err := p.Questions.Servers(ctx)
	if err != nil {
		return nil, err
	}
	for _, t := range terms {
		in, outside := p.sidesOf(table, t)
		if _, f, _ := model.FindField(t.Field); f.Name == "server" {
			outside = p.serverOutside(table, entries, t.Values)
		}
		if in != "" {
			out.NoInside = in
		}
		if outside != "" {
			out.NoOutside = outside
		}
	}
	ask := func(view apitypes.QueryView, when model.TimeRange, terms []model.Term) (*model.Answer, error) {
		return p.Questions.Query(ctx, v, model.Query{View: view, Kind: apitypes.QueryKindSeries, Measure: apitypes.MeasureBitsPerSecond, GroupBy: []string{"far.provider"}, Limit: maxProviders,
			Direction: apitypes.QueryDirection(f.Direction), Time: when, Selection: terms})
	}
	when := f.Time
	if out.NoInside == "" {
		a, err := ask(apitypes.QueryViewCounted, when, with(terms, fromOutside))
		if err != nil {
			return nil, err
		}
		if out.Inside = *a; a.Info.From.Before(a.Info.To) {
			when = model.TimeRange{From: a.Info.From, To: a.Info.To} // both sides are about one period
		}
	}
	if out.NoOutside == "" {
		a, err := ask(apitypes.QueryViewOutside, when, terms)
		if err != nil {
			return nil, err
		}
		out.Outside = *a
	}
	return out, nil
}

// sidesOf says why a part of the selection means nothing inside or outside. "": it does.
func (p *Page) sidesOf(table *ranges.Table, t model.Term) (inside, outside string) {
	end, f, _ := model.FindField(t.Field)
	switch f.Name {
	case "scope":
		for _, value := range t.Values {
			var scope model.Scope
			if scope.UnmarshalText([]byte(value)) == nil {
				in, out := sideOf(scope, false)
				inside, outside = max(inside, in), max(outside, out)
			}
		}
	case "class":
		return "", p.classOutside(t.Values)
	case "group":
		if end != "" && end != "far" {
			return "", translated
		}
		for _, value := range t.Values {
			if id, err := strconv.ParseUint(value, 10, 32); err == nil && p.namesPartners(uint32(id), 0) {
				return "", tunnelled
			}
		}
	case "site":
		if slices.Equal(t.Values, []string{strconv.Itoa(int(model.SiteOutside))}) {
			return "", ""
		}
		return "", translated
	case "region", "site_kind", "label", "organization", "vrf":
		return "", translated
	case "host", "address", "range":
		for _, value := range t.Values {
			in, out := sideOf(p.scopeOf(table, f.Name, value))
			inside, outside = max(inside, in), max(outside, out)
		}
	}
	return inside, outside
}

// serverOutside says why a server means nothing outside: the firewall translates one of its addresses.
func (p *Page) serverOutside(table *ranges.Table, entries *servers.Table, values []string) string {
	for _, value := range values {
		id, _ := strconv.ParseUint(value, 10, 32) // the question layer refuses what is no number
		for _, e := range entries.Pieces(uint32(id)) {
			if _, outside := sideOf(p.scopeOf(table, "address", e.Range.String())); outside != "" {
				return outside
			}
		}
	}
	return ""
}

// classOutside says why a class means nothing outside. A list of threats has addresses of the Internet, which both sides see.
func (p *Page) classOutside(values []string) string {
	for _, value := range values {
		var c model.Class
		switch err := c.UnmarshalText([]byte(value)); {
		case err != nil:
		case c == model.ClassExtranet:
			return tunnelled
		case c == model.ClassInternal, slices.ContainsFunc(p.Settings.Current().Ranges, func(r model.Range) bool { return r.Class&c != 0 && r.Ended == nil && r.Scope.Enterprise() }):
			return translated
		}
	}
	return ""
}

// namesPartners says whether a traffic group holds the class extranet, also through a group inside it. Publishing refuses a circle
// of groups, and the depth is a limit all the same.
func (p *Page) namesPartners(id uint32, depth int) bool {
	groups := p.Settings.Current().Groups
	i := slices.IndexFunc(groups, func(g model.Group) bool { return g.ID == id })
	if i < 0 || depth > 10 {
		return false
	}
	in := groups[i].Includes
	return in.Classes&model.ClassExtranet != 0 || slices.ContainsFunc(in.Groups, func(id uint32) bool { return p.namesPartners(id, depth+1) })
}

func sideOf(scope model.Scope, named bool) (inside, outside string) {
	switch {
	case named:
		return "", byName
	case scope == model.ScopeFirewallNAT:
		return onlyOut, ""
	case scope == model.ScopePrivate, scope == model.ScopeRegistered:
		return "", translated
	}
	return "", ""
}

// scopeOf gives the scope of an address, a prefix or the number of a range. named: it is the name of a host.
func (p *Page) scopeOf(table *ranges.Table, field, value string) (scope model.Scope, named bool) {
	known := p.Settings.Current().Ranges
	if field == "range" {
		if value == strconv.Itoa(int(model.RangeUnassigned)) {
			return model.ScopePrivate, false
		}
		for i := range known {
			if strconv.Itoa(int(known[i].Number)) == value {
				return known[i].Scope, false
			}
		}
		return model.ScopeInternet, false // a published list, or all of the Internet
	}
	if a, err := netip.ParsePrefix(value); err == nil {
		// A large prefix can hold the enterprise too, and that part is not to be seen outside.
		if ranges.OverlapsPrivate(a) || slices.ContainsFunc(known, func(r model.Range) bool {
			return (r.Scope == model.ScopePrivate || r.Scope == model.ScopeRegistered) && r.Ended == nil && ranges.Holds(a.Masked(), r.Prefix)
		}) {
			return model.ScopePrivate, false
		}
		return table.Find(a.Addr()).Scope, false
	}
	if a, err := netip.ParseAddr(value); err == nil {
		return table.Find(a).Scope, false
	}
	return 0, true
}
