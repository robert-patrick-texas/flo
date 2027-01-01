package query

import (
	"cmp"
	"context"
	"encoding/json"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// The page Security asks what no Query can say: who contacts many others, what is new, which ports are rare, and who had to do
// with a watched range. Each of them reads the counted flow records, or Host pairs where they say the same, with the selection, the limits and the coverage of every
// other question. A router in the selection is the one that counted the traffic.

// sight is such a question on its way.
type sight struct {
	q     *Querier
	qu    *question
	p     *period
	kept  *kept
	since int64 // ms: from when on the tables of the question are whole
}

// sighting says what a sight needs beside the selection.
type sighting struct {
	by    []string      // fields whose new ranges matter
	back  time.Duration // how far before the period it looks. 0, and met: as far as Host pairs go
	toNow bool          // as a list of records, and not only up to the newest full minute
	met   bool          // Host pairs can say a part of it: who met whom by the hour
	hours bool          // whole hours: the first one begins before the period
	dir   model.Direction
	// outside: the answer needs the routers outside the firewall too, so its coverage says what they missed.
	outside bool
}

// oldest is from when on it needs Host pairs, in ms: see steady.
func (o sighting) oldest(asked *period) int64 {
	if o.back == 0 {
		return anyTime
	}
	return asked.from - o.back.Milliseconds()
}

func (q *Querier) look(ctx context.Context, v model.Viewer, in apitypes.Focus, o sighting, work func(context.Context, *sight) error) (model.Info, error) {
	begin := time.Now()
	var info model.Info
	qu, err := q.question(ctx, v, model.Question{View: apitypes.QueryViewCounted, GroupBy: o.by}, in.Selection, in.Search)
	if err != nil {
		return info, err
	}
	if len(qu.sizes) > 0 {
		return info, apitypes.Problem{Code: "not_possible", Status: 422, Title: "The page Security cannot select by size.", Next: "Take bytes, packets and seconds out of the selection."}
	}
	qu.dir = o.dir
	if err := qu.prepare(); err != nil {
		return info, err
	}
	asked, err := q.settledPeriod(in.Time)
	if o.toNow {
		asked, _, err = q.stretch(in.Time, "")
	}
	if err != nil {
		return info, err
	}
	if o.hours && asked.from < asked.to {
		asked.from = asked.from / hour * hour
	}
	if qu.family = records; o.met {
		qu.whoMet()
	}
	answer := func(ctx context.Context) error {
		k, err := q.horizon(ctx)
		if err != nil {
			return err
		}
		p := new(*asked)
		qu.renumber(max(p.from-o.back.Milliseconds(), k.begin))
		pl := &planner{family: records, kept: k, p: p, zone: qu.zone}
		pl.cover(p.from, p.to, 0)
		p.from = min(p.from, p.to)
		if err := q.cover(ctx, qu, p); err != nil {
			return err
		}
		if o.outside {
			if err := q.coverOutside(ctx, qu, p); err != nil {
				return err
			}
		}
		if p.from < p.to {
			if err := work(ctx, &sight{q: q, qu: qu, p: p, kept: k, since: qu.reach(k)}); err != nil {
				return err
			}
		}
		info = q.info(qu.ix, p, k)
		return nil
	}
	err = q.gated(ctx, v, 0, func(ctx context.Context) error { return q.steady(ctx, qu, o.oldest(asked), answer) })
	info.TookMs = time.Since(begin).Milliseconds()
	return info, err
}

// reach is how far back the tables of a question are whole, in ms. Where the count stopped before the oldest record, nobody knows what was between the two: then
// it is as far as the records go.
func (q *question) reach(k *kept) int64 {
	first := k.since[flow.name]
	if q.ofPairs() && q.counts.until >= first {
		first = min(first, k.since[hostPairs[0].name])
	}
	return max(first, k.begin)
}

// coverOutside adds what the routers outside the firewall missed: what the firewall stops on its way in, only they see.
func (q *Querier) coverOutside(ctx context.Context, qu *question, p *period) error {
	near := qu.sitesOf("near")
	if len(qu.outsideRouters(near)) == 0 {
		if near == nil {
			p.cov.out.Notes = append(slices.Clone(p.cov.out.Notes), "flo has no router outside the firewall, so it cannot see what the firewall stopped on its way in.")
		}
		return nil
	}
	o, of := *qu, *p
	o.view = apitypes.QueryViewOutside
	if err := q.cover(ctx, &o, &of); err != nil {
		return err
	}
	if of.cov.out.Status == apitypes.CoverageStatusComplete {
		return nil
	}
	c := &p.cov.out
	if c.Status == apitypes.CoverageStatusComplete {
		c.Status = apitypes.CoverageStatusIncomplete
	}
	c.Silent = slices.Concat(c.Silent, slices.DeleteFunc(of.cov.out.Silent, func(x apitypes.Silence) bool {
		return slices.ContainsFunc(c.Silent, func(y apitypes.Silence) bool { return x.Router.Id == y.Router.Id && x.From.Equal(y.From) })
	}))
	for _, text := range of.cov.out.Notes {
		if !slices.Contains(c.Notes, text) && len(c.Notes) < maxNotes {
			c.Notes = append(slices.Clone(c.Notes), text)
		}
	}
	return nil
}

// builder writes SQL for a part of the time.
func (s *sight) builder(a *args, qu *question, from, to int64) *builder {
	return &builder{q: qu, a: a, t: flow, p: &period{from: from, to: to}}
}

// note says something about the answer beside its coverage.
func (s *sight) note(text string) {
	s.p.cov.out.Notes = append(slices.Clone(s.p.cov.out.Notes), text)
}

// span gives the names that a SELECT over a whole stretch of time needs.
func (b *builder) span() []string {
	return []string{b.a.number(b.p.from) + " AS c_lo", b.a.number(b.p.to) + " AS c_hi", "intDiv(greatest(from_ms, c_lo), 1000) AS c_t"}
}

// sameOutside are the fields that say the same of a packet on both sides of the firewall, and of an answer.
var sameOutside = map[string]bool{"service": true, "protocol": true}

// shared gives the terms of the selection with such a field.
func (q *question) shared() []term {
	return slices.DeleteFunc(slices.Clone(q.terms), func(t term) bool { return !sameOutside[t.field] })
}

// marked reads more than the selection: every record with its service and protocol. The column sel says which ones are selected. An
// answer, or the same packet at another router, is there too: the selection of a site, a router or a direction leaves those out.
func (b *builder) marked(with, columns []string, where string) string {
	with, keep := b.ends(with)
	sel := append([]string{keep}, b.conditions()...)
	if b.q.dir != 0 {
		sel = append(sel, b.direction()+" = "+itoa(b.q.dir))
	}
	all := []string{where}
	for _, t := range b.q.shared() {
		c := "(" + b.plain(t) + ")"
		if t.not {
			c = not(c)
		}
		all = append(all, c)
	}
	return "WITH " + strings.Join(append(with, b.names()...), ", ") + " SELECT " + strings.Join(columns, ", ") + ", toBool(" + cmp.Or(and(sel...), "1") + ") AS sel FROM flow WHERE " + and(all...)
}

// mine is the condition that the source is at the end that the selection is about. "": it is about no end.
func (b *builder) mine() string {
	if b.q.namesEnd() {
		return and("c_o", b.nearIs("src"))
	}
	return ""
}

// refusal says of a record that it holds only resets: a port that is closed, or a firewall that refuses in the name of the other end.
const refusal = "(protocol = 6 AND bitAnd(tcp_flags, 63) IN (4, 20))"

// endFacts are the facts of one end that an answer needs.
var endFacts = []string{"range", "site", "scope", "class", "as"}

// facts gives the columns with the facts of one end. pick makes one of the two sides from their names. n tells the ends apart.
func (b *builder) facts(n string, pick func(src, dst string) string) (out []string) {
	for _, f := range endFacts {
		out = append(out, "toUInt32("+pick(b.col(f, "src"), b.col(f, "dst"))+") AS "+f+"_"+n)
	}
	return out
}

func source(src, _ string) string      { return src }
func destination(_, dst string) string { return dst }

// choose gives the facts of a group: those of its largest row.
func choose(n, by string) (out []string) {
	for _, f := range endFacts {
		out = append(out, "argMax("+f+"_"+n+", "+by+") AS "+f+n)
	}
	return out
}

// place is one end of a row of the answer.
type place struct {
	addr netip.Addr
	port uint16
	model.Facts
}

// one and two are the facts that choose gives for the ends 1 and 2.
type one struct {
	Range1, Site1, As1 uint32
	Scope1, Class1     uint8
}

type two struct {
	Range2, Site2, As2 uint32
	Scope2, Class2     uint8
}

func (x one) at(a netip.Addr, port uint16) place {
	return place{a, port, model.Facts{Range: x.Range1, Site: x.Site1, Scope: model.Scope(x.Scope1), Class: model.Class(x.Class1), AS: x.As1}}
}

func (x two) at(a netip.Addr, port uint16) place {
	return place{a, port, model.Facts{Range: x.Range2, Site: x.Site2, Scope: model.Scope(x.Scope2), Class: model.Class(x.Class2), AS: x.As2}}
}

// named turns ends into those of the API, with their names.
func (s *sight) named(ctx context.Context, list []place) []apitypes.FlowEnd {
	addrs, as := make([]netip.Addr, len(list)), make([]uint32, len(list))
	for i, x := range list {
		addrs[i], as[i] = x.addr.Unmap(), x.AS
	}
	hosts, numbers := s.q.lookup(ctx, addrs, as)
	out := make([]apitypes.FlowEnd, len(list))
	for i, x := range list {
		out[i] = s.qu.end(x.addr.Unmap(), x.port, x.Facts, hosts, numbers)
	}
	return out
}

// rowsBy runs a SELECT and reads each row into a T by the names of its columns. It is for short lists: each row travels as JSON. A NULL and
// a number that is none become nil in a pointer.
func rowsBy[T any](ctx context.Context, q *Querier, sql string, a *args) ([]T, error) {
	var line proto.ColStr
	out := []T{}
	err := q.ask(ctx, "SELECT formatRowNoNewline('JSONEachRow', *) AS line FROM ("+sql+")", a, proto.Results{{Name: "line", Data: &line}}, func(rows int) error {
		for i := range rows {
			var row T
			if err := json.Unmarshal(line.RowBytes(i), &row); err != nil {
				return err
			}
			out = append(out, row)
		}
		return nil
	})
	return out, err
}
