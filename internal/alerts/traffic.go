package alerts

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/robert-patrick-texas/flo/internal/alerts/words"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

const explore = "/explore"

const noData = "Flows are missing in the last minutes, so flo cannot judge this rule now. Look at Data quality."

// recent is the traffic of a rule in its last minutes.
type recent struct {
	points []point
	silent bool // a router of this traffic sent nothing for a while
	view   apitypes.QueryView
	terms  []model.Term // the selection, and what the search text says
}

// question asks about the traffic that a focus selects.
func question(f model.Focus, view apitypes.QueryView, kind apitypes.QueryKind) model.Query {
	return model.Query{Selection: f.Selection, Search: f.Search, Direction: apitypes.QueryDirection(f.Direction), Time: f.Time, View: view, Kind: kind}
}

func (e *Engine) recent(ctx context.Context, r *rule, to time.Time) (*recent, error) {
	view, terms, err := e.viewOf(ctx, r)
	if err != nil {
		return nil, err
	}
	a, err := e.series(ctx, r, view, to.Add(-time.Duration(words.Lasts(&r.c))*time.Minute), to, 60)
	if err != nil {
		return nil, err
	}
	return &recent{pointsOf(a, &a.Total, r.c.Focus.Direction), len(a.Info.Coverage.Silent) > 0, view, terms}, nil
}

func (e *Engine) series(ctx context.Context, r *rule, view apitypes.QueryView, from, to time.Time, step int64) (*model.Answer, error) {
	q := question(r.between(from, to), view, apitypes.QueryKindSeries)
	q.Measure, q.Step = words.MeasureOf(&r.c), step
	return e.ask(ctx, r, q)
}

// cause is what a rule about its traffic opens. The caller says why.
func (e *Engine) cause(r *rule, key string, t *recent, limit float64, to time.Time) cause {
	from, v := t.points[0].at, mean(t.points)
	return cause{key: key, since: from, title: r.name + ": " + words.Amount(v, words.MeasureOf(&r.c)), value: v, limit: limit, page: explore,
		focus: apitypes.Focus{Selection: t.terms, Direction: r.c.Focus.Direction},
		more: func(ctx context.Context) (string, error) {
			return e.largest(ctx, r, t.view, t.terms, r.between(from, to))
		}}
}

// traffic is the rule: over or under a limit. Too much and too little are two causes.
func (e *Engine) traffic(ctx context.Context, r *rule, f *found) error {
	t, err := e.recent(ctx, r, f.to)
	if err != nil {
		return err
	}
	side := func(word string, limit float64, judge func(point) verdict) {
		if limit <= 0 {
			return
		}
		key := "traffic:" + word
		v, missing := steady(t.points, judge)
		if v != yes {
			f.settle(key, v, missing)
			return
		}
		c, m := e.cause(r, key, t, limit, f.to), words.MeasureOf(&r.c)
		c.why = words.Amount(c.value, m) + ", " + word + " the limit of " + words.Amount(limit, m) + " for " + lasted(r.since(key, c.since), f.to) + "."
		f.causes = append(f.causes, c)
	}
	side("over", r.c.Over, func(p point) verdict { return over(p, r.c.Over) })
	side("under", r.c.Under, func(p point) verdict {
		// A silent router lowers the traffic of others too, and the coverage of a point does not always say so.
		if v := under(p, r.c.Under); v != yes || !t.silent {
			return v
		}
		return unknown
	})
	return nil
}

// settle keeps an alert as it is when nobody can say whether its cause is there.
func (f *found) settle(key string, v verdict, missing bool) {
	if v == unknown {
		f.hold[key] = true
	}
	if missing {
		f.cannot(noData)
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
	q := question(f, view, apitypes.QueryKindRanking)
	q.GroupBy, q.Limit = []string{"app"}, 1
	a, err := e.ask(ctx, r, q)
	if err != nil || len(a.Rows) == 0 || sum(&a.Total) <= 0 {
		return "", err
	}
	return a.Rows[0].Key[0].Name + " is the largest part, with " + format.Percent(sum(&a.Rows[0])/sum(&a.Total)) + ".", nil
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
	const key = "traffic"
	t, err := e.recent(ctx, r, f.to)
	if err != nil {
		return err
	}
	if len(t.points) == 0 {
		f.settle(key, unknown, true)
		return nil
	}
	usual, err := e.usually(ctx, r, t.view, t.points)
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
	v, missing := steady(t.points, func(p point) verdict {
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
		last := t.points[len(t.points)-1]
		c, m, u := e.cause(r, key, t, *limit(last), f.to), words.MeasureOf(&r.c), *usual[last.at.Truncate(time.Hour).Unix()]
		is := "there is usually nothing"
		if u > 0 {
			is = words.Amount(u, m) + " is usual"
		}
		c.why = words.Amount(c.value, m) + " for " + lasted(r.since(key, c.since), f.to) + ". At this hour and weekday " + is + "."
		f.causes = []cause{c}
		return nil
	}
	f.settle(key, v, missing && !young)
	if young {
		f.cannot("flo does not know yet what is usual at this hour: it needs the flows of the same hour in 2 of the last 4 weeks.")
	}
	return nil
}

// longestRule is how far back any rule looks, with the hour in which that begins: for_minutes is a day at most.
const longestRule = 25 * time.Hour

// usually gives what each hour of these points had in earlier weeks: the middle value of those that are known, or nil.
func (e *Engine) usually(ctx context.Context, r *rule, view apitypes.QueryView, points []point) (map[int64]*float64, error) {
	first, last := points[0].at.Truncate(time.Hour), points[len(points)-1].at.Truncate(time.Hour)
	maps.DeleteFunc(e.usual, func(k usualKey, _ *float64) bool { return k.hour < last.Add(-longestRule).Unix() })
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
		a, err := e.series(ctx, r, view, e.earlier(first, w), e.earlier(last, w).Add(time.Hour), 3600)
		if err != nil {
			return nil, err
		}
		past := map[int64]point{}
		for _, p := range pointsOf(a, &a.Total, r.c.Focus.Direction) {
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
