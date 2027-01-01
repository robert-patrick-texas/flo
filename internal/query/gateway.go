package query

import (
	"context"
	"net/netip"
	"slices"
	"strings"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// The gateway: contract/query.md. What comes in counts at the firewall, so its record names the gateway. What goes out counts where it entered the
// network, and that record does not say by which firewall it left. The router there has a record of the same conversation, which counts nothing.
// So a question by gateway reads both, and divides what each conversation counted among the gateways that saw it.

// maxSeenAs is how many addresses one gateway shows: contract/openapi/query.yaml.
const maxSeenAs = 5

func gatewayAt(keys []column) int {
	return slices.IndexFunc(keys, func(c column) bool { return c.field == "gateway" })
}

// firewalls are the interfaces that face one, and their routers.
func (ix *index) firewalls() *chosen {
	c := &chosen{interfaces: map[uint32]bool{}, routers: map[uint32]bool{}}
	for i := range ix.s.Interfaces {
		if x := &ix.s.Interfaces[i]; x.Role == model.RoleFirewall {
			c.interfaces[x.ID], c.routers[x.Router] = true, true
		}
	}
	return c
}

// leftByFirewall is the condition that a record goes outside by an interface that faces a firewall.
func (b *builder) leftByFirewall() string {
	q, c := *b.q, b.q.ix.firewalls()
	if q.chosen = c; len(c.routers) == 0 {
		return "0"
	}
	x := *b
	x.q = &q
	return "src_scope != 5 AND dst_scope = 5 AND " + in("router", b.a.ids(sorted(c.routers))) + " AND " + x.lineAt("out_if") + " != 0"
}

// gateway is the site whose firewall a record shows, or 0.
func (b *builder) gateway() string {
	return "if(mark = 1 AND src_scope = 5 AND in_role = " + itoa(model.RoleFirewall) + " OR " + b.leftByFirewall() + ", " + b.lead("router", b.q.ix.routerSites()) + ", toUInt32(0))"
}

// byGateway gives the SELECT of a period where the column at is the gateway. The first gateway that a conversation left by gets what its router saw of
// it, but no more than was counted, then the next one, and "Not seen" gets the rest. So the rows add up to what was counted, a conversation that two
// gateways share is divided as they shared it, and one that passes two firewalls in a row counts for the first.
func (q *question) byGateway(a *args, p *period, s shape, at int) string {
	read := *q
	read.exits = true
	inner := s
	inner.more = []string{"if(src_scope = 5 OR dst_scope != 5, 0, cityHash64(src_addr, dst_addr, src_port, dst_port, protocol)) AS talk", "mark = 1 AS counts", "from_ms AS since"}
	var keep []string
	for i := range s.keys {
		if i != at {
			keep = append(keep, "k"+itoa(i))
		}
	}
	keep = append(keep, "d", "w")
	for name, there := range map[string]bool{"r": q.whole, "c": s.cells.step > 0, "h": q.hosts} {
		if there {
			keep = append(keep, name)
		}
	}
	slices.Sort(keep)
	kept, gate := strings.Join(keep, ", "), "k"+itoa(at)
	each := "SELECT " + kept + ", talk, " + gate + ", sumIf(b, counts) AS cb, sumIf(p, counts) AS cp, sumIf(f, counts) AS cf, sum(b) AS gb, sum(p) AS gp, sum(f) AS gf, min(since) AS first FROM (" +
		strings.Join(read.selects(a, p, inner), " UNION ALL ") + ") GROUP BY " + kept + ", talk, " + gate
	whole := "SELECT " + kept + ", sum(cb) AS tb, sum(cp) AS tp, sum(cf) AS tf, arraySort(groupArrayIf((first, " + gate + ", gb, gp, gf), " + gate + " != 0)) AS seen FROM (" + each +
		") GROUP BY " + kept + ", talk HAVING tb + tp + tf > 0"
	divided := func(total, part string) string {
		upTo := "arrayMap(x -> least(x, " + total + "), arrayCumSum(x -> x." + part + ", seen))"
		return "arrayMap((x, y) -> x - y, arrayPushBack(" + upTo + ", " + total + "), arrayPushFront(" + upTo + ", 0))"
	}
	return "SELECT " + kept + ", g.1 AS " + gate + ", toUInt64(g.2) AS b, toUInt64(g.3) AS p, toUInt64(g.4) AS f FROM (SELECT " + kept + ", arrayJoin(arrayZip(arrayPushBack(arrayMap(x -> x.2, seen), 0), " +
		divided("tb", "3") + ", " + divided("tp", "4") + ", " + divided("tf", "5") + ")) AS g FROM (" + whole + ")) WHERE b + p + f > 0"
}

// blindGateways says that a router at a firewall was silent: what left there is in the row "Not seen".
func (q *Querier) blindGateways(ctx context.Context, qu *question, p *period, now int64) error {
	routers := slices.DeleteFunc(sorted(qu.ix.firewalls().routers), func(id uint32) bool { r := qu.ix.routers[id]; return r == nil || r.Retired })
	if len(routers) == 0 {
		p.cov.lacks("No interface has the role firewall, so flo knows no gateway. Set the role under Admin, Interfaces.")
		return nil
	}
	away, err := q.gone(ctx, qu, covRows{routers: routers}, p, now)
	if err != nil || len(away.silent) == 0 {
		return err
	}
	var names []string
	for _, s := range away.silent {
		if !slices.Contains(names, s.Router.Name) {
			names = append(names, s.Router.Name)
		}
	}
	p.cov.lacks("A gateway can be missing: " + format.Some(names, few) + " sent nothing for a part of this period. What left there is in Not seen.")
	return nil
}

// aboutOutside says that a term is about the end outside, or about none. Outside the firewall the other end can have another address.
func (ix *index) aboutOutside(t term) bool {
	outside := func(a netip.Addr) bool { f, _ := ix.factsOf(a); return f.Scope.Outside() }
	switch t.field {
	case "app", "service", "protocol", "hour", "weekday", "provider", "as":
		return true
	case "host":
		return slices.ContainsFunc(t.addrs, outside)
	case "address":
		return slices.ContainsFunc(t.prefixes, func(p netip.Prefix) bool { return outside(p.Addr()) })
	case "range", "scope", "class", "group", "label", "organization":
		return t.end == "far"
	}
	return false
}

// seenAs adds the addresses that the outside sees for each gateway. The routers outside the firewall say it.
func (j *job) seenAs(ctx context.Context) error {
	at := gatewayAt(j.qu.by)
	if at < 0 || len(j.a.Rows) == 0 {
		return nil
	}
	out := question{ix: j.qu.ix, reader: j.qu.reader, view: apitypes.QueryViewOutside, zone: j.qu.zone, strangers: j.qu.strangers}
	for _, t := range j.qu.terms {
		if j.qu.ix.aboutOutside(t) {
			out.terms = append(out.terms, t)
		}
	}
	if err := out.prepare(); err != nil {
		return err
	}
	out.family = records
	a := &args{}
	b := &builder{q: &out, a: a, t: flow, p: j.periods[0]}
	parts := out.selects(a, j.periods[0], shape{more: []string{b.lead("router", out.ix.routerSites()) + " AS gate", "if(" + leaves + ", src_addr, dst_addr) AS ours", "if(" + leaves + ", src_scope, dst_scope) != 5 AS known"}})
	var gate proto.ColUInt32
	var addr proto.ColIPv6
	seen := map[string][]string{}
	err := j.q.ask(ctx, "SELECT gate, ours FROM ("+strings.Join(parts, " UNION ALL ")+") WHERE known GROUP BY gate, ours HAVING sum(b) > 0 ORDER BY gate, sum(b) DESC, ours LIMIT "+itoa(maxSeenAs)+" BY gate", a,
		proto.Results{{Name: "gate", Data: &gate}, {Name: "ours", Data: &addr}}, func(n int) error {
			for i := range n {
				id := itoa(gate.Row(i))
				seen[id] = append(seen[id], netip.AddrFrom16(addr.Row(i)).Unmap().String())
			}
			return nil
		})
	for _, r := range j.a.Rows {
		r.Key[at].SeenAs = seen[r.Key[at].Id]
	}
	return err
}
