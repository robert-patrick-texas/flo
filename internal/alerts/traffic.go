package alerts

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/robert-patrick-texas/flo/internal/alerts/words"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// theTraffic is the only cause of a rule about its selection.
const theTraffic = "traffic"

const explore = "/explore"

const noData = "Flows are missing in the last minutes, so flo cannot judge this rule now. Look at Data quality."

// recent asks for the traffic of a rule in its last minutes.
func (e *Engine) recent(ctx context.Context, r *rule, to time.Time) (points []point, a *model.Answer, view apitypes.QueryView, terms []model.Term, err error) {
	if view, terms, err = e.viewOf(ctx, r); err != nil {
		return nil, nil, "", nil, err
	}
	from := to.Add(-time.Duration(words.Lasts(&r.c)) * time.Minute)
	f := r.between(from, to)
	a, err = e.ask(ctx, r, model.Query{Selection: f.Selection, Search: f.Search, Direction: apitypes.QueryDirection(f.Direction), Time: f.Time,
		View: view, Kind: apitypes.QueryKindSeries, Measure: words.MeasureOf(&r.c), Step: 60})
	if err != nil {
		return nil, nil, "", nil, err
	}
	return pointsOf(a, &a.Total, f.Direction), a, view, terms, nil
}

// traffic is the rule: over or under a limit.
func (e *Engine) traffic(ctx context.Context, r *rule, f *found) error {
	points, a, view, terms, err := e.recent(ctx, r, f.to)
	if err != nil {
		return err
	}
	v, missing, word, limit := unknown, false, "over", r.c.Over
	if r.c.Over > 0 {
		v, missing = steady(points, func(p point) verdict { return over(p, r.c.Over) })
	}
	if r.c.Under > 0 && v != yes {
		// A silent router lowers the traffic of others too, and the coverage of a point does not always say so.
		low, gap := steady(points, func(p point) verdict {
			w := under(p, r.c.Under)
			if w == yes && len(a.Info.Coverage.Silent) > 0 {
				return unknown
			}
			return w
		})
		switch {
		case low == yes:
			v, word, limit = yes, "under", r.c.Under
		case r.c.Over <= 0:
			v, missing = low, gap
		case low == unknown:
			v, missing = unknown, missing || gap
		}
	}
	if v == yes {
		m := words.MeasureOf(&r.c)
		amount := words.Amount(mean(points), m)
		since := r.since(theTraffic, points[0].at)
		f.causes = []cause{{key: theTraffic, title: r.name + ": " + amount, value: mean(points), limit: limit, page: explore, focus: apitypes.Focus{Selection: terms, Direction: r.c.Focus.Direction},
			why: amount + ", " + word + " the limit of " + words.Amount(limit, m) + " for " + lasted(since, f.to) + ".",
			more: func(ctx context.Context) (string, error) {
				return e.largest(ctx, r, view, terms, r.between(points[0].at, f.to))
			}}}
		return nil
	}
	f.settle(theTraffic, v, missing)
	return nil
}

// settle keeps an alert as it is when nobody can say whether its cause is there.
func (f *found) settle(key string, v verdict, missing bool) {
	if v == unknown {
		f.hold[key] = true
	}
	if missing {
		f.problem = noData
	}
}

func lasted(since, to time.Time) string {
	return words.Minutes(max(1, int64(to.Sub(since).Minutes())))
}

// largest names the application with the largest part of some traffic.
func (e *Engine) largest(ctx context.Context, r *rule, view apitypes.QueryView, terms []model.Term, f model.Focus) (string, error) {
	if slices.ContainsFunc(terms, func(t model.Term) bool { return t.Field == "app" && t.Op != apitypes.TermOpNot && len(t.Values) == 1 }) {
		return "", nil
	}
	a, err := e.ask(ctx, r, model.Query{Selection: f.Selection, Search: f.Search, Direction: apitypes.QueryDirection(f.Direction), Time: f.Time, View: view, Kind: apitypes.QueryKindRanking, GroupBy: []string{"app"}, Limit: 1})
	if err != nil || len(a.Rows) == 0 || sum(&a.Total) <= 0 {
		return "", err
	}
	return a.Rows[0].Key[0].Name + " is the largest part, with " + words.Percent(sum(&a.Rows[0])/sum(&a.Total)) + ".", nil
}

// weeks is how many earlier weeks say what is usual, and fewest how many of them must be known.
const (
	weeks  = 4
	fewest = 2
	// sound is the coverage from which on an hour of the past counts.
	sound = 0.95
)

// usualKey names one hour of one rule, as it was written then.
type usualKey struct {
	rule, revision int64
	settings       uint32
	hour           int64
}

// unusual is the rule: many times the usual value of this hour and weekday.
func (e *Engine) unusual(ctx context.Context, r *rule, f *found) error {
	points, _, view, terms, err := e.recent(ctx, r, f.to)
	if err != nil {
		return err
	}
	if len(points) == 0 {
		f.settle(theTraffic, unknown, true)
		return nil
	}
	usual, err := e.usually(ctx, r, view, points)
	if err != nil {
		return err
	}
	limit := func(p point) *float64 {
		u := usual[p.at.Truncate(time.Hour).Unix()]
		if u == nil {
			return nil
		}
		return new(max(*u*r.c.Times, r.c.Minimum))
	}
	young := false
	v, missing := steady(points, func(p point) verdict {
		l := limit(p)
		switch {
		case l == nil:
			young = true
			return unknown
		case *l == 0: // many times nothing is nothing: without a minimum there is no limit
			return no
		}
		return over(p, *l)
	})
	if v == yes {
		last := points[len(points)-1]
		m, u := words.MeasureOf(&r.c), *usual[last.at.Truncate(time.Hour).Unix()]
		amount, since := words.Amount(mean(points), m), r.since(theTraffic, points[0].at)
		c := cause{key: theTraffic, title: r.name + ": " + amount, value: mean(points), limit: *limit(last), page: explore, focus: apitypes.Focus{Selection: terms, Direction: r.c.Focus.Direction}}
		c.why = amount + " for " + lasted(since, f.to) + ". At this hour and weekday " + words.Amount(u, m) + " is usual."
		if u == 0 {
			c.why = amount + " for " + lasted(since, f.to) + ". At this hour and weekday there is usually nothing."
		}
		c.more = func(ctx context.Context) (string, error) {
			return e.largest(ctx, r, view, terms, r.between(points[0].at, f.to))
		}
		f.causes = []cause{c}
		return nil
	}
	f.settle(theTraffic, v, missing)
	if young {
		f.problem = "flo does not know yet what is usual at this hour: it needs the flows of the same hour in 2 of the last 4 weeks."
	}
	return nil
}

// usually gives what each hour of these points had in earlier weeks: the middle value of those that are known, or nil.
func (e *Engine) usually(ctx context.Context, r *rule, view apitypes.QueryView, points []point) (map[int64]*float64, error) {
	first, last := points[0].at.Truncate(time.Hour), points[len(points)-1].at.Truncate(time.Hour)
	maps.DeleteFunc(e.usual, func(k usualKey, _ *float64) bool { return k.hour < first.Unix() })
	key := usualKey{r.id, r.revision, e.o.Settings.Current().Version, 0}
	out, ask := map[int64]*float64{}, false
	for h := first; !h.After(last); h = h.Add(time.Hour) {
		key.hour = h.Unix()
		v, known := e.usual[key]
		out[h.Unix()], ask = v, ask || !known
	}
	if !ask {
		return out, nil
	}
	seen := map[int64][]float64{}
	for w := 1; w <= weeks; w++ {
		f := r.between(e.earlier(first, w), e.earlier(last, w).Add(time.Hour))
		a, err := e.ask(ctx, r, model.Query{Selection: f.Selection, Search: f.Search, Direction: apitypes.QueryDirection(f.Direction), Time: f.Time,
			View: view, Kind: apitypes.QueryKindSeries, Measure: words.MeasureOf(&r.c), Step: 3600})
		if err != nil {
			return nil, err
		}
		past := map[int64]point{}
		for _, p := range pointsOf(a, &a.Total, f.Direction) {
			past[p.at.Unix()] = p
		}
		for h := range out {
			p, there := past[e.earlier(time.Unix(h, 0), w).Unix()]
			if there && p.minutes == 60 && p.value != nil && value(p.covered) >= sound {
				seen[h] = append(seen[h], *p.value)
			}
		}
	}
	for h := range out {
		out[h] = middle(seen[h])
		key.hour = h
		e.usual[key] = out[h]
	}
	return out, nil
}

// earlier is the same hour of the clock some weeks before.
func (e *Engine) earlier(t time.Time, weeks int) time.Time {
	t = t.In(e.o.Zone())
	return time.Date(t.Year(), t.Month(), t.Day()-7*weeks, t.Hour(), t.Minute(), 0, 0, t.Location())
}

func middle(list []float64) *float64 {
	if len(list) < fewest {
		return nil
	}
	slices.Sort(list)
	n := len(list)
	return new((list[(n-1)/2] + list[n/2]) / 2)
}
