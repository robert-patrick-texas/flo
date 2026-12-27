package internet

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

const (
	quarter   = 15 * time.Minute // a mean of the 95th percentile, as for a circuit
	quarters  = 3 * 24 * time.Hour
	maxExits  = 1000 // contract/openapi/internet.yaml
	topOfSite = 5    // providers of one site
	lastPart  = time.Hour
)

// exits is one question about them on its way. The keys of the maps are IDs of sites, as the answers write them.
type exits struct {
	p     *Page
	ctx   context.Context
	v     model.Viewer
	focus apitypes.Focus
	terms []model.Term
	when  model.TimeRange // the period that was read, the same for each question

	traffic   map[string]*siteTraffic
	series    *model.Answer
	providers map[string][]apitypes.ProviderShare
	through   map[string]string // where what comes from the Internet enters: the site itself has a line of its own
	unsure    bool              // nobody could say it
	measured  map[query.SiteDirection]query.Measured
}

// siteTraffic is what crosses the edge of a site, without what stays inside it.
type siteTraffic struct{ all, internet float64 }

// Exits says for each field site that reaches the Internet through a data center how much of its circuit that takes. The one
// whose circuit an exit of its own would relieve the most comes first.
func (p *Page) Exits(ctx context.Context, v model.Viewer, f apitypes.Focus) (*apitypes.SiteExits, error) {
	terms, err := p.Questions.Terms(ctx, v, f)
	if err != nil {
		return nil, err
	}
	if err := noRouters(terms); err != nil {
		return nil, err
	}
	x := &exits{p: p, ctx: ctx, v: v, focus: f, terms: terms, when: f.Time}
	if err := x.readTraffic(); err != nil {
		return nil, err
	}
	if err := together(x.readSeries, x.readProviders, x.readThrough); err != nil {
		return nil, err
	}
	from, to := x.series.Info.From, x.series.Info.To
	if x.measured, err = p.Questions.MeasuredSites(ctx, v, from, to, cmp.Or(x.series.Start, from), x.series.Info.Step); err != nil {
		return nil, err
	}
	return x.answer(), nil
}

func (x *exits) question(view apitypes.QueryView, when model.TimeRange, by []string, more ...model.Term) model.Query {
	return model.Query{View: view, GroupBy: by, Time: when, Direction: apitypes.QueryDirection(x.focus.Direction), Selection: with(x.terms, more...)}
}

// readTraffic adds up what each site sends to and gets from another one. A ranking by site has traffic between two sites in the
// row of the sender only, so it would make the Internet look larger.
func (x *exits) readTraffic() error {
	a, err := x.p.Questions.AllRows(x.ctx, x.v, x.question(apitypes.QueryViewCounted, x.when, []string{"src.site", "dst.site"}))
	if err != nil {
		return err
	}
	x.when = model.TimeRange{From: a.Info.From, To: a.Info.To}
	x.traffic = map[string]*siteTraffic{}
	of := func(id string) *siteTraffic {
		if x.traffic[id] == nil {
			x.traffic[id] = &siteTraffic{}
		}
		return x.traffic[id]
	}
	outside := strconv.Itoa(int(model.SiteOutside))
	for _, r := range a.Rows {
		src, dst, n := r.Key[0].Id, r.Key[1].Id, known(r.In)+known(r.Out)
		if src == dst {
			continue
		}
		of(src).all += n
		of(dst).all += n
		if src == outside {
			of(dst).internet += n
		}
		if dst == outside {
			of(src).internet += n
		}
	}
	return nil
}

// readSeries reads the rate of each site over time.
func (x *exits) readSeries() error {
	in := x.question(apitypes.QueryViewCounted, x.when, []string{"near.site"}, fromOutside, ofFields)
	in.Kind, in.Measure, in.Limit, in.Step = apitypes.QueryKindSeries, apitypes.MeasureBitsPerSecond, 500, int64(quarter.Seconds())
	if x.when.To.Sub(x.when.From) > quarters {
		in.Step = int64(time.Hour.Seconds())
	}
	var err error
	x.series, err = x.p.Questions.Query(x.ctx, x.v, in)
	return err
}

func (x *exits) readProviders() error {
	a, err := x.p.Questions.AllRows(x.ctx, x.v, x.question(apitypes.QueryViewCounted, x.when, []string{"near.site", "far.provider"}, fromOutside, ofFields))
	if err != nil {
		return err
	}
	x.providers = map[string][]apitypes.ProviderShare{}
	for _, r := range a.Rows { // the largest first
		site, list := r.Key[0].Id, r.Key[1]
		t := x.traffic[site]
		if list.Id == "0" || t == nil || t.internet == 0 || len(x.providers[site]) == topOfSite {
			continue
		}
		x.providers[site] = append(x.providers[site], apitypes.ProviderShare{Provider: apitypes.Ref{Kind: "provider", Id: list.Id, Name: list.Name}, Share: (known(r.In) + known(r.Out)) / t.internet})
	}
	return nil
}

// readThrough asks which router counted what came from the Internet: it stands at the data center on the way, or at the site itself.
// Only records say it, so it reads no more than the last hour of the period. Without an answer the rest of the page stands.
func (x *exits) readThrough() error {
	last := model.TimeRange{From: x.when.To.Add(-lastPart), To: x.when.To}
	if last.From.Before(x.when.From) {
		last.From = x.when.From
	}
	in := x.question(apitypes.QueryViewCounted, last, []string{"near.site", "router"}, fromOutside, ofFields)
	in.Direction = apitypes.QueryDirectionIn
	a, err := x.p.Questions.AllRows(x.ctx, x.v, in)
	if err != nil {
		if x.unsure = unavailable(x.ctx, err); x.unsure {
			return nil
		}
		return err
	}
	at, sums := sitesOfRouters(x.p.Settings.Current()), map[[2]string]float64{}
	x.through = map[string]string{}
	for _, r := range a.Rows {
		router, _ := strconv.ParseUint(r.Key[1].Id, 10, 32)
		site, center := r.Key[0].Id, strconv.Itoa(int(at[uint32(router)]))
		sums[[2]string{site, center}] += known(r.In)
		if best := x.through[site]; best == "" || sums[[2]string{site, center}] > sums[[2]string{site, best}] {
			x.through[site] = center
		}
	}
	return nil
}

func (x *exits) answer() *apitypes.SiteExits {
	now := x.p.Settings.Current()
	out := &apitypes.SiteExits{Items: []apitypes.SiteExit{}, Own: []apitypes.Ref{}, Info: x.series.Info, MeanSeconds: x.series.Info.Step}
	if x.unsure {
		out.Info.Coverage.Notes = append(slices.Clone(out.Info.Coverage.Notes), "The data center on the way is not known: its records are gone, or too many for one question.")
	}
	if n := x.series.Rest.Count; n > 0 {
		out.Info.Coverage.Notes = append(slices.Clone(out.Info.Coverage.Notes), format.Plural(n, "site")+" with less Internet traffic stand in no row.")
	}
	lines, rates := lines(now), rates(now)
	rows := map[string]model.Row{}
	for _, r := range x.series.Rows {
		rows[r.Key[0].Id] = r
	}
	for i := range now.Sites {
		s := &now.Sites[i]
		id := strconv.Itoa(int(s.ID))
		t := x.traffic[id]
		if s.Kind != model.FieldSite || t == nil || t.internet == 0 || rows[id].Key == nil {
			continue
		}
		// A line to the Internet can be there for a tunnel only. So the traffic decides, where there is some.
		if through := x.through[id]; through == id || through == "" && lines[s.ID] {
			out.Own = append(out.Own, x.p.Questions.Ref("site", s.ID))
			continue
		}
		out.Items = append(out.Items, x.site(s.ID, t, rows[id], rates[s.ID]))
	}
	value := func(v *float64) float64 {
		if v == nil {
			return -1
		}
		return *v
	}
	slices.SortStableFunc(out.Items, func(a, b apitypes.SiteExit) int {
		return cmp.Or(-cmp.Compare(value(a.CircuitShare), value(b.CircuitShare)), -cmp.Compare(value(a.InternetP95), value(b.InternetP95)), -cmp.Compare(a.InternetBytes, b.InternetBytes))
	})
	out.Items = out.Items[:min(len(out.Items), maxExits)]
	return out
}

// site works out one row. A direction that nobody measured has no figure, and then the share of the two together has none.
func (x *exits) site(id uint32, t *siteTraffic, row model.Row, rate [3]uint64) apitypes.SiteExit {
	key := strconv.Itoa(int(id))
	e := apitypes.SiteExit{Site: x.p.Questions.Ref("site", id), InternetBytes: t.internet, Providers: x.providers[key], Measured: 1, Way: apitypes.SiteExitWayIn}
	if n, err := strconv.ParseUint(x.through[key], 10, 32); err == nil && n != 0 {
		e.Through = x.p.Questions.Ref("site", uint32(n))
	}
	if e.Providers == nil {
		e.Providers = []apitypes.ProviderShare{}
	}
	best, whole := -1.0, true
	for _, d := range []model.Direction{model.In, model.Out} {
		if word := x.focus.Direction; word != "" && word != "both" && string(word) != d.String() {
			continue
		}
		m := x.measured[query.SiteDirection{Site: id, Direction: d}]
		e.Measured = min(e.Measured, m.Share)
		whole = whole && m.Share > 0
		points, way := row.PointsIn, apitypes.SiteExitWayIn
		if d == model.Out {
			points, way = row.PointsOut, apitypes.SiteExitWayOut
		}
		p95 := percentile(points, m.Cells)
		if p95 == nil {
			continue
		}
		fills := *p95 / 1e18 // without a rate, the larger direction
		if rate[d] > 0 {
			fills = *p95 / float64(rate[d])
		}
		if fills <= best {
			continue
		}
		best, e.InternetP95, e.Way, e.Rate, e.CircuitShare = fills, p95, way, nil, nil
		if rate[d] > 0 {
			e.Rate, e.CircuitShare = new(int64(rate[d])), new(fills)
		}
	}
	if whole && t.all > 0 {
		e.InternetShare = new(t.internet / t.all)
	}
	e.Why = why(&e)
	return e
}

// percentile is the 95th of the points that were measured from end to end. nil: none was.
func percentile(points []*float64, measured map[int64]bool) *float64 {
	var list []float64
	for i, p := range points {
		if p != nil && measured[int64(i)] {
			list = append(list, *p)
		}
	}
	if len(list) == 0 {
		return nil
	}
	slices.Sort(list)
	return &list[int(math.Ceil(0.95*float64(len(list))))-1]
}

func why(e *apitypes.SiteExit) string {
	through := cmp.Or(e.Through.Name, "a data center")
	var text string
	switch {
	case e.InternetShare == nil:
		text = "One direction of its traffic was not measured, so its share is not known."
	default:
		text = format.Percent(*e.InternetShare) + " of its traffic crosses " + through + " only to leave again."
	}
	switch {
	case e.CircuitShare != nil:
		text += " It takes " + format.Percent(*e.CircuitShare) + " of its circuit, " + map[apitypes.SiteExitWay]string{apitypes.SiteExitWayIn: "inbound", apitypes.SiteExitWayOut: "outbound"}[e.Way] + "."
	case e.InternetP95 != nil:
		text += " The rate of its circuit is not known."
	}
	if e.Measured > 0 && e.Measured < 1 {
		text += " flo measured " + format.Partly(e.Measured) + " of the period, so the amounts are too low."
	}
	return text
}

// lines are the sites with a line to the Internet at a router of their own.
func lines(now *model.Settings) map[uint32]bool {
	site := sitesOfRouters(now)
	out := map[uint32]bool{}
	for i := range now.Interfaces {
		if x := &now.Interfaces[i]; x.Role == model.RoleFirewall {
			out[site[x.Router]] = true
		}
	}
	return out
}

// rates adds up the main circuits of each site to the WAN, by direction. 0: not known, also when the rate of one of them is not.
func rates(now *model.Settings) map[uint32][3]uint64 {
	site, router := sitesOfRouters(now), map[uint32]uint32{}
	for i := range now.Interfaces {
		router[now.Interfaces[i].ID] = now.Interfaces[i].Router
	}
	out, missing := map[uint32][3]uint64{}, map[uint32][3]bool{}
	for _, c := range now.Circuits {
		at := site[router[c.Interface]]
		if at == 0 || c.Backup || c.Internet {
			continue
		}
		r, m := out[at], missing[at]
		for d, rate := range map[model.Direction]uint64{model.In: c.RateIn, model.Out: c.RateOut} {
			m[d] = m[d] || rate == 0
			if r[d] += rate; m[d] {
				r[d] = 0
			}
		}
		out[at], missing[at] = r, m
	}
	return out
}

func sitesOfRouters(now *model.Settings) map[uint32]uint32 {
	out := map[uint32]uint32{}
	for _, r := range now.Routers {
		if !r.Retired {
			out[r.ID] = r.Site
		}
	}
	return out
}
