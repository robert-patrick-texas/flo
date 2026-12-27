package query

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// A graph of hosts asks what no Query can say: what a host shares with each of its neighbors, whichever of the two the selection
// is about, and whatever interface the traffic passed. So it reads the records with the selection as it is, and near, far, in and
// out play no part in the amounts.

// Shared is what two hosts have with each other, or all that a host has.
type Shared struct {
	Address, Name     string
	Site              apitypes.Ref // where most of the traffic was
	App               apitypes.Ref // with most of the bytes
	Slot              int64        // its color
	Sent, Received    float64      // by the host that was asked for
	Started, Answered float64      // the bytes of what that host started, and of what the other one did. Nobody knows of the rest
}

// Neighbors are a host with those that it shares the most traffic with, the largest first.
type Neighbors struct {
	Shared        // all that the host has in the selection
	Count   int64 // of all its neighbors
	Largest []Shared
}

// NeighborsQuery asks about some hosts at once: what two of them share is with both.
type NeighborsQuery struct {
	View      apitypes.QueryView
	Hosts     []netip.Addr
	Limit     int // neighbors of each host
	Selection []model.Term
	Search    string
	Time      model.TimeRange
}

// Neighbors gives the hosts in the order of the question. It reads the records once for all of them.
func (q *Querier) Neighbors(ctx context.Context, v model.Viewer, in NeighborsQuery) ([]Neighbors, model.Info, error) {
	begin := time.Now()
	var info model.Info
	qu, err := q.question(ctx, v, model.Question{View: in.View}, in.Selection, in.Search)
	if err != nil {
		return nil, info, err
	}
	if err := qu.prepare(); err != nil {
		return nil, info, err
	}
	qu.joined = qu.chosen != nil && len(qu.chosen.routers) > 1 // as in Conversations
	settled := model.Settled(q.o.Clock.Now())
	from, to, err := model.Resolve(in.Time, settled, q.o.Zone())
	if err != nil {
		return nil, info, err
	}
	p := &period{from: from.UnixMilli(), to: max(from.UnixMilli(), min(to.UnixMilli(), settled.UnixMilli()))}
	out := make([]Neighbors, len(in.Hosts))
	for i, a := range in.Hosts {
		out[i].Address, out[i].Name = a.String(), a.String()
	}
	err = q.gated(ctx, v, 0, func(ctx context.Context) error {
		k, err := q.horizon(ctx)
		if err != nil {
			return err
		}
		(&listing{qu: qu, p: p}).keep(k)
		if err := q.cover(ctx, qu.allOf(in.Hosts), p); err != nil {
			return err
		}
		info = q.info(qu.ix, p, k)
		if p.from == p.to {
			return nil
		}
		return q.neighbors(ctx, qu, p, in, out)
	})
	info.TookMs = time.Since(begin).Milliseconds()
	return out, info, err
}

// allOf is the question whose coverage the answer has: of everything that the hosts take part in. The selection only narrows that.
// A host at no site of the enterprise can have traffic with every site, so there the selection says more.
func (q *question) allOf(hosts []netip.Addr) *question {
	if slices.ContainsFunc(hosts, func(a netip.Addr) bool { f, _ := q.ix.factsOf(a); return q.ix.sites[f.Site] == nil }) {
		return q
	}
	all := *q
	all.terms = []term{{field: "host", end: "near", addrs: hosts}}
	return &all
}

// neighborsSQL has a row for each of the largest neighbors of each host. Every row has the sums of all neighbors of its host too.
func (q *question) neighborsSQL(a *args, p *period, ask NeighborsQuery) string {
	b := &builder{q: q, a: a, t: flow, p: p, once: true}
	with, where := b.whole()
	hosts := a.addresses(ask.Hosts)
	columns := []string{"src_addr AS s", "dst_addr AS t", "toUInt32(src_site) AS s_site", "toUInt32(dst_site) AS t_site", "toUInt32(category) AS app", "toUInt8(initiator) AS st", part("bytes") + " AS b"}
	records := b.frame(with, strings.Join(columns, ", "), and(where, or(in("src_addr", hosts), in("dst_addr", hosts))))
	const each = "SELECT s, t, s_site, t_site, app, st, sum(b) AS b FROM "
	// Seen from each end that was asked for: this host, the other one, the site of each, who of the two started it, and who sent it.
	sent := "(s, t, s_site, t_site, st, toUInt8(1))"
	received := "(t, s, t_site, s_site, toUInt8(multiIf(st = 1, 2, st = 2, 1, 3)), toUInt8(0))"
	ends := "SELECT arrayJoin(arrayFilter(x -> has(" + hosts + ", x.1), if(s = t, [" + sent + "], [" + sent + ", " + received + "]))) AS e, app, b FROM (" + each + "(" + records + ") GROUP BY s, t, s_site, t_site, app, st)"
	pairs := "SELECT e.1 AS host, e.2 AS peer, sumIf(b, e.6 = 1) AS o, sumIf(b, e.6 = 0) AS i, sumIf(b, e.5 = 1) AS mine, sumIf(b, e.5 = 2) AS theirs, " +
		"sumMap([e.3], [b]) AS homes, sumMap([e.4], [b]) AS sites, sumMap([app], [b]) AS apps FROM (" + ends + ") GROUP BY host, peer"
	const w = " OVER (PARTITION BY host)"
	all := "SELECT *, row_number() OVER (PARTITION BY host ORDER BY o + i DESC, peer) AS n, count()" + w + " AS peers, sum(o)" + w + " AS all_o, sum(i)" + w + " AS all_i, sum(mine)" + w + " AS all_mine, sum(theirs)" + w + " AS all_theirs, " +
		"sumMap(homes.1, homes.2)" + w + " AS home FROM (" + pairs + ")"
	top := func(sums string) string { return "arrayReduce('argMax', " + sums + ".1, " + sums + ".2)" }
	return "SELECT host, peer, " + top("home") + " AS at, " + top("sites") + " AS site, " + top("apps") + " AS app, o, i, mine, theirs, toUInt64(peers) AS count, all_o, all_i, all_mine, all_theirs FROM (" + all +
		") WHERE n <= " + itoa(ask.Limit) + " ORDER BY host, n"
}

// neighbors fills out, which has the hosts already.
func (q *Querier) neighbors(ctx context.Context, qu *question, p *period, in NeighborsQuery, out []Neighbors) error {
	a := &args{}
	var host, peer proto.ColIPv6
	var at, site, app proto.ColUInt32
	numbers := []string{"o", "i", "mine", "theirs", "count", "all_o", "all_i", "all_mine", "all_theirs"}
	sums := make([]proto.ColUInt64, len(numbers))
	result := proto.Results{{Name: "host", Data: &host}, {Name: "peer", Data: &peer}, {Name: "at", Data: &at}, {Name: "site", Data: &site}, {Name: "app", Data: &app}}
	for i, n := range numbers {
		result = append(result, proto.ResultColumn{Name: n, Data: &sums[i]})
	}
	addrs := slices.Clone(in.Hosts)
	err := q.ask(ctx, qu.neighborsSQL(a, p, in), a, result, func(rows int) error {
		for r := range rows {
			n := func(i int) float64 { return float64(sums[i].Row(r)) }
			own := &out[slices.Index(in.Hosts, netip.AddrFrom16(host.Row(r)).Unmap())]
			own.Count, own.Site = int64(sums[4].Row(r)), qu.ix.ref("site", at.Row(r))
			own.Sent, own.Received, own.Started, own.Answered = n(5), n(6), n(7), n(8)
			other := netip.AddrFrom16(peer.Row(r)).Unmap()
			s := Shared{Address: other.String(), Name: other.String(), Site: qu.ix.ref("site", site.Row(r)), App: qu.ix.ref("category", app.Row(r)), Sent: n(0), Received: n(1), Started: n(2), Answered: n(3)}
			if c := qu.ix.categories[app.Row(r)]; c != nil {
				s.Slot = int64(c.Slot)
			}
			own.Largest, addrs = append(own.Largest, s), append(addrs, other)
		}
		return nil
	})
	if err != nil {
		return err
	}
	names, _ := q.lookup(ctx, addrs, nil)
	name := func(s *Shared) {
		if n := names[address(s.Address)]; n != "" {
			s.Name = n
		}
	}
	for i := range out {
		name(&out[i].Shared)
		for k := range out[i].Largest {
			name(&out[i].Largest[k])
		}
	}
	return nil
}
