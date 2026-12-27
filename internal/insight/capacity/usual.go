package capacity

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

// What is usual at an hour of the week. Alerts of the kind unusual go by the same rule.
const (
	Weeks  = 4 // earlier weeks that say what is usual
	Fewest = 2 // of them that must be known
	// Sound is the coverage from which on an hour of the past counts.
	Sound = 0.95

	longestUsual = 24 // days: with an hour more in one of them, as many hours as one series has points
)

// Earlier is the same hour of the clock some weeks before.
func Earlier(t time.Time, weeks int, zone *time.Location) time.Time {
	t = t.In(zone)
	return time.Date(t.Year(), t.Month(), t.Day()-7*weeks, t.Hour(), t.Minute(), 0, 0, zone)
}

// Middle is the usual value: the median of the weeks that are known. nil: fewer than Fewest are.
func Middle(weeks []float64) *float64 {
	if len(weeks) < Fewest {
		return nil
	}
	return new(model.Median(slices.Clone(weeks)))
}

// Usual gives each hour of a period beside the same hour of the weeks before.
func (s *Service) Usual(ctx context.Context, v model.Viewer, in apitypes.UsualQuery) (*apitypes.Usual, error) {
	if in.Measure == apitypes.MeasureHosts && in.Direction != apitypes.UsualQueryDirectionIn && in.Direction != apitypes.UsualQueryDirectionOut {
		return nil, apitypes.NotPossible("Hosts of both ways are never added: a host can be on both sides.", "Choose in or out.")
	}
	from, to, notes, err := s.wholeHours(in)
	if err != nil {
		return nil, err
	}
	if in.Selection, err = s.Questions.Terms(ctx, v, apitypes.Focus{Selection: in.Selection, Search: in.Search}); err != nil {
		return nil, err
	}
	in.Search = ""
	if !from.Before(to) {
		return s.nothingUsual(ctx, from)
	}
	answers, faults := make([]*model.Answer, Weeks+1), make([]error, Weeks+1)
	var all sync.WaitGroup
	for w := range answers {
		all.Go(func() { answers[w], faults[w] = s.hours(ctx, v, in, s.earlier(from, w), s.earlier(to, w)) })
	}
	all.Wait()
	for _, err := range faults {
		if err != nil {
			return nil, err
		}
	}
	out := &apitypes.Usual{Start: from, Step: 3600, Info: answers[0].Info}
	past := make([]map[int64]hour, Weeks+1)
	for w := range answers {
		past[w] = values(answers[w], in.Direction)
	}
	poor := 0
	for at := from; at.Before(to); at = at.Add(time.Hour) {
		now := past[0][at.Unix()]
		if now.value != nil && !now.sound {
			poor++
		}
		var weeks []float64
		for w := 1; w <= Weeks; w++ {
			if h := past[w][s.earlier(at, w).Unix()]; h.value != nil && h.sound {
				weeks = append(weeks, *h.value)
			}
		}
		usual, low, high := Middle(weeks), (*float64)(nil), (*float64)(nil)
		if usual != nil {
			low, high = new(slices.Min(weeks)), new(slices.Max(weeks))
		}
		out.Value, out.Sound = append(out.Value, now.value), append(out.Sound, now.sound)
		out.Usual, out.Low, out.High = append(out.Usual, usual), append(out.Low, low), append(out.High, high)
		out.Weeks = max(out.Weeks, int64(len(weeks)))
	}
	if out.Weeks < Fewest {
		notes = append(notes, "Nothing is usual yet: flo needs the same hour of "+format.Plural(Fewest, "earlier week")+", and knows "+format.Count(float64(out.Weeks))+".")
	}
	if poor > 0 {
		notes = append(notes, format.Plural(poor, "hour")+" cannot be compared, because not all routers reported. The traffic can have been more.")
	}
	out.Info.Coverage.Notes = append(notes, out.Info.Coverage.Notes...)
	return out, nil
}

// nothingUsual is the answer for a period that has not begun.
func (s *Service) nothingUsual(ctx context.Context, from time.Time) (*apitypes.Usual, error) {
	info, err := s.Questions.CapacityInfo(ctx, from, from)
	info.Coverage = nothingYet
	return &apitypes.Usual{Start: from, Step: 3600, Info: info, Value: []*float64{}, Sound: []bool{}, Usual: []*float64{}, Low: []*float64{}, High: []*float64{}}, err
}

// wholeHours is the period that Usual compares.
func (s *Service) wholeHours(in apitypes.UsualQuery) (from, to time.Time, notes []string, err error) {
	if from, to, err = s.Questions.CapacityPeriod(in.Time, time.Hour); err != nil {
		return from, to, nil, err
	}
	if in.Measure == apitypes.MeasureBitsPerSecond || in.Measure == apitypes.MeasurePacketsPerSecond { // a rate of an hour that goes on is a rate too
		if _, end, _ := s.Questions.CapacityPeriod(in.Time, query.CapacityMinutes); end.After(to) {
			to = end
		}
	}
	if first := to.In(s.Questions.Zone()).AddDate(0, 0, -longestUsual).Add(time.Hour - 1).Truncate(time.Hour).UTC(); from.Before(first) {
		from = first
		notes = append(notes, "This compares 24 days at most. The period begins on "+from.In(s.Questions.Zone()).Format("January 2")+".")
	}
	return from, to, notes, nil
}

func (s *Service) earlier(t time.Time, weeks int) time.Time {
	return Earlier(t, weeks, s.Questions.Zone())
}

func (s *Service) hours(ctx context.Context, v model.Viewer, in apitypes.UsualQuery, from, to time.Time) (*model.Answer, error) {
	return s.Questions.Query(ctx, v, model.Query{Selection: in.Selection, Direction: apitypes.QueryDirection(in.Direction), Measure: in.Measure, Time: model.TimeRange{From: from, To: to},
		View: model.ViewFor(apitypes.QueryViewCounted, in.Selection), Kind: apitypes.QueryKindSeries, Step: 3600})
}

// hour is what is known of one hour. sound: nearly all of the routers reported in it, so it can be compared.
type hour struct {
	value *float64
	sound bool
}

// values gives the hours of a series by their time.
func values(a *model.Answer, direction apitypes.UsualQueryDirection) map[int64]hour {
	out := map[int64]hour{}
	for i := range int(a.Points) {
		in, other := model.At(a.Total.PointsIn, i), model.At(a.Total.PointsOut, i)
		h := hour{sound: value(model.At(a.Covered, i)) >= Sound}
		switch {
		case direction == apitypes.UsualQueryDirectionIn:
			h.value = in
		case direction == apitypes.UsualQueryDirectionOut:
			h.value = other
		case in != nil && other != nil:
			h.value = new(*in + *other)
		}
		out[a.PointAt(i).Unix()] = h
	}
	return out
}
