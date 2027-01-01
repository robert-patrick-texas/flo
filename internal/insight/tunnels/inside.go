package tunnels

import (
	"context"
	"net/netip"
	"strconv"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

// byRange gives the selection for an inside that is typed as ranges, and whether its addresses are ours: a pool without a site of its own.
func byRange(table *ranges.Table, list []netip.Prefix) (term model.Term, ours bool) {
	term.Field, ours = "far.address", table.Find(list[0].Addr()).Scope.Enterprise()
	if ours {
		term.Field = "near.address"
	}
	for _, p := range list {
		term.Values = append(term.Values, p.String())
	}
	return term, ours
}

// readSites reads the inside of all connections whose inside is a site: each site with all of its own traffic, as on its page. What a site sends is what comes
// out of the tunnel.
func (r *report) readSites(ctx context.Context) error {
	at := map[string][]int{}
	for i, c := range r.list {
		if c.Site != 0 {
			at[strconv.Itoa(int(c.Site))] = append(at[strconv.Itoa(int(c.Site))], i)
		}
	}
	if len(at) == 0 {
		return nil
	}
	for _, m := range []apitypes.Measure{apitypes.MeasureBytes, apitypes.MeasurePackets} {
		a, err := r.Questions.AllRows(ctx, r.v, model.Query{View: apitypes.QueryViewCounted, GroupBy: []string{"near.site"}, BothEnds: true, Measure: m, Time: r.when()})
		if err != nil {
			return err
		}
		r.covered(&a.Info, true)
		for _, list := range at {
			for _, i := range list {
				r.inside[i].known, r.inside[i].why = r.covers(&a.Info)
				r.inside[i].coverage = a.Info.Coverage
			}
		}
		for _, row := range a.Rows {
			for _, i := range at[row.Key[0].Id] {
				r.inside[i].put(m, row, true)
			}
		}
	}
	return nil
}

// covered takes the coverage of the inside for the head of the answer: that of all sites, or else that of a partner.
func (r *report) covered(i *model.Info, sites bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if sites || r.info.Coverage.Status == apitypes.CoverageStatusNone {
		r.info.Coverage, r.info.SecondsIn, r.info.SecondsOut = i.Coverage, i.SecondsIn, i.SecondsOut
	}
}

// covers says whether an answer is about the whole period. What it was read from can begin later: then the older part is gone, and what is left is not the inside
// of this time.
func (r *report) covers(i *model.Info) (bool, string) {
	if i.From.After(r.period.from) {
		return false, "It is kept only since " + r.begin(i.From) + "."
	}
	return true, ""
}

func (r *report) when() model.TimeRange { return model.TimeRange{From: r.period.from, To: r.period.to} }

// put takes a row of an answer. What our end sends is in for the connection.
func (x *insideOf) put(m apitypes.Measure, row apitypes.Row, ours bool) {
	in, out := model.OrZero(row.In), model.OrZero(row.Out)
	if ours {
		in, out = out, in
	}
	if m == apitypes.MeasureBytes {
		x.ways[model.In].bytes, x.ways[model.Out].bytes = in, out
		return
	}
	x.ways[model.In].packets, x.ways[model.Out].packets = in, out
}

// ownQuestions are those of one connection each: an inside that is typed as ranges, and the points of the one that is named. Then the addresses, because a
// connection is judged without them.
func (r *report) ownQuestions() (work []func(context.Context) error) {
	var addresses []func(context.Context) error
	table := ranges.TableOf(r.now)
	for i := range r.list {
		c, x := &r.list[i], &r.inside[i]
		term, ours, end := model.Term{Field: "near.site", Values: []string{strconv.Itoa(int(c.Site))}}, true, "near.host"
		if c.Site == 0 {
			if term, ours = byRange(table, c.Ranges); !ours {
				end = "far.host"
			}
			x.why = tooLong // until it is read
			work = append(work, func(ctx context.Context) error { return r.readRanges(ctx, x, term, ours) })
		}
		addresses = append(addresses, func(ctx context.Context) error {
			a, err := r.Questions.Query(ctx, r.v, model.Query{View: apitypes.QueryViewCounted, Kind: apitypes.QueryKindRanking, GroupBy: []string{end}, Limit: 1, Measure: apitypes.MeasureBytes, Time: r.when(), Selection: []model.Term{term}})
			if why := query.Unavailable(ctx, err); why != "" {
				return nil // the page says that it does not know how many
			}
			if err != nil {
				return err
			}
			if all, _ := r.covers(&a.Info); all {
				x.addresses = new(int64(len(a.Rows)) + a.Rest.Count)
			}
			return nil
		})
		if r.points {
			work = append(work, func(ctx context.Context) error { return r.readPoints(ctx, x, term, ours) })
		}
	}
	return append(work, addresses...)
}

func (r *report) readRanges(ctx context.Context, x *insideOf, term model.Term, ours bool) error {
	for _, m := range []apitypes.Measure{apitypes.MeasureBytes, apitypes.MeasurePackets} {
		a, err := r.Questions.Query(ctx, r.v, model.Query{View: apitypes.QueryViewCounted, Kind: apitypes.QueryKindTotal, Measure: m, Time: r.when(), Selection: []model.Term{term}})
		if err != nil {
			x.known, x.why = false, tooLong
			if why := query.Unavailable(ctx, err); why != "" {
				x.why, err = why, nil
			}
			return err
		}
		if x.known, x.why = r.covers(&a.Info); !x.known {
			return nil
		}
		x.coverage = a.Info.Coverage
		x.put(m, a.Total, ours)
		r.covered(&a.Info, false)
	}
	return nil
}
