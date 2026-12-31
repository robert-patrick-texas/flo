package entity

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

const whoUses = "Clients and servers"

// Host says what an address is, how much it moves, what it serves, and which networks it contacts for the first time.
// f is about that address already (About), and so it is for Server.
func (p *Pages) Host(ctx context.Context, v model.Viewer, a netip.Addr, f model.Focus) (*apitypes.HostPage, error) {
	var known *model.AddressExplained
	var total, pairs *model.Answer
	var serves *query.ServedPage
	var unstarted *float64
	var fresh *apitypes.NewContacts
	out := &apitypes.HostPage{}
	err := query.Together(ctx,
		func(ctx context.Context) (err error) { known, err = p.Questions.ExplainAddress(ctx, v, a); return err },
		func(ctx context.Context) (err error) {
			total, err = p.Questions.Query(ctx, v, ask(f, model.Query{Kind: apitypes.QueryKindTotal}))
			return err
		},
		func(ctx context.Context) (err error) { // beside a site, this host can be the far end: the pairs tell how many it talks to
			pairs, err = p.Questions.Query(ctx, v, ask(f, model.Query{Kind: apitypes.QueryKindRanking, GroupBy: []string{"conversation"}, Limit: 1}))
			return err
		},
		func(ctx context.Context) (err error) { serves, err = p.offers(ctx, v, a, f); return err },
		func(ctx context.Context) (err error) { unstarted, err = p.unstarted(ctx, v, f); return err },
		func(ctx context.Context) (err error) {
			fresh, err = p.Questions.NewDestinations(ctx, v, apitypes.Focus{Selection: f.Selection, Search: f.Search, Time: f.Time}) // whatever the direction of the page
			if bad, ok := errors.AsType[apitypes.Problem](err); ok {                                                                 // it reads all that is kept, whatever the period: the rest is still right
				fresh, err = &apitypes.NewContacts{}, nil
				fresh.Info.Coverage.Notes = []string{"What is new is not known now: " + bad.Title}
			}
			return err
		})
	if err != nil {
		return nil, err
	}
	out.About, out.FirstSeen, out.LastSeen = *known, known.FirstSeen, known.LastSeen
	out.New, out.NewSince, out.NewNote = newTo(fresh, total.Info)
	out.In, out.Out, out.Hosts = total.Total.In, total.Total.Out, ifKnown(pairs.Info, int64(len(pairs.Rows))+pairs.Rest.Count)
	out.Serves, out.MoreServes, out.Unstarted = uses(serves), serves.More, unstarted
	out.Info = total.Info
	join(&out.Info, whoUses, pairs.Info, serves.Info)
	return out, nil
}

// newTo gives the networks, how far back flo looked for them, and what the page does not say about its period anyway.
func newTo(fresh *apitypes.NewContacts, page model.Info) (list []apitypes.Ref, since time.Time, note string) {
	list = []apitypes.Ref{}
	for _, x := range fresh.Items[:min(maxNew, len(fresh.Items))] {
		list = append(list, x.Network)
	}
	if fresh.ComparedFrom.Before(fresh.Info.From) {
		since = fresh.ComparedFrom
	}
	return list, since, strings.Join(slices.DeleteFunc(slices.Clone(fresh.Info.Coverage.Notes), func(n string) bool { return slices.Contains(page.Coverage.Notes, n) }), " ")
}

// offers lists the services on which a host answers.
func (p *Pages) offers(ctx context.Context, v model.Viewer, a netip.Addr, f model.Focus) (*query.ServedPage, error) {
	return p.Questions.Serving(ctx, v, query.Serving{Focus: f, Server: a, By: []query.ServedBy{query.ByService, query.ByApp}, Limit: maxServices})
}

func uses(s *query.ServedPage) []apitypes.ServiceUse {
	out := []apitypes.ServiceUse{}
	for _, r := range s.Rows {
		out = append(out, apitypes.ServiceUse{Protocol: r.Protocol, Port: r.Server.Port, Category: r.Category, Clients: r.Clients + r.Outside, Outside: r.Outside, Bytes: r.Bytes})
	}
	return out
}

// unstarted gives the share of the traffic of a selection of which nobody knows who started it.
func (p *Pages) unstarted(ctx context.Context, v model.Viewer, f model.Focus) (*float64, error) {
	a, err := p.Questions.Query(ctx, v, ask(f, model.Query{Kind: apitypes.QueryKindRanking, GroupBy: []string{"initiator"}, Limit: 3}))
	if err != nil {
		return nil, err
	}
	all := model.Both(a.Total)
	if all == nil || *all == 0 {
		return nil, nil
	}
	share := 0.0
	for _, r := range a.Rows {
		if n := model.Both(r); r.Key[0].Id == "unknown" && n != nil {
			share = *n / *all
		}
	}
	return &share, nil
}

// Server says who uses the server at an address, from where, what it needs, and what an outage would touch.
func (p *Pages) Server(ctx context.Context, v model.Viewer, a netip.Addr, f model.Focus) (*apitypes.ServerPage, error) {
	var known *model.AddressExplained
	var x *apitypes.ServerFigures
	err := query.Together(ctx,
		func(ctx context.Context) (err error) { known, err = p.Questions.ExplainAddress(ctx, v, a); return err },
		func(ctx context.Context) (err error) {
			x, err = p.figures(ctx, v, f, query.Serving{Server: a}, query.Serving{Client: a})
			return err
		})
	if err != nil {
		return nil, err
	}
	return &apitypes.ServerPage{About: *known, Bytes: x.Bytes, Clients: x.Clients, Info: x.Info, MoreNeeds: x.MoreNeeds, MoreServices: x.MoreServices, Needs: x.Needs, Outage: x.Outage, Outside: x.Outside,
		Services: x.Services, Sites: x.Sites, Unstarted: x.Unstarted}, nil
}

// EnterpriseServer is Server for all addresses of an enterprise server together. f is about it already (About).
func (p *Pages) EnterpriseServer(ctx context.Context, v model.Viewer, s *apitypes.EnterpriseServer, f model.Focus) (*apitypes.EnterpriseServerPage, error) {
	x, err := p.figures(ctx, v, f, query.Serving{ServerOf: uint32(s.Id)}, query.Serving{ClientOf: uint32(s.Id)})
	if err != nil {
		return nil, err
	}
	return &apitypes.EnterpriseServerPage{Server: *s, Bytes: x.Bytes, Clients: x.Clients, Info: x.Info, MoreNeeds: x.MoreNeeds, MoreServices: x.MoreServices, Needs: x.Needs, Outage: x.Outage, Outside: x.Outside,
		Services: x.Services, Sites: x.Sites, Unstarted: x.Unstarted}, nil
}

// figures asks who used a server and what it needs. used and asks name the server, as the one that answers and as the one that asks.
func (p *Pages) figures(ctx context.Context, v model.Viewer, f model.Focus, used, asks query.Serving) (*apitypes.ServerFigures, error) {
	serving := func(in query.Serving, by []query.ServedBy, limit int, to **query.ServedPage) func(context.Context) error {
		in.Focus, in.By, in.Limit = f, by, limit
		return func(ctx context.Context) (err error) { *to, err = p.Questions.Serving(ctx, v, in); return err }
	}
	var services, sites, everybody, needs *query.ServedPage
	var unstarted *float64
	err := query.Together(ctx,
		func(ctx context.Context) (err error) { unstarted, err = p.unstarted(ctx, v, f); return err },
		serving(used, []query.ServedBy{query.ByService, query.ByApp}, maxServices, &services),
		serving(used, []query.ServedBy{query.ByClientSite}, maxSites, &sites),
		serving(used, nil, 1, &everybody),
		serving(asks, []query.ServedBy{query.ByServer, query.ByService, query.ByApp}, maxNeeds, &needs))
	if err != nil {
		return nil, err
	}
	out := &apitypes.ServerFigures{Services: uses(services), MoreServices: services.More, Sites: []apitypes.ServerSite{}, Needs: needed(needs), MoreNeeds: needs.More, Unstarted: unstarted, Info: everybody.Info}
	for _, r := range sites.Rows {
		out.Sites = append(out.Sites, apitypes.ServerSite{Site: r.ClientSite, Clients: r.Clients + r.Outside, Bytes: r.Bytes, Last: r.Last})
	}
	who := query.Served{}
	if len(everybody.Rows) > 0 {
		who = everybody.Rows[0]
	}
	out.Clients, out.Outside = ifKnown(out.Info, who.Clients), ifKnown(out.Info, who.Outside)
	if out.Clients != nil {
		out.Bytes = &who.Bytes
	}
	out.Outage = outage(who, out.Info.Coverage.Status)
	return out, nil
}

func needed(s *query.ServedPage) []apitypes.ServiceNeed {
	out := []apitypes.ServiceNeed{}
	for _, r := range s.Rows {
		out = append(out, apitypes.ServiceNeed{Server: r.Server, Protocol: r.Protocol, Category: r.Category, Clients: r.Clients + r.Outside, Bytes: r.Bytes, Flows: r.Flows, Last: r.Last})
	}
	return out
}

// outage says who would notice when a server stops, by who used it. A number that can be too low says so.
func outage(who query.Served, status apitypes.CoverageStatus) string {
	hosts := format.Plural(who.Clients, "host")
	switch {
	case who.Sites > 0:
		hosts += " at " + format.Plural(who.Sites, "site")
	case who.Clients > 0:
		hosts += " with no known site"
	}
	outside := format.Plural(who.Outside, "host") + " outside"
	text := ""
	switch {
	case status == apitypes.CoverageStatusNone && who.Clients+who.Outside == 0:
		return "No router reported in this period, so nobody knows who used it."
	case who.Clients+who.Outside == 0 && status == apitypes.CoverageStatusComplete:
		return "Nobody used it in this period."
	case who.Clients+who.Outside == 0:
		return "Nobody was seen to use it in this period, but a part of the traffic is missing."
	case who.Clients == 0:
		text = outside
	case who.Outside == 0:
		text = hosts
	default:
		text = hosts + " and " + outside
	}
	if status != apitypes.CoverageStatusComplete {
		text = "At least " + text
	}
	return text + " used it in this period."
}
