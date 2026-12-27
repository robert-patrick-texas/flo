package query

import (
	"context"
	"encoding/json"
	"net/netip"
	"slices"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// The page Security asks what no Query can say: who contacts many others, what is new, which ports are rare, and who had to do
// with a watched range. Each of them reads the counted flow records, with the selection, the limits and the coverage of every
// other question. A router in the selection is the one that counted the traffic.

// sight is such a question on its way.
type sight struct {
	q     *Querier
	qu    *question
	p     *period
	since int64 // ms: from when on the flow records are whole
}

// sighting says what a sight needs beside the selection.
type sighting struct {
	by    []string      // fields whose new ranges matter
	back  time.Duration // how far before the period it looks
	toNow bool          // as a list of records, and not only up to the newest full minute
}

func (q *Querier) look(ctx context.Context, v model.Viewer, in apitypes.Focus, o sighting, work func(context.Context, *sight) error) (model.Info, error) {
	begin := time.Now()
	var info model.Info
	qu, err := q.question(ctx, v, model.Question{View: apitypes.QueryViewCounted, GroupBy: o.by}, in.Selection, in.Search)
	if err != nil {
		return info, err
	}
	if err := qu.prepare(); err != nil {
		return info, err
	}
	p, _, err := q.stretch(in.Time, "")
	if err != nil {
		return info, err
	}
	if !o.toNow {
		p.to = min(p.to, model.Settled(q.o.Clock.Now()).UnixMilli())
		p.from = min(p.from, p.to)
	}
	err = q.gated(ctx, v, 0, func(ctx context.Context) error {
		k, err := q.horizon(ctx)
		if err != nil {
			return err
		}
		qu.family = records
		qu.renumber(max(p.from-o.back.Milliseconds(), k.begin))
		pl := &planner{family: records, kept: k, p: p, zone: qu.zone}
		pl.cover(p.from, p.to, 0)
		p.from = min(p.from, p.to)
		if err := q.cover(ctx, qu, p); err != nil {
			return err
		}
		if p.from < p.to {
			if err := work(ctx, &sight{q: q, qu: qu, p: p, since: max(k.since[flow.name], k.begin)}); err != nil {
				return err
			}
		}
		info = q.info(qu.ix, p, k)
		return nil
	})
	info.TookMs = time.Since(begin).Milliseconds()
	return info, err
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

// mine is the condition that the source is at the end that the selection is about. "": it is about no end.
func (b *builder) mine() string {
	if len(b.q.anchors()) > 0 || slices.ContainsFunc(b.q.terms, func(t term) bool { return !t.not && !t.narrows && (t.end == "near" || t.end == "far") }) {
		return "c_o"
	}
	return ""
}

// refusal says of a record that it holds only resets: a port that is closed, or a firewall that refuses in the name of the other end.
const refusal = "(protocol = 6 AND bitAnd(tcp_flags, 63) IN (4, 20))"

// facts gives the columns with the facts of one end. pick makes one of the two sides from their names. n tells the ends apart.
func (b *builder) facts(n string, pick func(src, dst string) string) (out []string) {
	for _, f := range []string{"range", "site", "scope", "class", "as"} {
		out = append(out, "toUInt32("+pick(b.col(f, "src"), b.col(f, "dst"))+") AS "+f+"_"+n)
	}
	return out
}

func source(src, _ string) string      { return src }
func destination(_, dst string) string { return dst }

// choose gives the facts of a group: those of its largest row.
func choose(n, by string) (out []string) {
	for _, f := range []string{"range", "site", "scope", "class", "as"} {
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

// rowsBy runs a SELECT whose rows are read by the names of their columns.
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
