package truth

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Ask asks the query layer for every total that a truth has, as a person would: most of them by the words of the search
// box. Differences then holds the two against each other. s are the settings that name the sites.
func Ask(ctx context.Context, q model.Querier, v model.Viewer, s *model.Settings, want *model.Truth) (*model.Truth, error) {
	a := asker{ctx: ctx, q: q, v: v, when: model.TimeRange{From: want.From, To: want.To}}
	got := &model.Truth{Scenario: want.Scenario, Seed: want.Seed, From: want.From, To: want.To, SitePairs: map[string]model.Amount{}, Applications: map[string]model.Amount{}}
	got.Total = a.whole(model.Query{View: "counted"})
	got.Outside = a.whole(model.Query{View: "outside"})
	got.Sites = a.each("site", want.Sites)
	got.Organizations = a.each("org", want.Organizations)
	got.Groups = a.each("group", want.Groups)
	got.Providers = a.each("far.provider", want.Providers)
	got.Interfaces = a.each("interface", want.Interfaces)
	got.Hosts = a.each("host", want.Hosts)
	for name := range want.Applications {
		got.Applications[name] = a.whole(model.Query{View: "counted", Search: `app:"` + name + `"`})
	}
	a.pairs(got, s)
	a.minutes(got)
	return got, a.err
}

func text(id uint32) string { return strconv.FormatUint(uint64(id), 10) }

// asker keeps the first error, and asks nothing after it.
type asker struct {
	ctx  context.Context
	q    model.Querier
	v    model.Viewer
	when model.TimeRange
	err  error
}

func (a *asker) ask(in model.Query) *model.Answer {
	if a.err != nil {
		return new(model.Answer)
	}
	in.Time = a.when
	out, err := a.q.Query(a.ctx, a.v, in)
	if err != nil {
		a.err = fmt.Errorf("%+v: %w", in, err)
		return new(model.Answer)
	}
	return out
}

// measures are what an Amount has, and where each one goes.
func measures(x *model.Amount) map[apitypes.Measure]*uint64 {
	return map[apitypes.Measure]*uint64{"bytes": &x.Bytes, "packets": &x.Packets, "flows": &x.Flows}
}

func (a *asker) total(in model.Query) (sum model.InOut) {
	in.Kind = "total"
	outs := measures(&sum.Out)
	for measure, into := range measures(&sum.In) {
		in.Measure = measure
		x := a.ask(in)
		*into, *outs[measure] = number(x.Total.In), number(x.Total.Out)
	}
	return sum
}

func (a *asker) whole(in model.Query) model.Amount {
	x := a.total(in)
	x.In.Add(x.Out)
	return x.In
}

// each asks for every name of one kind. The organization without a code is no organization.
func (a *asker) each(word string, names map[string]model.InOut) map[string]model.InOut {
	out := make(map[string]model.InOut, len(names))
	for name := range names {
		in := model.Query{View: "counted", Search: word + `:"` + name + `"`}
		switch {
		case word == "interface":
			in.View = "interface"
		case name == "":
			in = model.Query{View: "counted", Selection: []model.Term{{Field: "organization", Values: []string{"0"}}}}
		}
		out[name] = a.total(in)
	}
	return out
}

// pairs asks once for each source site: a large network has too many pairs to ask for each. A pair that the truth does not
// have shows as a difference too.
func (a *asker) pairs(got *model.Truth, s *model.Settings) {
	names := map[string]string{text(model.SiteOutside): Outside, text(model.SiteUnknown): Unknown, text(model.SiteNone): None}
	for _, x := range s.Sites {
		names[text(x.ID)] = x.Code
	}
	for id, from := range names {
		for measure := range measures(new(model.Amount)) {
			x := a.ask(model.Query{View: "counted", Kind: "ranking", Measure: measure, GroupBy: []string{"dst.site"}, Limit: 500,
				Selection: []model.Term{{Field: "src.site", Values: []string{id}}}})
			for _, r := range x.Rows {
				key := from + ">" + names[r.Key[0].Id]
				sum := got.SitePairs[key]
				*measures(&sum)[measure] = number(r.In) + number(r.Out)
				got.SitePairs[key] = sum
			}
		}
	}
}

// minutes asks for 6 hours at a time: a longer series has longer steps.
func (a *asker) minutes(got *model.Truth) {
	list := map[int64]*model.Amount{}
	whole := a.when
	defer func() { a.when = whole }()
	for from := whole.From; from.Before(whole.To); from = a.when.To {
		a.when = model.TimeRange{From: from, To: from.Add(6 * time.Hour)}
		if a.when.To.After(whole.To) {
			a.when.To = whole.To
		}
		for measure := range measures(new(model.Amount)) {
			x := a.ask(model.Query{View: "counted", Kind: "series", Step: 60, Measure: measure})
			if all := int(a.when.To.Sub(from) / time.Minute); len(x.Total.PointsIn) != all && a.err == nil {
				a.err = fmt.Errorf("a series of minutes from %v has %d points and not %d", from, len(x.Total.PointsIn), all)
			}
			for i := range x.Total.PointsIn {
				at := x.Start.Add(time.Duration(i) * time.Minute).Unix()
				if list[at] == nil {
					list[at] = new(model.Amount)
				}
				*measures(list[at])[measure] = number(x.Total.PointsIn[i]) + number(x.Total.PointsOut[i])
			}
		}
	}
	for _, at := range slices.Sorted(maps.Keys(list)) {
		got.Minutes = append(got.Minutes, model.MinuteAmount{Time: time.Unix(at, 0).UTC(), Amount: *list[at]})
	}
}

// number reads an amount. No data is 0 here: the comparison then shows the difference.
func number(p *float64) uint64 {
	if p == nil {
		return 0
	}
	return uint64(*p)
}
