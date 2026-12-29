package entity

import (
	"context"
	"strconv"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

// Site says how many hosts of a site are active, and on which servers elsewhere it depends.
func (p *Pages) Site(ctx context.Context, v model.Viewer, site apitypes.Site, f model.Focus) (*apitypes.SitePage, error) {
	id := strconv.FormatInt(site.Id, 10)
	var active *model.Answer
	var depends *query.ServedPage
	err := query.Together(ctx,
		func(ctx context.Context) (err error) { // near.site, and not site: then the summary by host can answer
			active, err = p.Questions.Query(ctx, v, ask(About(f, "near.site", id), model.Query{Kind: apitypes.QueryKindRanking, GroupBy: []string{"near.host"}, Limit: 1}))
			return err
		},
		func(ctx context.Context) (err error) {
			depends, err = p.Questions.Serving(ctx, v, query.Serving{Focus: About(f, "site", id), ClientSite: uint32(site.Id), By: []query.ServedBy{query.ByServer, query.ByService, query.ByApp}, Limit: maxDepends})
			return err
		})
	if err != nil {
		return nil, err
	}
	out := &apitypes.SitePage{Site: site, Hosts: ifKnown(active.Info, int64(len(active.Rows))+active.Rest.Count), DependsOn: needed(depends), CountedBy: []apitypes.Ref{}, Info: active.Info}
	for _, id := range p.Questions.RoutersThatCount()[uint32(site.Id)] {
		if len(out.CountedBy) < maxCounters {
			out.CountedBy = append(out.CountedBy, p.Questions.Ref("router", id))
		}
	}
	out.Facts = p.facts(uint32(site.Id), !v.Role.Allows(model.Operator))
	if out.Hosts != nil {
		out.Facts = append(out.Facts, format.Plural(*out.Hosts, "active host"))
	}
	join(&out.Info, whoUses, depends.Info)
	return out, nil
}

// maxCounters is how many routers the page of a site names.
const maxCounters = 100

// facts counts what a site has. A range that a read-only account does not see is not counted for it either.
func (p *Pages) facts(site uint32, reader bool) []string {
	s := p.Settings.Current()
	routers, ranges := 0, 0
	for _, r := range s.Routers {
		if r.Site == site && !r.Retired {
			routers++
		}
	}
	for i := range s.Ranges {
		if r := &s.Ranges[i]; r.Site == site && r.Ended == nil && !(reader && r.WatchOnly) {
			ranges++
		}
	}
	return []string{format.Plural(routers, "router"), format.Plural(ranges, "range")}
}

// Application says who depends on an application, from how many sites, and which servers answer.
func (p *Pages) Application(ctx context.Context, v model.Viewer, category apitypes.Category, f model.Focus) (*apitypes.ApplicationPage, error) {
	f = About(f, "app", strconv.FormatInt(category.Id, 10))
	var everybody, servers *query.ServedPage
	err := query.Together(ctx,
		func(ctx context.Context) (err error) {
			everybody, err = p.Questions.Serving(ctx, v, query.Serving{Focus: f, Limit: 1})
			return err
		},
		func(ctx context.Context) (err error) {
			servers, err = p.Questions.Serving(ctx, v, query.Serving{Focus: f, By: []query.ServedBy{query.ByServer}, Limit: maxServers})
			return err
		})
	if err != nil {
		return nil, err
	}
	who := query.Served{}
	if len(everybody.Rows) > 0 {
		who = everybody.Rows[0]
	}
	i := everybody.Info
	out := &apitypes.ApplicationPage{Category: category, Sites: ifKnown(i, who.Sites), Hosts: ifKnown(i, who.Clients), Outside: ifKnown(i, who.Outside), Servers: []apitypes.ServerUse{}, MoreServers: servers.More, Info: i}
	for _, r := range servers.Rows {
		out.Servers = append(out.Servers, apitypes.ServerUse{Server: r.Server, Clients: r.Clients + r.Outside, Sites: r.Sites, Bytes: r.Bytes})
	}
	return out, nil
}
