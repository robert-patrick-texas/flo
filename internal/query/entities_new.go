package query

import (
	"context"
	"net/netip"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// FirstContacts gives the networks that a host sent something to in a period, and never before in the stored records. A network
// is an AS number outside, a published list, or a range that flo knows. since is how far back flo looked. The zero time: the
// records do not reach back before the period, so nobody can say what is new.
func (q *Querier) FirstContacts(ctx context.Context, v model.Viewer, host netip.Addr, t model.TimeRange, limit int) (networks []apitypes.Ref, since time.Time, err error) {
	networks = []apitypes.Ref{}
	qu, err := q.question(ctx, v, model.Question{View: apitypes.QueryViewCounted}, []model.Term{{Field: "src.host", Values: []string{host.String()}}}, "")
	if err != nil {
		return networks, since, err
	}
	if err := qu.prepare(); err != nil {
		return networks, since, err
	}
	qu.need["range"], qu.by = true, []column{{"dst.range", "dst", "range"}} // renumber then finds the new ranges
	p, err := q.settledPeriod(t)
	if err != nil {
		return networks, since, err
	}
	err = q.gated(ctx, v, 0, func(ctx context.Context) error {
		k, err := q.horizon(ctx)
		if err != nil {
			return err
		}
		begin := max(k.since[flow.name], k.begin)
		if k.begin == 0 || begin >= p.from || p.from >= p.to {
			return nil
		}
		since = time.UnixMilli(begin).UTC()
		all := &period{from: begin, to: p.to}
		qu.family = records
		qu.renumber(begin)
		networks, err = q.firstContacts(ctx, qu, all, p.from, limit)
		return err
	})
	return networks, since, err
}

func (q *Querier) firstContacts(ctx context.Context, qu *question, all *period, from int64, limit int) ([]apitypes.Ref, error) {
	a := &args{}
	b := &builder{q: qu, a: a, t: flow, p: all, once: true}
	with, where := b.whole()
	outside := "(dst_site = " + itoa(model.SiteOutside) + " AND dst_as != 0)"
	inner := b.frame(with, "toUInt8("+outside+") AS o, if(o = 1, toUInt32(dst_as), "+b.endKey("range", "dst")+") AS n, from_ms AS s, bytes AS b", where)
	var isAS proto.ColUInt8
	var number proto.ColUInt32
	type network struct {
		as bool
		n  uint32
	}
	var found []network
	var as []uint32
	err := q.ask(ctx, "SELECT o, n FROM ("+inner+") WHERE n >= "+itoa(model.FirstNumber)+" OR o = 1 GROUP BY o, n HAVING min(s) >= "+a.number(from)+" ORDER BY sum(b) DESC, o, n LIMIT "+itoa(limit), a,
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
