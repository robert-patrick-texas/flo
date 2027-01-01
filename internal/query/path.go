package query

import (
	"context"
	"maps"
	"math"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/insight/path"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Limits of a path. contract/openapi/path.yaml has maxChanges too.
const (
	maxSights  = 1000 // pairs of interfaces and next hops, those with the most traffic
	maxSteps   = 300  // of time, to find when a route changed. A day has steps of 5 minutes
	maxChanges = 50
)

// trail is one question about a path on its way.
type trail struct {
	q        *Querier
	qu       *question
	p        *period
	from, to []uint32 // sites of the near and the far end. None: it is outside
	place    bool     // an end is a site, so the traffic of many hosts is in it
	net      *path.Network
	ways     [3]path.Way       // by model.Direction
	whole    *period           // from the first record on
	cells    cells             // its steps
	steps    [3][]path.Step    // by model.Direction
	sights   map[uint64]oneWay // of both ways, by their sightKey
	gates    [3][]byFirewall   // by model.Direction
}

// Path gives the routers that saw the traffic between two ends, each way in its order, and when a route changed.
func (q *Querier) Path(ctx context.Context, v model.Viewer, in apitypes.PathQuery) (*apitypes.PathAnswer, error) {
	begin := time.Now()
	t, err := q.trail(ctx, v, in)
	if err != nil {
		return nil, err
	}
	out := &apitypes.PathAnswer{Changes: []apitypes.PathChange{}}
	err = q.gated(ctx, v, 0, func(ctx context.Context) error {
		k, err := q.passing(ctx, t.qu, t.p)
		if err != nil {
			return err
		}
		t.part()
		// Each of the two reads all records of the traffic. So they go side by side.
		err = Together(ctx, t.walk, func(ctx context.Context) error {
			if err := t.follow(ctx); err != nil {
				return err
			}
			return t.doubt(ctx)
		})
		if err != nil {
			return err
		}
		differ, only := path.Differ(t.steps[model.Out], t.steps[model.In])
		out.Differ, out.Out, out.In, out.ByGateway = differ, t.way(model.Out, only), t.way(model.In, only), t.severalGates()
		out.Changes, out.SettlesSeconds = t.changes(), path.Settled*t.cells.step/1000
		out.Info = q.info(t.qu.ix, t.p, k)
		return nil
	})
	if err != nil {
		return nil, err
	}
	out.Info.TookMs = time.Since(begin).Milliseconds()
	return out, nil
}

// trail checks a PathQuery.
func (q *Querier) trail(ctx context.Context, v model.Viewer, in apitypes.PathQuery) (*trail, error) {
	if in.Direction != "" && in.Direction != apitypes.PathQueryDirectionBoth {
		return nil, apitypes.Invalid("A path always shows both ways.", "Leave direction out.")
	}
	ends := PathEnds(&in)
	terms := append(ends[:], in.Selection...)
	qu, p, err := q.passage(ctx, v, terms, in.Search, in.Time)
	if err != nil {
		return nil, err
	}
	if a, b := qu.terms[0], qu.terms[1]; a.field == b.field && slices.Equal(a.ids, b.ids) && slices.Equal(a.addrs, b.addrs) && slices.Equal(a.prefixes, b.prefixes) {
		return nil, apitypes.NotPossible("Both ends are the same.", "Choose two sites, or two hosts.")
	}
	return &trail{sights: map[uint64]oneWay{}, q: q, qu: qu, p: p, from: qu.sitesOf("near"), to: qu.sitesOf("far"), place: ends[0].Field == "near.site" || ends[1].Field == "far.site", net: path.New(qu.ix.s)}, nil
}

// PathEnds are the two ends as terms of a selection: a site by its ID, or a host.
func PathEnds(in *apitypes.PathQuery) [2]model.Term {
	end := func(name, value string) model.Term {
		if id, ok := strings.CutPrefix(value, "site/"); ok {
			return model.Term{Field: name + ".site", Values: []string{id}}
		}
		return model.Term{Field: name + ".address", Values: []string{value}}
	}
	return [2]model.Term{end("near", in.Near), end("far", in.Far)}
}

// passage makes the question about what every router saw, whatever its mark, and its period. As every question with an amount, it
// ends with the newest full minute.
func (q *Querier) passage(ctx context.Context, v model.Viewer, terms []model.Term, search string, when model.TimeRange) (*question, *period, error) {
	qu, err := q.question(ctx, v, model.Question{View: apitypes.QueryViewCounted}, terms, search)
	if err != nil {
		return nil, nil, err
	}
	for _, t := range qu.terms {
		switch t.field {
		case "router", "interface", "circuit", "carrier", "role":
			return nil, nil, apitypes.NotPossible("A path shows every router that saw the traffic, so it cannot be held to one.", "Take the "+t.field+" out of the selection.")
		}
	}
	qu.every = true
	if err := qu.prepare(); err != nil {
		return nil, nil, err
	}
	from, to, err := model.Resolve(when, model.Settled(q.o.Clock.Now()), q.o.Zone())
	if err != nil {
		return nil, nil, err
	}
	return qu, &period{from: from.UnixMilli(), to: q.settled(from, to).UnixMilli()}, nil
}

// passing fits the period to what the records still hold.
func (q *Querier) passing(ctx context.Context, qu *question, p *period) (*kept, error) {
	k, err := q.horizon(ctx)
	if err != nil {
		return nil, err
	}
	qu.renumber(max(p.from, k.begin))
	*p = *qu.plan(k, time.UnixMilli(p.from), time.UnixMilli(p.to))
	if p.first = k.begin; k.begin == 0 {
		p.first = p.to
	}
	return k, nil
}

// passed is SQL that gives the records of a question, cut to the period, or to each cell of s. s.more names the columns. Left out
// is what a router metered on leaving: it has the same packets twice.
//
// inside also leaves out what was seen outside the firewall on its way from or to the Internet. Most of it has the address of the
// firewall there, so it belongs to the site of the firewall and nobody can tell whose traffic it is. The rest alone would show the
// routers there with a part of the traffic, and with more of one direction than of the other.
func (qu *question) passed(a *args, p *period, s shape, inside bool) string {
	ok := "mark != " + itoa(model.Extra)
	if inside {
		var ports []uint32
		for i := range qu.ix.s.Interfaces {
			if x := &qu.ix.s.Interfaces[i]; x.Role == model.RoleOutside {
				ports = append(ports, x.ID)
			}
		}
		b := &builder{q: qu, a: a, t: flow, p: p}
		ends := " IN (src_scope, dst_scope)"
		ok += " AND NOT (" + itoa(model.ScopeInternet) + ends + " AND (" + itoa(model.ScopeFirewallNAT) + ends + " OR mark = " + itoa(model.Outside) + " OR " + in("("+b.lineAt("out_if")+")", a.ids(ports)) + "))"
	}
	s.more = append(s.more, "router", "("+ok+") AS ok")
	return "(" + strings.Join(qu.selects(a, p, s), " UNION ALL ") + ") WHERE ok"
}

// oneWay is what one router saw of one direction.
type oneWay struct {
	path.Sight
	way model.Direction
}

// sightColumns read what the routers saw, a row for each pair of interfaces and next hop.
type sightColumns struct {
	way, counted proto.ColUInt8
	n            [5]proto.ColUInt32
	next         proto.ColIPv6
	bytes, key   proto.ColUInt64
}

func (c *sightColumns) result() proto.Results {
	return proto.Results{{Name: "d", Data: &c.way}, {Name: "router", Data: &c.n[0]}, {Name: "in_id", Data: &c.n[1]}, {Name: "in_index", Data: &c.n[2]}, {Name: "out_id", Data: &c.n[3]}, {Name: "out_index", Data: &c.n[4]},
		{Name: "next_hop", Data: &c.next}, {Name: "counted", Data: &c.counted}, {Name: "bytes_all", Data: &c.bytes}, {Name: "sight", Data: &c.key}}
}

func (c *sightColumns) sight(i int) path.Sight {
	return path.Sight{Router: c.n[0].Row(i), In: path.Port{ID: c.n[1].Row(i), Index: c.n[2].Row(i)}, Out: path.Port{ID: c.n[3].Row(i), Index: c.n[4].Row(i)},
		Next: netip.AddrFrom16(c.next.Row(i)).Unmap(), Bytes: c.bytes.Row(i), Counted: c.counted.Row(i) == 1}
}

// sightKeys are the columns that make one row.
const sightKeys = "d, router, in_id, in_index, out_id, out_index, next_hop"

// sightKey is one number for them.
const sightKey = "cityHash64(" + sightKeys + ")"

// sightsOf is SQL that gives the records with these columns.
func (t *trail) sightsOf(a *args, b *builder, more ...string) string {
	list := []string{"mark = " + itoa(model.Counted) + " AS entered", "next_hop", "in_if", "out_if", b.lineAt("in_if") + " AS in_id", b.lineAt("out_if") + " AS out_id", "toUInt32(if(in_id = 0, in_if, 0)) AS in_index", "toUInt32(if(out_id = 0, out_if, 0)) AS out_index"}
	return t.qu.passed(a, t.p, shape{more: append(list, more...)}, t.place)
}

// follow asks which interfaces saw the traffic, and puts them in order.
func (t *trail) follow(ctx context.Context) error {
	a := &args{}
	b := &builder{q: t.qu, a: a, t: flow, p: t.p}
	sql := "SELECT " + sightKeys + ", toUInt8(max(entered)) AS counted, sum(b) AS bytes_all, " + sightKey + " AS sight FROM " + t.sightsOf(a, b) + " GROUP BY " + sightKeys + " HAVING bytes_all > 0 ORDER BY bytes_all DESC, " + sightKeys + " LIMIT " + itoa(maxSights+1)
	var c sightColumns
	sights := [3][]path.Sight{}
	rows := 0
	err := t.q.ask(ctx, sql, a, c.result(), func(count int) error {
		for i := range count {
			if rows++; rows > maxSights {
				t.p.notes = append(t.p.notes, "More than "+itoa(maxSights)+" pairs of interfaces saw this traffic. Those with the least are left out.")
				break
			}
			d, x := c.way.Row(i), c.sight(i)
			sights[d] = append(sights[d], x)
			t.sights[c.key.Row(i)] = oneWay{x, model.Direction(d)}
		}
		return nil
	})
	if err != nil {
		return err
	}
	t.ways[model.Out], t.ways[model.In] = t.net.Way(sights[model.Out], t.from, t.to), t.net.Way(sights[model.In], t.to, t.from)
	return nil
}

// cover reads how complete the answer is: from the routers that saw the traffic, and from all of both sites. It gives all routers that
// can have been on the way, and those that do not report all that arrives.
func (t *trail) cover(ctx context.Context) (all, blind []uint32, err error) {
	ix, set, others := t.qu.ix, map[uint32]bool{}, map[uint32]bool{}
	ends := slices.Concat(t.from, t.to)
	for _, id := range ends {
		if s := ix.sites[id]; s != nil {
			ends = append(ends, s.Gateways...) // its traffic crosses the routers there
		}
	}
	for _, w := range t.ways {
		for _, h := range w.Hops {
			set[h.Router] = true
		}
	}
	for i := range ix.s.Routers {
		switch r := &ix.s.Routers[i]; {
		case r.Retired || set[r.ID]:
		case slices.Contains(ends, r.Site):
			set[r.ID] = true
		case slices.Contains(ix.centers, r.Site):
			others[r.ID] = true
		}
	}
	qu := t.q.routersOf(t.qu, set)
	if err := t.q.cover(ctx, qu, t.p); err != nil {
		return nil, nil, err
	}
	now, rest := model.Settled(t.q.o.Clock.Now()).UnixMilli(), covRows{routers: sorted(others)}
	away, err := t.q.gone(ctx, qu, rest, t.p, now)
	if err != nil {
		return nil, nil, err
	}
	if len(away.silent) > 0 {
		var names []string
		for _, s := range away.silent {
			if !slices.Contains(names, s.Router.Name) {
				names = append(names, s.Router.Name)
			}
		}
		t.p.cov.lacks("A router on the way can be missing: " + format.Some(names, few) + " sent nothing for a part of this period.")
	}
	for _, note := range slices.Concat(away.before(qu), away.late(qu, t.p, now)) {
		t.p.cov.lacks(note)
	}
	maps.Copy(set, others)
	blind, err = t.q.blind(ctx, t.q.routersOf(t.qu, set), t.p)
	return sorted(set), blind, err
}

// routersOf is a question about what some routers saw. The coverage of a path is theirs.
func (q *Querier) routersOf(qu *question, set map[uint32]bool) *question {
	return &question{ix: qu.ix, reader: qu.reader, view: apitypes.QueryViewInterface, zone: qu.zone, notes: qu.notes, chosen: &chosen{routers: set}}
}

// note adds one. When there are as many as an answer can have, it takes the place of the last one.
func (c *coverage) note(text string) {
	c.out.Notes = append(slices.Clone(c.out.Notes[:min(len(c.out.Notes), maxNotes-1)]), text)
}

// lacks says that something is missing, and what.
func (c *coverage) lacks(note string) {
	c.note(note)
	if c.out.Status == apitypes.CoverageStatusComplete {
		c.out.Status = apitypes.CoverageStatusIncomplete
	}
}

// blind gives the routers that sent traffic on in some minute of the period without a record of its arrival. Such a router can be in
// one way of a path and not in the other, and both took it.
func (q *Querier) blind(ctx context.Context, qu *question, p *period) ([]uint32, error) {
	a := &args{}
	var id proto.ColUInt32
	var out []uint32
	err := q.ask(ctx, "SELECT router FROM router_1m FINAL WHERE "+p.minutes(a)+" AND unmetered AND router IN "+a.ids(sorted(qu.chosen.routers))+" GROUP BY router ORDER BY router", a, proto.Results{{Name: "router", Data: &id}}, func(n int) error {
		for i := range n {
			out = append(out, id.Row(i))
		}
		return nil
	})
	if err == nil && len(out) > 0 {
		var names []string
		for _, id := range out {
			names = append(names, qu.ix.ref("router", id).Name)
		}
		p.cov.lacks("Not every interface of " + format.Some(names, few) + " reports what arrives. Where such a router is in one way only, that proves nothing.")
	}
	return out, err
}

// way names what one direction crossed. only are the routers that the other one does not have, or hardly.
func (t *trail) way(d model.Direction, only path.Only) apitypes.PathWay {
	ix, w, mine := t.qu.ix, t.ways[d], only.Out
	if d == model.In {
		mine = only.In
	}
	out := apitypes.PathWay{Hops: []apitypes.Hop{}, Inferred: w.Inferred}
	firewall := false
	for _, h := range w.Hops {
		x, alone := ix.hop(h), slices.Contains(mine, h.Router)
		out.Hops = append(out.Hops, apitypes.Hop{Router: x.Router, Site: x.Site, InInterface: x.InInterface, OutInterface: x.OutInterface, Bytes: x.Bytes, Share: x.Share, Sure: x.Sure, Beside: x.Beside,
			Only: alone, Little: alone && slices.Contains(only.Little, h.Router)})
		for _, p := range []path.Port{h.In, h.Out} {
			firewall = firewall || ix.interfaces[p.ID] != nil && ix.interfaces[p.ID].Role == model.RoleFirewall
		}
	}
	if firewall && (len(t.from) == 0 || len(t.to) == 0) {
		out.Inferred += " Outside the firewall addresses are translated, so a router there can be missing."
	}
	return out
}

func (ix *index) hop(h path.Hop) apitypes.GatewayHop {
	return apitypes.GatewayHop{Router: ix.ref("router", h.Router), Site: ix.ref("site", ix.siteOfRouter(h.Router)), InInterface: ix.portOf(h.Router, h.In), OutInterface: ix.portOf(h.Router, h.Out),
		Bytes: float64(h.Bytes), Share: h.Share, Sure: h.Sure, Beside: h.Beside}
}

func (ix *index) portOf(router uint32, p path.Port) apitypes.Ref {
	if x := ix.interfaces[p.ID]; x != nil {
		return apitypes.Ref{Kind: "interface", Id: itoa(x.ID), Name: x.Name, Detail: x.Description}
	}
	return ix.port(router, p.Index, math.MinInt64) // at no time did the settings know it
}
