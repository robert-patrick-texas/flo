package query

import (
	"context"
	"fmt"
	"slices"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// ownRouters gives the routers of an answer for which something holds: those that it is about, or those of the near sites. Without a near site it
// can be any.
func (qu *question) ownRouters(r covRows, is func(*model.Interface) bool) []uint32 {
	found := map[uint32]bool{}
	near := r.sites[model.In].near
	for i := range qu.ix.s.Interfaces {
		x := &qu.ix.s.Interfaces[i]
		at := qu.ix.routers[x.Router]
		switch {
		case at == nil || at.Retired || !is(x):
		case r.routers != nil && slices.Contains(r.routers, x.Router), r.routers == nil && (near == nil || slices.Contains(near, at.Site)):
			found[x.Router] = true
		}
	}
	return sorted(found)
}

// lines gives the notes about what sites get from the Internet by lines of their own: what is missing for a time, and the LANs that nobody measures.
// perfect: no row of the coverage says that something is missing.
func (q *Querier) lines(ctx context.Context, qu *question, r covRows, p *period, perfect bool) (missing, mute []string, err error) {
	if !slices.Contains(qu.directions(), model.In) || qu.view == apitypes.QueryViewOutside {
		return nil, nil, nil
	}
	if !perfect {
		if missing, err = q.unmeasured(ctx, qu, r, p); err != nil {
			return nil, nil, err
		}
	}
	mute, err = q.mute(ctx, qu, r, p)
	return missing, mute, err
}

// unmeasured names what sites did not get counted by a line of their own to the Internet, because the router did not measure it: the row of the site
// says only that something is missing. A router that made no record of leaving traffic at all, where the settings ask for those, left out all of it.
func (q *Querier) unmeasured(ctx context.Context, qu *question, r covRows, p *period) (notes []string, err error) {
	asked := qu.ownRouters(r, func(x *model.Interface) bool { return x.Role == model.RoleFirewall && x.Leaving() })
	routers := qu.ownRouters(r, func(x *model.Interface) bool {
		return x.Role == model.RoleFirewall && !slices.Contains(qu.ix.inlets, qu.ix.siteOfRouter(x.Router))
	})
	if len(routers) == 0 {
		return nil, nil
	}
	a := &args{}
	rows := "SELECT router, toInt64(toUnixTimestamp(time)) AS t, sum(extra) AS e FROM router_1m FINAL WHERE " + p.minutes(a) + " AND router IN " + a.ids(routers) + " GROUP BY router, time HAVING max(unmetered)"
	var id proto.ColUInt32
	var from, to proto.ColInt64
	var left proto.ColUInt64
	err = q.ask(ctx, "SELECT router, min(t) AS a, max(t) + 60 AS z, sum(e) AS gone FROM (SELECT *, t - 60 * row_number() OVER (PARTITION BY router ORDER BY t) AS g FROM ("+rows+")) GROUP BY router, g ORDER BY z - a DESC, router, a LIMIT "+itoa(few), a,
		proto.Results{{Name: "router", Data: &id}, {Name: "a", Data: &from}, {Name: "z", Data: &to}, {Name: "gone", Data: &left}}, func(n int) error {
			for i := range n {
				router := id.Row(i)
				what, why := "can be missing", "The router does not measure all that comes in there."
				if left.Row(i) == 0 && slices.Contains(asked, router) {
					what, why = "is missing", "The router reports nothing that leaves by its LANs."
				}
				notes = append(notes, fmt.Sprintf("What %s got from the Internet by %s %s %s. %s", qu.ix.ref("site", qu.ix.siteOfRouter(router)).Name, qu.ix.ref("router", router).Name,
					qu.between(max(from.Row(i)*1000, p.from), min(to.Row(i)*1000, p.to)), what, why))
			}
			return nil
		})
	return notes, err
}

// mute names the LANs of which a router reports nothing that leaves by them, where the settings ask for that. The coverage does not show it: nobody
// knows how much is missing. The collector says it of now, so a time before that has no note.
func (q *Querier) mute(ctx context.Context, qu *question, r covRows, p *period) (notes []string, err error) {
	routers := qu.ownRouters(r, (*model.Interface).Leaving)
	if len(routers) == 0 {
		return nil, nil
	}
	a := &args{}
	var id proto.ColUInt32
	ports := new(proto.ColUInt32).Array()
	err = q.ask(ctx, "SELECT router, arrayDistinct(arrayFlatten(groupArray(JSONExtract(state, 'not_leaving', 'Array(UInt32)')))) AS ports FROM "+RouterStates+" WHERE live AND router IN "+a.ids(routers)+" AND JSONExtractInt(state, 'not_leaving_since') BETWEEN 1 AND "+a.number(p.to/1000)+
		" GROUP BY router ORDER BY router LIMIT "+itoa(few), a, proto.Results{{Name: "router", Data: &id}, {Name: "ports", Data: ports}}, func(n int) error {
		for i := range n {
			var names []string
			for _, port := range ports.Row(i) {
				if x := qu.ix.interfaces[port]; x != nil && x.Router == id.Row(i) && x.Role == model.RoleHosts && !x.Leaving() {
					names = append(names, x.Name)
				}
			}
			if len(names) > 0 {
				notes = append(notes, fmt.Sprintf("%s reports nothing that leaves by %s. What the Internet sends there is in no total, and nobody knows how much it is.", qu.ix.ref("router", id.Row(i)).Name, format.Some(names, few)))
			}
		}
		return nil
	})
	return notes, err
}
