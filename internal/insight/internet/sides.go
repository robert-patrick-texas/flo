package internet

import (
	"context"
	"net/netip"
	"slices"
	"strconv"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

// Why one side of the firewall cannot answer for a selection.
const (
	translated = "The firewall translates addresses, so what flo sees outside belongs to no one site, host or range of the enterprise. Take that part out of the selection to see the outside view."
	byName     = "flo cannot tell on which side of the firewall a host name is. Select the host by its address."
	onlyOut    = "This address exists only outside the firewall."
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
	for _, t := range terms {
		in, outside := p.sidesOf(table, t)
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
		out.Inside, when = *a, model.TimeRange{From: a.Info.From, To: a.Info.To} // both sides are about one period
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
	_, f, _ := model.FindField(t.Field)
	switch f.Name {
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
