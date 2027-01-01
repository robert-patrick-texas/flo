package query

import (
	"cmp"
	"context"
	"slices"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/insight/path"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// byFirewall is the part of a direction that passed the firewall of a site, or with the site 0 what no router at a firewall saw.
type byFirewall struct {
	site  uint32
	bytes uint64
	way   path.Way
}

// maxGates is how many gateways a way shows: contract/openapi/path.yaml.
const maxGates = 20

// divide finds the way by each gateway, where the traffic passed the firewalls of several sites. A record at another router names no gateway. So each
// conversation goes by those that saw it: a router at one of these sites was on the way to that one, and what the others saw is divided as the
// gateways shared it. A conversation that none of them saw is a way of its own, "Not seen": else the page hides its routers.
func (t *trail) divide(ctx context.Context) error {
	facing, sites := t.qu.ix.firewalls().interfaces, map[uint32]bool{}
	for _, s := range t.sights {
		if facing[s.In.ID] || facing[s.Out.ID] {
			sites[t.qu.ix.siteOfRouter(s.Router)] = true
		}
	}
	if len(sites) < 2 {
		return nil
	}
	a := &args{}
	b := &builder{q: t.qu, a: a, t: flow, p: t.p}
	// seen has the records of a conversation in one direction: its sight, its gateway or 0, the site of its router, its bytes, and whether it entered there.
	talks := "SELECT groupArray((" + sightKey + ", gate, place, b, entered)) AS seen, arrayDistinct(arrayFilter(x -> x != 0, seen.2)) AS gates, arrayMap(g -> (g, arraySum(x -> if(x.2 = g, x.4, 0), seen)), gates) AS shares FROM " +
		t.sightsOf(a, b, b.gateway()+" AS gate", b.lead("router", t.qu.ix.routerSites())+" AS place", "cityHash64(src_addr, dst_addr, src_port, dst_port, protocol) AS talk") + " GROUP BY d, talk"
	// others are the gateways at another site than the router.
	each := "SELECT x.1 AS sight, x.2 AS gate, x.3 AS place, x.4 AS n, x.5 AS counts, gates, arrayFilter(o -> o.1 != place, shares) AS others FROM (" + talks + ") ARRAY JOIN seen AS x"
	parts := "SELECT sight, gate != 0 OR empty(gates) AND counts AS whole, multiIf(gate != 0 OR empty(gates), [(gate, n)], has(gates, place) AND (place NOT IN " + a.ids(slices.Concat(t.from, t.to)) + " OR empty(others)), [(place, n)], length(others) = 1, [(others[1].1, n)], " +
		"arrayMap(x -> (x.1, toUInt64(intDiv(toUInt128(n) * x.2, arraySum(o -> o.2, others)))), others)) AS list FROM (" + each + ")"
	var sight, bytes, passed proto.ColUInt64
	var by proto.ColUInt32
	type key struct {
		way  model.Direction
		site uint32
	}
	found, through := map[key][]path.Sight{}, map[key]uint64{}
	err := t.q.ask(ctx, "SELECT sight, x.1 AS by_gate, sum(x.2) AS bytes_all, sumIf(x.2, whole) AS passed FROM ("+parts+") ARRAY JOIN list AS x GROUP BY sight, by_gate HAVING bytes_all > 0 ORDER BY sight, by_gate", a,
		proto.Results{{Name: "sight", Data: &sight}, {Name: "by_gate", Data: &by}, {Name: "bytes_all", Data: &bytes}, {Name: "passed", Data: &passed}}, func(count int) error {
			for i := range count {
				if x, ok := t.sights[sight.Row(i)]; ok {
					k := key{x.way, by.Row(i)}
					x.Bytes = bytes.Row(i)
					found[k] = append(found[k], x.Sight)
					through[k] += passed.Row(i)
				}
			}
			return nil
		})
	for k, list := range found {
		from, to := t.from, t.to
		if k.way == model.In {
			from, to = to, from
		}
		g := byFirewall{k.site, through[k], t.net.Way(list, from, to)}
		for _, h := range g.way.Hops { // the router where it entered can be silent
			if g.site == 0 {
				g.bytes = max(g.bytes, h.Bytes)
			}
		}
		t.gates[k.way] = append(t.gates[k.way], g)
	}
	return err
}

// gateways names them, the one with the most traffic first. One alone is the way itself.
func (t *trail) gateways(d model.Direction, only path.Only) []apitypes.PathGateway {
	list, all := t.gates[d], uint64(0)
	for _, g := range list {
		all += g.bytes
	}
	// Two routers cut one transfer at other moments, so a hundredth that no firewall saw says nothing.
	list = slices.DeleteFunc(list, func(g byFirewall) bool { return g.site == 0 && g.bytes < all/100 })
	if len(list) < 2 {
		return nil
	}
	slices.SortFunc(list, func(a, b byFirewall) int { return cmp.Or(cmp.Compare(b.bytes, a.bytes), cmp.Compare(a.site, b.site)) })
	var out []apitypes.PathGateway
	for _, g := range list[:min(len(list), maxGates)] {
		name, detail := t.qu.ix.name("gateway", g.site)
		out = append(out, apitypes.PathGateway{Gateway: apitypes.Ref{Kind: "site", Id: itoa(g.site), Name: name, Detail: detail}, Bytes: float64(g.bytes), Share: float64(g.bytes) / float64(max(all, 1)), Hops: t.qu.ix.hops(g.way, d, only)})
	}
	return out
}
