package query

import (
	"cmp"
	"context"
	"math"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/insight/path"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Limits of a path. contract/openapi/path.yaml has maxChanges too.
const (
	maxSights  = 1000 // pairs of interfaces and next hops, those with the most traffic
	maxSteps   = 120  // of time, to find when a route changed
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
	ways     [3]path.Way // by model.Direction
	cells    cells
	silent   []apitypes.Silence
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
		if err := t.follow(ctx); err != nil {
			return err
		}
		blind, err := t.cover(ctx)
		if err != nil {
			return err
		}
		out.Differ = path.Differ(t.ways[model.Out], t.ways[model.In], blind)
		out.Out, out.In = t.way(model.Out), t.way(model.In)
		if out.Changes, err = t.changes(ctx); err != nil {
			return err
		}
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
	if strings.EqualFold(in.Near, in.Far) {
		return nil, apitypes.NotPossible("Both ends are the same.", "Choose two sites, or two hosts.")
	}
	ends := PathEnds(&in)
	terms := append(ends[:], in.Selection...)
	if in.Port > 0 {
		terms = append(terms, model.Term{Field: "port", Values: []string{strconv.FormatInt(in.Port, 10)}})
	}
	qu, p, err := q.passage(ctx, v, terms, in.Search, in.Time)
	if err != nil {
		return nil, err
	}
	return &trail{q: q, qu: qu, p: p, from: qu.sitesOf("near"), to: qu.sitesOf("far"), place: ends[0].Field == "near.site" || ends[1].Field == "far.site", net: path.New(qu.ix.s)}, nil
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
	full := model.Settled(q.o.Clock.Now())
	from, to, err := model.Resolve(when, full, q.o.Zone())
	if err != nil {
		return nil, nil, err
	}
	if from.After(full) {
		full = from
	}
	if to.After(full) {
		to = full
	}
	return qu, &period{from: from.UnixMilli(), to: to.UnixMilli()}, nil
}

// passing fits the period to what the records still hold.
func (q *Querier) passing(ctx context.Context, qu *question, p *period) (*kept, error) {
	k, err := q.horizon(ctx)
	if err != nil {
		return nil, err
	}
	qu.renumber(max(p.from, k.begin))
	*p = *qu.plan(k, time.UnixMilli(p.from), time.UnixMilli(p.to))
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

// follow asks which interfaces saw the traffic, and puts them in order.
func (t *trail) follow(ctx context.Context) error {
	a := &args{}
	b := &builder{q: t.qu, a: a, t: flow, p: t.p}
	from := t.qu.passed(a, t.p, shape{more: []string{"mark = " + itoa(model.Counted) + " AS entered", "next_hop", "in_if", "out_if", b.lineAt("in_if") + " AS in_id", b.lineAt("out_if") + " AS out_id"}}, t.place)
	sql := "SELECT d, router, in_id, toUInt32(if(in_id = 0, in_if, 0)) AS in_index, out_id, toUInt32(if(out_id = 0, out_if, 0)) AS out_index, next_hop, toUInt8(max(entered)) AS counted, sum(b) AS bytes_all FROM " + from +
		" GROUP BY d, router, in_id, in_index, out_id, out_index, next_hop HAVING bytes_all > 0 ORDER BY bytes_all DESC, d, router, in_id, in_index, out_id, out_index, next_hop LIMIT " + itoa(maxSights+1)
	var way, counted proto.ColUInt8
	n := make([]proto.ColUInt32, 5)
	var next proto.ColIPv6
	var bytes proto.ColUInt64
	sights := [3][]path.Sight{}
	rows := 0
	err := t.q.ask(ctx, sql, a, proto.Results{{Name: "d", Data: &way}, {Name: "router", Data: &n[0]}, {Name: "in_id", Data: &n[1]}, {Name: "in_index", Data: &n[2]}, {Name: "out_id", Data: &n[3]}, {Name: "out_index", Data: &n[4]},
		{Name: "next_hop", Data: &next}, {Name: "counted", Data: &counted}, {Name: "bytes_all", Data: &bytes}}, func(count int) error {
		for i := range count {
			if rows++; rows > maxSights {
				t.p.notes = append(t.p.notes, "More than "+itoa(maxSights)+" pairs of interfaces saw this traffic. Those with the least are left out.")
				break
			}
			d := way.Row(i)
			sights[d] = append(sights[d], path.Sight{Router: n[0].Row(i), In: path.Port{ID: n[1].Row(i), Index: n[2].Row(i)}, Out: path.Port{ID: n[3].Row(i), Index: n[4].Row(i)},
				Next: netip.AddrFrom16(next.Row(i)).Unmap(), Bytes: bytes.Row(i), Counted: counted.Row(i) == 1})
		}
		return nil
	})
	t.ways[model.Out], t.ways[model.In] = t.net.Way(sights[model.Out], t.from, t.to), t.net.Way(sights[model.In], t.to, t.from)
	return err
}

// cover reads how complete the answer is: from the routers that saw the traffic, and from all of both sites. It gives those that do
// not report all that arrives.
func (t *trail) cover(ctx context.Context) (blind []uint32, err error) {
	ix, set, others := t.qu.ix, map[uint32]bool{}, map[uint32]bool{}
	for _, w := range t.ways {
		for _, h := range w.Hops {
			set[h.Router] = true
		}
	}
	for i := range ix.s.Routers {
		switch r := &ix.s.Routers[i]; {
		case r.Retired || set[r.ID]:
		case slices.Contains(t.from, r.Site) || slices.Contains(t.to, r.Site):
			set[r.ID] = true
		case slices.Contains(ix.centers, r.Site):
			others[r.ID] = true
		}
	}
	qu := t.q.routersOf(t.qu, set)
	if err := t.q.cover(ctx, qu, t.p); err != nil {
		return nil, err
	}
	now := model.Settled(t.q.o.Clock.Now()).UnixMilli()
	away, _, err := t.q.silent(ctx, qu, covRows{routers: sorted(others)}, t.p, now)
	if err != nil {
		return nil, err
	}
	t.silent = slices.Concat(t.p.cov.out.Silent, away)
	if len(away) > 0 {
		var names []string
		for _, s := range away {
			if !slices.Contains(names, s.Router.Name) {
				names = append(names, s.Router.Name)
			}
		}
		t.p.cov.lacks("A router on the way can be missing: " + some(names, len(names)) + " sent nothing for a part of this period.")
	}
	return t.q.blind(ctx, qu, t.p)
}

// routersOf is a question about what some routers saw. The coverage of a path is theirs.
func (q *Querier) routersOf(qu *question, set map[uint32]bool) *question {
	return &question{ix: qu.ix, reader: qu.reader, view: apitypes.QueryViewInterface, zone: qu.zone, notes: qu.notes, chosen: &chosen{routers: set}}
}

// lacks says that something is missing, and what.
func (c *coverage) lacks(note string) {
	c.out.Notes = append(slices.Clone(c.out.Notes[:min(len(c.out.Notes), maxNotes-1)]), note)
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
		p.cov.lacks("Not every interface of " + some(names, len(names)) + " reports what arrives. Where such a router is in one way only, that proves nothing.")
	}
	return out, err
}

// way names what one direction crossed.
func (t *trail) way(d model.Direction) apitypes.PathWay {
	ix, w := t.qu.ix, t.ways[d]
	out := apitypes.PathWay{Hops: []apitypes.Hop{}, Inferred: w.Inferred}
	firewall := false
	for _, h := range w.Hops {
		out.Hops = append(out.Hops, apitypes.Hop{Router: ix.ref("router", h.Router), Site: ix.ref("site", ix.siteOfRouter(h.Router)), InInterface: ix.portOf(h.Router, h.In), OutInterface: ix.portOf(h.Router, h.Out),
			Bytes: float64(h.Bytes), Share: h.Share, Sure: h.Sure})
		for _, p := range []path.Port{h.In, h.Out} {
			firewall = firewall || ix.interfaces[p.ID] != nil && ix.interfaces[p.ID].Role == model.RoleFirewall
		}
	}
	if firewall && (len(t.from) == 0 || len(t.to) == 0) {
		out.Inferred += " Outside the firewall addresses are translated, so a router there can be missing."
	}
	return out
}

func (ix *index) portOf(router uint32, p path.Port) apitypes.Ref {
	if x := ix.interfaces[p.ID]; x != nil {
		return apitypes.Ref{Kind: "interface", Id: itoa(x.ID), Name: x.Name, Detail: x.Description}
	}
	return ix.port(router, p.Index, math.MinInt64) // at no time did the settings know it
}

// changes asks which routers saw the traffic in each step of time.
func (t *trail) changes(ctx context.Context) ([]apitypes.PathChange, error) {
	out := []apitypes.PathChange{}
	if t.p.from >= t.p.to || len(t.ways[model.In].Hops)+len(t.ways[model.Out].Hops) == 0 {
		return out, nil
	}
	t.cells = cut(t.p, 0, 0, maxSteps, t.qu.zone)
	a := &args{}
	from := t.qu.passed(a, t.p, shape{cells: t.cells, more: []string{"greatest(from_ms, c_lo) AS s", "least(to_ms, c_hi) AS e"}}, t.place)
	steps := [3][]path.Step{}
	for d := range steps {
		steps[d] = t.steps()
	}
	var way proto.ColUInt8
	var cell, router proto.ColUInt32
	var bytes proto.ColUInt64
	var first, last proto.ColInt64
	err := t.q.ask(ctx, "SELECT d, c, router, sum(b) AS bytes_all, min(s) AS begun, max(e) AS ended FROM "+from+" AND b > 0 GROUP BY d, c, router", a, proto.Results{{Name: "d", Data: &way}, {Name: "c", Data: &cell}, {Name: "router", Data: &router},
		{Name: "bytes_all", Data: &bytes}, {Name: "begun", Data: &first}, {Name: "ended", Data: &last}}, func(count int) error {
		for i := range count {
			if list, at := steps[way.Row(i)], int(cell.Row(i)); at < len(list) {
				list[at].Seen[router.Row(i)] = path.Seen{Bytes: bytes.Row(i), First: first.Row(i), Last: last.Row(i)}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for d, word := range map[model.Direction]apitypes.PathChangeDirection{model.In: apitypes.PathChangeDirectionIn, model.Out: apitypes.PathChangeDirectionOut} {
		for _, x := range path.Changes(steps[d]) {
			out = append(out, apitypes.PathChange{At: time.UnixMilli(x.At).UTC(), Direction: word, From: t.inPlace(x.From, d), To: t.inPlace(x.To, d)})
		}
	}
	slices.SortFunc(out, func(a, b apitypes.PathChange) int {
		return cmp.Or(a.At.Compare(b.At), -cmp.Compare(a.Direction, b.Direction))
	})
	if over := len(out) - maxChanges; over > 0 {
		t.p.cov.out.Notes = append(slices.Clone(t.p.cov.out.Notes), "The routes changed "+itoa(len(out))+" times. The list has the last "+itoa(maxChanges)+".")
		out = out[over:]
	}
	return out, nil
}

// steps are those of the period, with the routers that were silent in each.
func (t *trail) steps() []path.Step {
	out := make([]path.Step, t.cells.count(t.p.to))
	for i := range out {
		out[i].Seen = map[uint32]path.Seen{}
		from, to := t.cells.begin(i), t.cells.begin(i+1)
		for _, s := range t.silent {
			if s.From.Before(to) && (s.To.IsZero() || s.To.After(from)) {
				out[i].Silent = append(out[i].Silent, numbersIn(s.Router.Id))
			}
		}
	}
	return out
}

// inPlace names routers in the order of the way.
func (t *trail) inPlace(routers []uint32, d model.Direction) []apitypes.Ref {
	place := func(id uint32) int {
		at := slices.IndexFunc(t.ways[d].Hops, func(h path.Hop) bool { return h.Router == id })
		if at < 0 {
			return path.MaxHops
		}
		return at
	}
	routers = slices.Clone(routers)
	slices.SortStableFunc(routers, func(a, b uint32) int { return cmp.Compare(place(a), place(b)) })
	return t.qu.ix.refs("router", routers)
}

func (ix *index) refs(kind string, ids []uint32) []apitypes.Ref {
	out := []apitypes.Ref{}
	for _, id := range ids {
		out = append(out, ix.ref(kind, id))
	}
	return out
}
