package alerts

import (
	"context"
	"slices"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// verdict is what one moment, or a stretch of time, says of a limit.
type verdict int

const (
	unknown verdict = iota // something is missing, so nobody can say
	no
	yes
)

// point is one step of a series.
type point struct {
	at      time.Time
	minutes float64
	value   *float64 // a rate, or an amount of one minute. nil: no data
	covered *float64
}

// over says whether a value is above a limit. A value with a gap in it is too low: so above is sure, and below is sure only
// when the missing part would not change it.
func over(p point, limit float64) verdict {
	switch whole, known := p.whole(); {
	case p.value == nil:
		return unknown
	case *p.value > limit:
		return yes
	case known && whole <= limit:
		return no
	}
	return unknown
}

// under is the other way round.
func under(p point, limit float64) verdict {
	switch whole, known := p.whole(); {
	case p.value == nil:
		return unknown
	case *p.value >= limit:
		return no
	case known && whole < limit:
		return yes
	}
	return unknown
}

// whole is the value with the missing part added: what it would be if that part were like the rest.
func (p point) whole() (float64, bool) {
	if p.value == nil || p.covered == nil || *p.covered <= 0 {
		return 0, false
	}
	return *p.value / *p.covered, true
}

// calm is how long a cause must be away before its alert closes: as long as it had to last, and 10 minutes at most.
const calm = 10

// steady takes the points together. yes: all of them. no: all of the last ones, for calm minutes. Else the alert stays as it
// is. missing says that there is no answer because data is missing.
func steady(points []point, f func(point) verdict) (v verdict, missing bool) {
	if len(points) == 0 {
		return unknown, true
	}
	all, quiet, back := yes, no, 0.0
	for _, p := range slices.Backward(points) {
		w := f(p)
		missing = missing || w == unknown
		if w != yes {
			all = unknown
		}
		if back < calm && w != no {
			quiet = unknown
		}
		back += p.minutes
	}
	switch {
	case all == yes:
		return yes, false
	case quiet == no:
		return no, false
	}
	return unknown, missing
}

// mean is the average of the known values.
func mean(points []point) float64 {
	sum, minutes := 0.0, 0.0
	for _, p := range points {
		if p.value != nil {
			sum, minutes = sum+*p.value*p.minutes, minutes+p.minutes
		}
	}
	if minutes == 0 {
		return 0
	}
	return sum / minutes
}

// pointsOf reads one row of a series. A point of both directions is their sum, and not known when one of them is not. An
// amount, such as a number of flows, becomes that of one minute: the first and the last step can be shorter than the others.
func pointsOf(a *model.Answer, row *model.Row, dir apitypes.FocusDirection) []point {
	var out []point
	for i := range int(a.Points) {
		p := point{at: startOf(a, i)}
		end := p.at.Add(time.Duration(a.Info.Step) * time.Second)
		if len(a.Starts) > i+1 {
			end = a.Starts[i+1]
		}
		if p.at.Before(a.Info.From) {
			p.at = a.Info.From
		}
		if end.After(a.Info.To) {
			end = a.Info.To
		}
		if p.minutes = end.Sub(p.at).Minutes(); p.minutes <= 0 {
			continue
		}
		in, out2 := at(row.PointsIn, i), at(row.PointsOut, i)
		switch {
		case dir == apitypes.FocusDirectionIn:
			p.value = in
		case dir == apitypes.FocusDirectionOut:
			p.value = out2
		case in != nil && out2 != nil:
			p.value = new(*in + *out2)
		}
		if p.value != nil && a.Measure == apitypes.MeasureFlows {
			p.value = new(*p.value / p.minutes)
		}
		p.covered = at(a.Covered, i)
		out = append(out, p)
	}
	return out
}

func at(list []*float64, i int) *float64 {
	if i < len(list) {
		return list[i]
	}
	return nil
}

func startOf(a *model.Answer, i int) time.Time {
	if i < len(a.Starts) {
		return a.Starts[i]
	}
	return a.Start.Add(time.Duration(int64(i)*a.Info.Step) * time.Second)
}

// ask puts a question for a rule.
func (e *Engine) ask(ctx context.Context, r *rule, q model.Query) (*model.Answer, error) {
	return e.o.Query.Query(ctx, r.viewer(), q)
}

// viewOf gives the view for the selection of a rule: as soon as it names a router, what the router saw.
func (e *Engine) viewOf(ctx context.Context, r *rule) (apitypes.QueryView, []model.Term, error) {
	read, err := e.o.Query.Parse(ctx, r.viewer(), r.c.Focus.Search)
	if err != nil {
		return "", nil, err
	}
	if len(read.Mistakes) > 0 {
		return "", nil, apitypes.NotPossible("The search text of this rule has a word that flo does not know. "+read.Mistakes[0].Message, "Change the rule.")
	}
	terms := slices.Concat(r.c.Focus.Selection, read.Terms)
	return model.ViewFor(apitypes.QueryViewCounted, terms), terms, nil
}

// between is the selection of a rule in a period.
func (r *rule) between(from, to time.Time) model.Focus {
	f := r.c.Focus
	f.Time = apitypes.TimeRange{From: from, To: to}
	return f
}

func value(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}

func sum(r *model.Row) float64 { return value(r.In) + value(r.Out) }
