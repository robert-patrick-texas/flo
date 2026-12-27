package internet

import (
	"cmp"
	"context"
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
	maxExits  = 500 // contract/openapi/internet.yaml: a series has no more rows
	topOfSite = 5   // providers of one site
	lastPart  = time.Hour
)

// exits is one question about them on its way. The keys of the maps are IDs of sites, as the answers write them.
type exits struct {
	p        *Page
	v        model.Viewer
	focus    apitypes.Focus
	selected []model.Term
	when     model.TimeRange // the period that was read, the same for each question
	online   []model.Term    // what holds a question to the traffic of field sites with the Internet
	mixed    bool            // nobody can tell the partners apart any more

	info      model.Info         // of the first answer
	internet  map[string]float64 // bytes with the Internet, in the directions that were asked for
	all       map[string]float64 // bytes that cross the edge of the site: what stays inside it is not in it
	series    *model.Answer
	providers map[string][]apitypes.ProviderShare
	through   map[string]string // where what comes from the Internet enters: the site itself has a line of its own
	lastHour  map[query.SiteDirection]query.Measured
	unsure    string // why nobody could say it
	measured  map[query.SiteDirection]query.Measured
}

// Exits says for each field site that reaches the Internet through a data center how much of its circuit that takes. The one
// whose circuit an exit of its own would relieve the most comes first. The selection chooses sites. Any other part would leave out
// some of the traffic of a site, and the share is of all of it, so it is refused.
func (p *Page) Exits(ctx context.Context, v model.Viewer, f apitypes.Focus) (*apitypes.SiteExits, error) {
	terms, err := p.Questions.Terms(ctx, v, f)
	if err != nil {
		return nil, err
	}
	if err := only(terms, "This is about all traffic of a site, so only a site, a region or a kind of site can be selected", "site", "region", "site_kind"); err != nil {
		return nil, err
	}
	x := &exits{p: p, v: v, focus: f, selected: terms, when: f.Time, online: []model.Term{fromOutside, ofFields}}
	if err := x.readInternet(ctx); err != nil { // the first: it says which period all of them are about
		return nil, err
	}
	if !x.when.From.Before(x.when.To) { // nothing is known of it yet, and an empty period cannot be asked for
		return &apitypes.SiteExits{Items: []apitypes.SiteExit{}, Own: []apitypes.Ref{}, Info: x.info, MeanSeconds: int64(quarter.Seconds())}, nil
	}
	if err := x.leavePartners(ctx); err != nil {
		return nil, err
	}
	if err := query.Together(ctx, x.readAll, x.readSeries, x.readThrough); err != nil {
		return nil, err
	}
	from, to := x.series.Info.From, x.series.Info.To
	starts := x.series.Starts
	if len(starts) == 0 {
		starts = []time.Time{cmp.Or(x.series.Start, from)}
	}
	if x.measured, err = p.Questions.MeasuredSites(ctx, v, from, to, starts, x.series.Info.Step); err != nil {
		return nil, err
	}
	return x.answer(), nil
}

// question leaves out a term with "not": it would also take the traffic with that site from the others. answer() leaves the site out.
func (x *exits) question(when model.TimeRange, by []string, more ...model.Term) model.Query {
	terms := slices.DeleteFunc(slices.Clone(x.selected), func(t model.Term) bool { return t.Op == apitypes.TermOpNot })
	return model.Query{View: apitypes.QueryViewCounted, GroupBy: by, Time: when, Direction: apitypes.QueryDirection(x.focus.Direction), Selection: append(terms, more...)}
}

// asked says whether the page is about this direction.
func (x *exits) asked(d model.Direction) bool {
	word := string(x.focus.Direction)
	return word == "" || word == "both" || word == d.String()
}

func (x *exits) readInternet(ctx context.Context) error {
	a, err := x.p.Questions.AllRows(ctx, x.v, x.question(x.when, []string{"near.site", "far.provider"}, x.online...))
	if err != nil {
		return err
	}
	x.info, x.when = a.Info, model.TimeRange{From: a.Info.From, To: a.Info.To}
	x.internet, x.providers = map[string]float64{}, map[string][]apitypes.ProviderShare{}
	for _, r := range a.Rows {
		x.internet[r.Key[0].Id] += model.OrZero(r.In) + model.OrZero(r.Out)
	}
	for _, r := range a.Rows { // the largest first
		site, list := r.Key[0].Id, r.Key[1]
		if x.internet[site] == 0 || len(x.providers[site]) == topOfSite {
			continue
		}
		x.providers[site] = append(x.providers[site], apitypes.ProviderShare{Provider: apitypes.Ref{Kind: "provider", Id: list.Id, Name: list.Name}, Share: (model.OrZero(r.In) + model.OrZero(r.Out)) / x.internet[site]})
	}
	return nil
}

// leavePartners takes the traffic with partners out where there is some. Only the summary of ranges knows it, and flo keeps that one
// for a shorter time than the amounts. So an old period keeps the partners in it, and says so.
func (x *exits) leavePartners(ctx context.Context) error {
	a, err := x.p.Questions.AllRows(ctx, x.v, x.question(x.when, []string{"near.site"}, fromOutside, partners, ofFields))
	if err != nil {
		return err
	}
	if x.mixed = !a.Info.From.Equal(x.when.From) || !a.Info.To.Equal(x.when.To); x.mixed || len(a.Rows) == 0 {
		return nil
	}
	x.online = append(x.online, notPartners)
	return x.readInternet(ctx)
}

// readAll adds up what each site sends to and gets from another one. It reads both directions also for one of them: traffic between
// two sites is out of the sender alone, so what the other one gets is not in the answer about in.
func (x *exits) readAll(ctx context.Context) error {
	in := x.question(x.when, []string{"src.site", "dst.site"})
	in.Direction = apitypes.QueryDirectionBoth
	a, err := x.p.Questions.AllRows(ctx, x.v, in)
	if err != nil {
		return err
	}
	x.all = map[string]float64{}
	for _, r := range a.Rows {
		src, dst, n := r.Key[0].Id, r.Key[1].Id, model.OrZero(r.In)+model.OrZero(r.Out)
		if src == dst {
			continue
		}
		if x.asked(model.Out) {
			x.all[src] += n
		}
		if x.asked(model.In) {
			x.all[dst] += n
		}
	}
	return nil
}

// readSeries reads the rate of each site over time.
func (x *exits) readSeries(ctx context.Context) error {
	in := x.question(x.when, []string{"near.site"}, x.online...)
	in.Kind, in.Measure, in.Limit, in.Step = apitypes.QueryKindSeries, apitypes.MeasureBitsPerSecond, maxExits, int64(quarter.Seconds())
	if x.when.To.Sub(x.when.From) > quarters {
		in.Step = int64(time.Hour.Seconds())
	}
	var err error
	x.series, err = x.p.Questions.Query(ctx, x.v, in)
	return err
}

// readThrough asks which router counted what came from the Internet: it stands at the data center on the way, or at the site itself.
// Only records say it, so it reads no more than the last hour of the period. Without an answer the rest of the page stands.
func (x *exits) readThrough(ctx context.Context) error {
	last := model.TimeRange{From: x.when.To.Add(-lastPart), To: x.when.To}
	if last.From.Before(x.when.From) {
		last.From = x.when.From
	}
	in := x.question(last, []string{"near.site", "router"}, x.online...)
	in.Direction = apitypes.QueryDirectionIn
	a, err := x.p.Questions.AllRows(ctx, x.v, in)
	if err != nil {
		if x.unsure = unavailable(ctx, err); x.unsure != "" {
			return nil
		}
		return err
	}
	if x.lastHour, err = x.p.Questions.MeasuredSites(ctx, x.v, last.From, last.To, []time.Time{last.From}, int64(lastPart.Seconds())); err != nil {
		return err
	}
	at, sums := sitesOfRouters(x.p.Settings.Current()), map[[2]string]float64{}
	x.through = map[string]string{}
	for _, r := range a.Rows {
		router, _ := strconv.ParseUint(r.Key[1].Id, 10, 32)
		site, center := r.Key[0].Id, strconv.Itoa(int(at[uint32(router)]))
		sums[[2]string{site, center}] += model.OrZero(r.In)
		if best := x.through[site]; best == "" || sums[[2]string{site, center}] > sums[[2]string{site, best}] {
			x.through[site] = center
		}
	}
	return nil
}

// way says whether a site sends its Internet traffic over a line of its own. sure: flo knows it. A line can be there for a tunnel only,
// so the traffic decides. While the router of the line is silent, the traffic says nothing, and the settings do.
func (x *exits) way(site uint32, line ownLine) (own, sure bool) {
	id := strconv.Itoa(int(site))
	switch through := x.through[id]; {
	case through == id:
		return true, true
	case line == noLine, through != "" && x.lastHour[query.SiteDirection{Site: site, Direction: model.In}].Whole:
		return false, true
	}
	return line == mainLine, line != someLine
}

func (x *exits) answer() *apitypes.SiteExits {
	now := x.p.Settings.Current()
	out := &apitypes.SiteExits{Items: []apitypes.SiteExit{}, Own: []apitypes.Ref{}, Info: x.series.Info, MeanSeconds: x.series.Info.Step}
	note := func(text string) { // before what the answer says of routers: a page shows the first few
		out.Info.Coverage.Notes = append([]string{text}, out.Info.Coverage.Notes...)
	}
	if n := x.series.Rest.Count; n > 0 {
		note(format.Plural(n, "site") + " with less Internet traffic stand in no row.")
	}
	lines, rates := lines(now), rates(now)
	rows := map[string]model.Row{}
	for _, r := range x.series.Rows {
		rows[r.Key[0].Id] = r
	}
	lost := false
	for i := range now.Sites {
		s := &now.Sites[i]
		id := strconv.Itoa(int(s.ID))
		if s.Kind != model.FieldSite || !chosen(s, x.selected) || x.internet[id] == 0 || rows[id].Key == nil {
			continue
		}
		own, sure := x.way(s.ID, lines[s.ID])
		if own || lines[s.ID] == mainLine {
			out.Own = append(out.Own, x.p.Questions.Ref("site", s.ID))
		}
		if own {
			continue
		}
		lost = lost || x.through[id] == ""
		out.Items = append(out.Items, x.site(s.ID, rows[id], rates[s.ID], lines[s.ID], sure))
	}
	if x.mixed {
		note("Traffic with partners is in these amounts. The summary that tells it apart is kept for a shorter time.")
	}
	if lost {
		note("The data center on the way is not known. " + cmp.Or(x.unsure, "Only the records of the last hour of a period say it. They are gone, or there were none."))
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
	return out
}

// site works out one row. A direction that nobody measured has no figure, and then the share of the two together has none. Without a 95th
// percentile nobody knows which way fills the circuit more.
func (x *exits) site(id uint32, row model.Row, rate [3]uint64, line ownLine, sure bool) apitypes.SiteExit {
	key := strconv.Itoa(int(id))
	e := apitypes.SiteExit{Site: x.p.Questions.Ref("site", id), InternetBytes: x.internet[key], Providers: x.providers[key], Measured: 1}
	if n, err := strconv.ParseUint(x.through[key], 10, 32); err == nil && n != 0 {
		e.Through = x.p.Questions.Ref("site", uint32(n))
	}
	if e.Providers == nil {
		e.Providers = []apitypes.ProviderShare{}
	}
	best, whole := -1.0, true
	for _, d := range []model.Direction{model.In, model.Out} {
		if !x.asked(d) {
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
	if whole && x.all[key] > 0 {
		e.InternetShare = new(x.internet[key] / x.all[key])
	}
	switch {
	case !sure:
		e.OwnLine = apitypes.SiteExitOwnLineNotKnown
	case line == mainLine:
		e.OwnLine = apitypes.SiteExitOwnLinePart
	default:
		e.OwnLine = apitypes.SiteExitOwnLineNone
	}
	e.Why = why(&e, x.series.Info.Step/60)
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
	return model.Percentile95(list)
}

func why(e *apitypes.SiteExit, minutes int64) string {
	center := cmp.Or(e.Through.Name, "a data center")
	var text string
	switch {
	case e.InternetShare == nil:
		text = "One direction of its traffic was not measured, so its share is not known."
	case e.OwnLine == apitypes.SiteExitOwnLineNone:
		text = format.Percent(*e.InternetShare) + " of its traffic crosses " + center + " only to leave again."
	default:
		text = format.Percent(*e.InternetShare) + " of its traffic is with the Internet."
	}
	switch e.OwnLine {
	case apitypes.SiteExitOwnLineNotKnown:
		text += " The site has a line of its own, and flo cannot tell whether this traffic uses it."
	case apitypes.SiteExitOwnLinePart:
		text += " The site has a line of its own, but most of this traffic crosses " + center + "."
	}
	switch {
	case e.CircuitShare != nil:
		text += " It takes " + format.Percent(*e.CircuitShare) + " of its circuit, " + map[apitypes.SiteExitWay]string{apitypes.SiteExitWayIn: "inbound", apitypes.SiteExitWayOut: "outbound"}[e.Way] + "."
	case e.InternetP95 != nil:
		text += " The rate of its circuit is not known."
	case e.Measured > 0:
		text += " flo has no " + strconv.FormatInt(minutes, 10) + " minutes of this period in full, so the 95th percentile is not known."
	}
	if e.Measured > 0 && e.Measured < 1 {
		text += " flo measured " + format.Partly(e.Measured) + " of the period, so the amounts are too low."
	}
	return text
}
