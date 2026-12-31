package query

import (
	"cmp"
	"context"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/servers"
)

// Questions of the page Internet and cloud that no chart can ask.

// Limits of these questions.
const (
	maxAllRows   = 100_000
	maxPublished = 5000
)

// AllRows is a ranking without the limit of a chart, for a page that works out a figure of each site from the traffic between any
// two. It gives all rows or an error: a figure from a part of them would be wrong.
func (q *Querier) AllRows(ctx context.Context, v model.Viewer, in model.Query) (*model.Answer, error) {
	return q.allRows(ctx, v, in, maxAllRows)
}

func (q *Querier) allRows(ctx context.Context, v model.Viewer, in model.Query, most int) (*model.Answer, error) {
	in.Kind, in.Limit = apitypes.QueryKindRanking, int64(most)
	a, err := q.query(ctx, v, in, most, 0)
	if err == nil && a.Rest.Count > 0 {
		return nil, apitypes.NotPossible("There are too many rows to work this out.", "Select less, such as one region.")
	}
	return a, err
}

// Terms gives the selection and the typed text of a page as one list, after the check that every question makes.
func (q *Querier) Terms(ctx context.Context, v model.Viewer, f apitypes.Focus) ([]model.Term, error) {
	terms := slices.Clone(f.Selection)
	if f.Search == "" {
		return terms, v.Check(model.Question{View: apitypes.QueryViewCounted, Terms: terms})
	}
	p, err := q.Parse(ctx, v, f.Search)
	if err != nil {
		return nil, err
	}
	if len(p.Mistakes) > 0 {
		return nil, apitypes.Problem{Code: "unknown_name", Status: http.StatusUnprocessableEntity, Title: p.Mistakes[0].Message, Next: "Correct the text in the search box."}
	}
	terms = append(terms, p.Terms...)
	return terms, v.Check(model.Question{View: apitypes.QueryViewCounted, Terms: terms})
}

// Published is a server behind the firewall that the Internet reaches at another address. Port 0 is all of them.
type Published struct {
	Protocol       uint8
	Public, Server netip.AddrPort
	From, To       time.Time // when it was published. To zero: it still is
	// Same is an entry of an enterprise server that is public at its own addresses, without NAT: the same address and port outside and inside.
	// It says all else too. nil: Public and Server do.
	Same *servers.Piece
}

// Reached is the traffic between a published server and outside addresses: in and out together, and the number of those
// addresses. Outside is at the public address, and inside at the server. BothClients were seen at both: two numbers of clients
// alone don't say that they are the same ones.
type Reached struct {
	OutsideBytes, InsideBytes                  uint64
	OutsideClients, InsideClients, BothClients uint64
}

// Reached reads what came to each server and left it, from the records. The coverage of its Info is that of the routers
// outside the firewall.
func (q *Querier) Reached(ctx context.Context, v model.Viewer, t model.TimeRange, list []Published) ([]Reached, *model.Info, error) {
	if len(list) > maxPublished {
		return nil, nil, apitypes.NotPossible("There are too many published servers for one question.", "Select a site.")
	}
	conditions := 0
	for _, s := range list {
		if s.Same != nil {
			conditions += conditionsOf(s.Same)
		}
	}
	if conditions > maxPieces {
		return nil, nil, apitypes.NotPossible("There are too many ranges that are public at their own addresses for one question.", "Select a site.")
	}
	begin := time.Now()
	p, err := q.settledPeriod(t)
	if err != nil {
		return nil, nil, err
	}
	l, err := q.listing(ctx, v, model.FlowQuery{View: apitypes.FlowQueryViewOutside, Time: t})
	if err != nil {
		return nil, nil, err
	}
	l.p = p
	out := make([]Reached, len(list))
	var info model.Info
	err = q.gated(ctx, v, 0, func(ctx context.Context) error {
		k, err := q.open(ctx, l)
		if err != nil {
			return err
		}
		info = q.info(l.qu.ix, l.p, k)
		if len(list) == 0 || l.p.from >= l.p.to {
			return nil
		}
		return q.reached(ctx, l.p, list, out)
	})
	info.TookMs = time.Since(begin).Milliseconds()
	return out, &info, err
}

// reached matches each record twice: its destination is the server, or its source is.
func (q *Querier) reached(ctx context.Context, p *period, list []Published, out []Reached) error {
	a := &args{}
	parts := aimed(a, p.span(), aimsOf(p, list), "mark IN (1, 3)", false, "mark AS m, "+part("bytes")+" AS b")
	var n proto.ColUInt32
	var outside, inside, came, reached, both proto.ColUInt64
	clients := "SELECT n, client, sumIf(b, m = 3) AS b_out, sumIf(b, m = 1) AS b_in, countIf(m = 3) > 0 AS c_out, countIf(m = 1) > 0 AS c_in FROM (" + strings.Join(parts, " UNION ALL ") + ") GROUP BY n, client"
	return q.ask(ctx, "SELECT n, sum(b_out) AS outside, sum(b_in) AS inside, countIf(c_out) AS came, countIf(c_in) AS reached, countIf(c_out AND c_in) AS both FROM ("+clients+") GROUP BY n", a,
		proto.Results{{Name: "n", Data: &n}, {Name: "outside", Data: &outside}, {Name: "inside", Data: &inside}, {Name: "came", Data: &came}, {Name: "reached", Data: &reached}, {Name: "both", Data: &both}}, func(count int) error {
			for i := range count {
				out[n.Row(i)] = Reached{OutsideBytes: outside.Row(i), InsideBytes: inside.Row(i), OutsideClients: came.Row(i), InsideClients: reached.Row(i), BothClients: both.Row(i)}
			}
			return nil
		})
}

// aimsOf gives what to look for: a published server at two addresses, and an entry without NAT at one.
func aimsOf(p *period, list []Published) (out []aim) {
	first := map[uint32][]servers.Entry{} // of each server: a flow that fits two of its entries counts at the first one
	for i, s := range list {
		if s.Same != nil {
			own := servers.Piece{Entry: s.Same.Entry, Not: slices.Clone(s.Same.Not)}
			for _, e := range first[own.Server] {
				if own.Range.Contains(e.Range.Addr()) {
					own.Not = append(own.Not, e)
				}
			}
			if own.Range.IsSingleIP() { // aimed looks at two ranges in their order
				first[own.Server] = append(first[own.Server], own.Entry)
			}
			out = append(out, aim{n: uint32(i), pieces: []servers.Piece{own}, from: p.from, to: p.to})
			continue
		}
		at := func(a netip.AddrPort, mark model.Mark) {
			e := servers.Entry{Range: netip.PrefixFrom(a.Addr().Unmap(), a.Addr().Unmap().BitLen()), Protocol: s.Protocol}
			if a.Port() != 0 {
				e.Ports = []servers.PortRange{{From: a.Port(), To: a.Port()}}
			}
			x := aim{n: uint32(i), pieces: []servers.Piece{{Entry: e}}, mark: mark, from: max(p.from, s.From.UnixMilli()), to: p.to}
			if !s.To.IsZero() {
				x.to = min(x.to, s.To.UnixMilli())
			}
			out = append(out, x)
		}
		at(s.Public, model.Outside)
		at(s.Server, model.Counted)
	}
	return out
}

// Measured says how much of a period flo measured of one site, in one direction.
type Measured struct {
	Share float64        // the mean coverage of all its minutes
	Whole bool           // each minute was measured in full
	Cells map[int64]bool // the parts, by their number, that lie whole in the period, without a minute that nobody measured
}

// SiteDirection names what Measured is about.
type SiteDirection struct {
	Site      uint32
	Direction model.Direction
}

// MeasuredSites gives the coverage of every site for the minutes that a period touches, cut into cells of some seconds. starts has the
// first cell, or each one, as an Answer has them when the clocks changed. A site without a row is not in it: nothing of it was measured. The coverage of a chart is about all of its sites together,
// and this tells which of them has the gap.
func (q *Querier) MeasuredSites(ctx context.Context, v model.Viewer, from, to time.Time, starts []time.Time, cell int64) (map[SiteDirection]Measured, error) {
	from, to = from.Truncate(time.Minute), to.Add(time.Minute-time.Nanosecond).Truncate(time.Minute)
	a := &Args{}
	step := a.Number(max(cell, 60))
	sql := "SELECT site, direction, sum(s) AS total, min(w) AS worst, sum(n) AS minutes, groupArrayIf(c, w > 0 AND n * 60 >= " + step + ") AS good FROM (" +
		"SELECT site, direction, toInt64(" + cellsFrom(starts, max(cell, 60)*1000).number(&a.a, "toInt64(toUnixTimestamp(time))") + ") AS c, sum(toFloat64(share)) AS s, min(toFloat64(share)) AS w, count() AS n FROM coverage_1m FINAL WHERE time >= " + a.Moment(from) + " AND time < " + a.Moment(to) +
		" GROUP BY site, direction, c) GROUP BY site, direction"
	var site proto.ColUInt32
	var direction proto.ColUInt8
	var total, worst proto.ColFloat64
	var minutes proto.ColUInt64
	good := new(proto.ColInt64).Array()
	out := map[SiteDirection]Measured{}
	all := cmp.Or(to.Sub(from).Minutes(), 1)
	err := q.Read(ctx, v, sql, a, proto.Results{{Name: "site", Data: &site}, {Name: "direction", Data: &direction}, {Name: "total", Data: &total}, {Name: "worst", Data: &worst}, {Name: "minutes", Data: &minutes}, {Name: "good", Data: good}}, func(rows int) error {
		for i := range rows {
			m := Measured{Share: min(1, total.Row(i)/all), Whole: worst.Row(i) == 1 && float64(minutes.Row(i)) >= all, Cells: map[int64]bool{}}
			for _, c := range good.Row(i) {
				m.Cells[c] = true
			}
			out[SiteDirection{site.Row(i), model.Direction(direction.Row(i))}] = m
		}
		return nil
	})
	return out, err
}
