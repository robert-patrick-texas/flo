package alerts

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/robert-patrick-texas/flo/internal/alerts/words"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// perQuestion is how many rows one question gives at most.
const perQuestion = 500

// lane is one direction of a circuit.
type lane struct {
	*model.Circuit
	dir  apitypes.FocusDirection
	rate float64
}

func (l lane) key() string {
	return "circuit:" + strconv.FormatUint(uint64(l.ID), 10) + ":" + string(l.dir)
}

func (l lane) focus() apitypes.Focus {
	return apitypes.Focus{Selection: []apitypes.Term{{Field: "circuit", Values: []string{strconv.FormatUint(uint64(l.ID), 10)}}}, Direction: l.dir}
}

// circuits is the rule: near the rate of a circuit, in one direction.
func (e *Engine) circuits(ctx context.Context, r *rule, f *found) error {
	from := f.to.Add(-time.Duration(words.Lasts(&r.c)) * time.Minute)
	lanes, ids := e.lanes(r, f)
	points := map[string][]point{}
	for part := range slices.Chunk(ids, perQuestion) {
		a, err := e.lines(ctx, r, part, "", from, f.to)
		if err != nil {
			return err
		}
		for i := range a.Rows {
			for _, dir := range []apitypes.FocusDirection{apitypes.FocusDirectionIn, apitypes.FocusDirectionOut} {
				points["circuit:"+a.Rows[i].Key[0].Id+":"+string(dir)] = pointsOf(a, &a.Rows[i], dir)
			}
		}
	}
	for _, l := range lanes {
		limit := l.rate * r.c.Percent / 100
		full := func(p point) verdict { return over(p, limit) }
		list := points[l.key()]
		v, _ := steady(list, full)
		if v != yes && r.open[l.key()] != nil {
			// The coverage of the answer above is that of all circuits together. Whether this one is really calm needs its own.
			a, err := e.lines(ctx, r, []string{strconv.FormatUint(uint64(l.ID), 10)}, l.dir, from, f.to)
			if err != nil {
				return err
			}
			alone, missing := steady(pointsOf(a, &a.Total, l.dir), full)
			f.settle(l.key(), alone, missing)
			continue
		}
		if v == yes {
			f.causes = append(f.causes, e.full(r, l, list, limit, f.to))
		}
	}
	slices.SortStableFunc(f.causes, func(a, b cause) int { return cmp.Compare(b.value/b.limit, a.value/a.limit) })
	return nil
}

// lines asks for the traffic of circuits. Without a direction there is a row for each circuit.
func (e *Engine) lines(ctx context.Context, r *rule, ids []string, dir apitypes.FocusDirection, from, to time.Time) (*model.Answer, error) {
	q := model.Query{Selection: []model.Term{{Field: "circuit", Values: ids}}, Direction: apitypes.QueryDirection(dir), Time: apitypes.TimeRange{From: from, To: to},
		View: apitypes.QueryViewInterface, Kind: apitypes.QueryKindSeries, Measure: apitypes.MeasureBitsPerSecond, Step: 60}
	if dir == "" {
		q.GroupBy, q.Limit = []string{"circuit"}, perQuestion
	}
	return e.ask(ctx, r, q)
}

// lanes gives the circuits of a rule, and says which of them it cannot judge.
func (e *Engine) lanes(r *rule, f *found) (out []lane, ids []string) {
	unrated, found := 0, 0
	circuits := e.o.Settings.Current().Circuits
	for i := range circuits {
		c := &circuits[i]
		if len(r.c.Circuits) > 0 && !slices.Contains(r.c.Circuits, int64(c.ID)) {
			continue
		}
		found++
		if c.RateIn == 0 && c.RateOut == 0 {
			unrated++
			continue
		}
		ids = append(ids, strconv.FormatUint(uint64(c.ID), 10))
		if c.RateIn > 0 {
			out = append(out, lane{c, apitypes.FocusDirectionIn, float64(c.RateIn)})
		}
		if c.RateOut > 0 {
			out = append(out, lane{c, apitypes.FocusDirectionOut, float64(c.RateOut)})
		}
	}
	if gone := len(r.c.Circuits) - found; len(r.c.Circuits) > 0 && gone > 0 {
		f.problem = words.Many(int64(gone), "chosen circuit") + " can no longer be found. Change the rule."
	} else if unrated > 0 {
		f.problem = words.Many(int64(unrated), "circuit") + " without a rate cannot be judged. Give each one its rate."
	}
	return out, ids
}

func (e *Engine) full(r *rule, l lane, points []point, limit float64, to time.Time) cause {
	v, since := mean(points), r.since(l.key(), points[0].at)
	c := cause{key: l.key(), value: v, limit: limit, page: explore, focus: l.focus(),
		title: l.Name + " is " + words.Percent(v/l.rate) + " full, " + string(l.dir) + "bound",
		why:   words.Amount(v, apitypes.MeasureBitsPerSecond) + " of " + words.Amount(l.rate, apitypes.MeasureBitsPerSecond) + " for " + lasted(since, to) + ".",
		about: e.lineOf(l.Circuit)}
	c.more = func(ctx context.Context) (string, error) {
		t := l.focus()
		t.Time = apitypes.TimeRange{From: points[0].at, To: to}
		return e.largest(ctx, r, apitypes.QueryViewInterface, nil, t)
	}
	return c
}

// lineOf names a circuit with its interface, router and site, so that each name in the alert opens its page.
func (e *Engine) lineOf(c *model.Circuit) []apitypes.Ref {
	s := e.o.Settings.Current()
	out := []apitypes.Ref{refOf("circuit", c.ID, c.Name)}
	i := slices.IndexFunc(s.Interfaces, func(x model.Interface) bool { return x.ID == c.Interface })
	if i < 0 {
		return out
	}
	out = append(out, refOf("interface", s.Interfaces[i].ID, s.Interfaces[i].Name))
	return append(out, routerRefs(s, s.Interfaces[i].Router)...)
}

// routerRefs names a router and its site.
func routerRefs(s *model.Settings, id uint32) (out []apitypes.Ref) {
	i := slices.IndexFunc(s.Routers, func(x model.Router) bool { return x.ID == id })
	if i < 0 {
		return nil
	}
	out = append(out, refOf("router", id, s.Routers[i].Name))
	if n := slices.IndexFunc(s.Sites, func(x model.Site) bool { return x.ID == s.Routers[i].Site }); n >= 0 {
		out = append(out, refOf("site", s.Sites[n].ID, s.Sites[n].Code))
	}
	return out
}

func refOf(kind string, id uint32, name string) apitypes.Ref {
	return apitypes.Ref{Kind: kind, Id: strconv.FormatUint(uint64(id), 10), Name: name}
}
