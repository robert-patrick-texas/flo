package query

import (
	"cmp"
	"context"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// metRow is a row of the list of host pairs: a client, a server and an application, in all hours of the period.
type metRow struct {
	X, Y           netip.Addr // the client and the server. When nobody knows who began: the lower address and the other one
	App            uint32
	Known          bool
	Sent, Received float64
	Hours          int64
	First, Last    int64 // hours since the first one of the period
	Total          int64 // of all rows
	one                  // the client
	two                  // the server
}

const (
	usualPairs = 100
	mostPairs  = 1000
)

// HostPairs lists who talked to whom. The hours come from Host pairs, and the parts of an hour and the newest flows from the records. As in the graph, each
// row has both ways, whatever direction the page shows.
func (q *Querier) HostPairs(ctx context.Context, v model.Viewer, in apitypes.HostPairsQuery) (*apitypes.HostPairs, error) {
	begin := time.Now()
	limit := int(cmp.Or(in.Limit, usualPairs))
	if limit < 1 || limit > mostPairs {
		return nil, apitypes.Invalid("The limit is not possible.", "Use 1 to "+itoa(mostPairs)+".")
	}
	terms, err := q.Terms(ctx, v, apitypes.Focus{Selection: in.Selection, Search: in.Search})
	if err != nil {
		return nil, err
	}
	qu, err := q.question(ctx, v, model.Question{View: model.ViewFor(apitypes.QueryViewCounted, terms)}, terms, "")
	if err != nil {
		return nil, err
	}
	if len(qu.sizes) > 0 {
		return nil, apitypes.NotPossible("Host pairs cannot be selected by size.", "Take the size out of the selection, or open Conversations.")
	}
	if err := qu.prepare(); err != nil {
		return nil, err
	}
	qu.joined = qu.chosen != nil && len(qu.chosen.routers) > 1 // as in Conversations
	asked, m, err := q.pairPeriod(in)
	if err != nil {
		return nil, err
	}
	skip := 0
	if m != nil {
		skip = m.skip
	}
	out := &apitypes.HostPairs{}
	err = q.exchanged(ctx, v, qu, *asked, nil, func(ctx context.Context, p *period, k *kept) error {
		out.Items, out.Total, out.Next = []apitypes.HostPair{}, 0, ""
		var rows []metRow
		if p.from < p.to {
			a := &args{}
			if rows, err = rowsBy[metRow](ctx, q, qu.pairsSQL(a, p, string(in.Order), limit, skip), a); err != nil {
				return err
			}
		}
		if len(rows) > 0 {
			out.Total = rows[0].Total
			out.Items = q.pairsOf(ctx, qu, p, rows)
		}
		if end := skip + len(rows); int64(end) < out.Total && end <= maxSkip {
			out.Next = mark{from: asked.from, to: asked.to, skip: end}.String()
		} else if int64(end) < out.Total {
			p.cov.out.Notes = append(slices.Clone(p.cov.out.Notes), "The list ends here, after "+itoa(end)+" rows, and there are more. Select less.")
		}
		out.Info = q.info(qu.ix, p, k)
		return nil
	})
	if err != nil {
		return nil, err
	}
	out.Info.TookMs = time.Since(begin).Milliseconds()
	return out, nil
}

// pairPeriod gives the period of a page: up to the newest full minute, and on the next pages the same.
func (q *Querier) pairPeriod(in apitypes.HostPairsQuery) (*period, *mark, error) {
	if in.Cursor != "" {
		return q.stretch(in.Time, in.Cursor)
	}
	p, err := q.settledPeriod(in.Time)
	return p, nil, err
}

// nearHosts gives the hosts that the selection is about. None: it names no host, or it does so twice.
func (q *question) nearHosts() (out []netip.Addr) {
	for _, t := range q.terms {
		switch {
		case t.field != "host" || t.not || t.end != "" && t.end != "near":
		case out != nil:
			return nil
		default:
			out = t.addrs
		}
	}
	return out
}

// pairsSQL has a row for each client, server and application. c is the hour of a flow, counted from the first one.
func (q *question) pairsSQL(a *args, p *period, order string, limit, skip int) string {
	const first = "(initiator = 1 OR initiator = 3 AND src_addr <= dst_addr)" // the source is the client
	client := func(src, dst string) string { return "if(" + first + ", " + src + ", " + dst + ")" }
	b := &builder{q: q, a: a, t: flow, p: p}
	more := slices.Concat([]string{client("src_addr", "dst_addr") + " AS x", client("dst_addr", "src_addr") + " AS y", "toUInt32(category) AS app", "initiator != 3 AS known", first + " AS away"},
		b.facts("1", client), b.facts("2", func(src, dst string) string { return client(dst, src) }))
	columns := slices.Concat([]string{"x", "y", "app", "toBool(known) AS known", "toFloat64(sumIf(b, away)) AS sent", "toFloat64(sumIf(b, NOT away)) AS received", "toInt64(uniqExact(c)) AS hours", "toInt64(min(c)) AS first", "toInt64(max(c)) AS last",
		"toInt64(count() OVER ()) AS total"}, choose("1", "b"), choose("2", "b"))
	column, down := strings.CutPrefix(cmp.Or(order, "-bytes"), "-")
	if near := q.nearHosts(); near != nil && (column == "sent" || column == "received") { // by what those hosts sent, also where one is the server: sideOf in pairs.ts
		other, hosts := map[string]string{"sent": "received", "received": "sent"}[column], a.addresses(near)
		column = "if(" + and(in("y", hosts), not(in("x", hosts))) + ", " + other + ", " + column + ")"
	} else if column == "bytes" {
		column = "sent + received"
	}
	if down {
		column += " DESC"
	}
	return "SELECT " + strings.Join(columns, ", ") + " FROM (" + q.exchanges(a, p, q.nearHosts(), shape{cells: hourly(p.from), more: more}) + ") GROUP BY x, y, app, known ORDER BY " + column + ", x, y, app, known LIMIT " + itoa(limit) + " OFFSET " + itoa(skip)
}

// pairsOf turns rows into those of the API. Each end is as at a flow record: a reader gets the range around a watched or threat one.
func (q *Querier) pairsOf(ctx context.Context, qu *question, p *period, rows []metRow) []apitypes.HostPair {
	var addrs []netip.Addr
	for _, r := range rows {
		addrs = append(addrs, r.X.Unmap(), r.Y.Unmap())
	}
	names, _ := q.lookup(ctx, addrs, nil)
	host := func(at place) apitypes.PairHost {
		e := qu.end(at.addr.Unmap(), 0, at.Facts, names, nil)
		return apitypes.PairHost{Id: e.Address, Name: cmp.Or(e.Name, e.Address), Site: e.Site, Range: e.Range, Class: e.Class}
	}
	hour := func(n int64) time.Time { return hourly(p.from).begin(int(n)) }
	out := make([]apitypes.HostPair, len(rows))
	for i, r := range rows {
		out[i] = apitypes.HostPair{Client: host(r.one.at(r.X, 0)), Server: host(r.two.at(r.Y, 0)), Application: qu.ix.ref("category", r.App), Sent: r.Sent, Received: r.Received, Hours: r.Hours,
			First: hour(r.First), Last: hour(r.Last), Known: r.Known}
	}
	return out
}
