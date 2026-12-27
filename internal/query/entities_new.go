package query

import (
	"context"
	"net/netip"
	"slices"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Contacts are the networks that are new to a host. A network is an AS number outside, a published list, or a range that flo knows.
type Contacts struct {
	Networks []apitypes.Ref
	Since    time.Time // how far back flo looked. The zero time: nobody can say what is new
	Note     string    // why a network in the list need not be new, or why nobody knows
}

// FirstContacts gives the networks with which a host started a conversation in a period, and never before in the stored records.
// What it only answered is no contact of its own. Where nobody knows who started, an older record still says that the network is
// not new. The direction of the focus says nothing here: both ends of a conversation send.
func (q *Querier) FirstContacts(ctx context.Context, v model.Viewer, host netip.Addr, f model.Focus, limit int) (*Contacts, error) {
	terms := append(slices.Clone(f.Selection), model.Term{Field: "src.host", Values: []string{host.String()}})
	qu, err := q.question(ctx, v, model.Question{View: model.ViewFor(apitypes.QueryViewCounted, terms)}, terms, f.Search)
	if err != nil {
		return nil, err
	}
	if err := qu.prepare(); err != nil {
		return nil, err
	}
	qu.joined = qu.chosen != nil && len(qu.chosen.routers) > 1              // as for conversations
	qu.need["range"], qu.by = true, []column{{"dst.range", "dst", "range"}} // renumber then finds the new ranges
	p, err := q.settledPeriod(f.Time)
	if err != nil {
		return nil, err
	}
	out := &Contacts{Networks: []apitypes.Ref{}}
	err = q.gated(ctx, v, 0, func(ctx context.Context) error {
		k, err := q.horizon(ctx)
		if err != nil {
			return err
		}
		begin := max(k.since[flow.name], k.begin)
		if k.begin == 0 || begin >= p.from || p.from >= p.to {
			return nil
		}
		qu.family = records
		qu.renumber(begin)
		before, err := q.coverage(ctx, qu, &period{from: begin, to: p.from}, cells{}, model.Settled(q.o.Clock.Now()).UnixMilli())
		if err != nil {
			return err
		}
		if before.out.Status == apitypes.CoverageStatusNone {
			out.Note = "No router that sees this traffic reported before this period, so nobody knows what is new."
			return nil
		}
		if share := before.out.Share; share != nil && *share < 1 {
			out.Note = "flo saw " + format.Partly(*share) + " of the traffic before this period, so a network in this list need not be new."
		}
		out.Since = time.UnixMilli(begin).UTC()
		out.Networks, err = q.firstContacts(ctx, qu, &period{from: begin, to: p.to}, p.from, limit)
		return err
	})
	return out, err
}

func (q *Querier) firstContacts(ctx context.Context, qu *question, all *period, from int64, limit int) ([]apitypes.Ref, error) {
	a := &args{}
	b := &builder{q: qu, a: a, t: flow, p: all, once: true}
	with, where := b.whole()
	where = and(where, "initiator != 2")
	outside := "(dst_site = " + itoa(model.SiteOutside) + " AND dst_as != 0)"
	inner := b.frame(with, "toUInt8("+outside+") AS o, if(o = 1, toUInt32(dst_as), "+b.endKey("range", "dst")+") AS n, from_ms AS s, bytes AS b, initiator = 1 AS own", where)
	var isAS proto.ColUInt8
	var number proto.ColUInt32
	type network struct {
		as bool
		n  uint32
	}
	var found []network
	var as []uint32
	err := q.ask(ctx, "SELECT o, n FROM ("+inner+") WHERE n >= "+itoa(model.FirstNumber)+" OR o = 1 GROUP BY o, n HAVING min(s) >= "+a.number(from)+" AND max(own) ORDER BY sum(b) DESC, o, n LIMIT "+itoa(limit), a,
		proto.Results{{Name: "o", Data: &isAS}, {Name: "n", Data: &number}}, func(rows int) error {
			for i := range rows {
				x := network{isAS.Row(i) == 1, number.Row(i)}
				if found = append(found, x); x.as {
					as = append(as, x.n)
				}
			}
			return nil
		})
	_, names := q.lookup(ctx, nil, as)
	out := make([]apitypes.Ref, 0, len(found))
	for _, x := range found {
		if x.as {
			k := asKey(x.n, names)
			out = append(out, apitypes.Ref{Kind: "as", Id: k.Id, Name: k.Name, Detail: k.Detail})
		} else {
			out = append(out, qu.ix.ref("range", x.n))
		}
	}
	return out, err
}
