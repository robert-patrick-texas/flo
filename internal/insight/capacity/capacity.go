// Package capacity holds each circuit against its rate: how full it is, when it was, how it grows, and what is usual at an hour of
// the week. The numbers of a line come from the counters of its interface where they are known, else from the flows.
//
// Each way of a circuit has the whole rate for itself. In and out are never added up.
package capacity

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

// Service answers the questions of the page Capacity.
type Service struct {
	Questions *query.Querier
	Settings  model.SettingsSource
	// Step is the time between two readings of a counter.
	Step func() time.Duration
	// Stored gives the circuits as people see them, by ID.
	Stored func(context.Context, model.Viewer) (map[int64]apitypes.Circuit, error)
}

const (
	longest    = 31 * 24 * time.Hour // that a circuit is measured over
	maxItems   = 2000                // as in the contract
	maxBeside  = 50
	maxPoints  = 800
	goodEnough = 0.9 // of the period, or of what the flows know of it: with that much of its counters, a circuit goes by them
	// late is how long the newest reading can take to arrive, at least. vakr gives those of its routers every 5 minutes.
	late = 10 * time.Minute
)

// measured is what is known of one circuit in a period.
type measured struct {
	circuit  model.Circuit
	way      [3]*way // by model.Direction
	counters bool
	share    float64 // of the period
	since    time.Time
	seen     query.CapacitySeen // where the flows measured
}

func (m *measured) known() float64 { return min(m.way[model.In].known, m.way[model.Out].known) }

// lines makes an empty measure of each circuit. Two circuits can end on one interface.
func lines(circuits []model.Circuit, from, to time.Time, cell time.Duration) (all []*measured, byLine map[uint32][]*measured, ids []uint32) {
	byLine = map[uint32][]*measured{}
	for _, c := range circuits {
		m := &measured{circuit: c, way: [3]*way{model.In: newWay(c.RateIn, from, to, cell), model.Out: newWay(c.RateOut, from, to, cell)}}
		all = append(all, m)
		if c.Interface == 0 {
			continue
		}
		if byLine[c.Interface] == nil {
			ids = append(ids, c.Interface)
		}
		byLine[c.Interface] = append(byLine[c.Interface], m)
	}
	return all, byLine, ids
}

// measure reads what circuits carried: from the counters, and where those know much less than the flows, from the flows. A little less
// is normal: the newest reading comes late, and must not change every figure for that.
func (s *Service) measure(ctx context.Context, v model.Viewer, circuits []model.Circuit, from, to time.Time, cell time.Duration) ([]*measured, error) {
	readings, minutes := time.Duration(0), query.CapacityMinutes
	if cell == time.Hour {
		readings, minutes = time.Hour, time.Hour
	}
	all, byLine, ids := lines(circuits, from, to, cell)
	add := func(to map[uint32][]*measured) func(query.CapacityStep) {
		return func(x query.CapacityStep) {
			for _, m := range to[x.Interface] {
				m.way[x.Direction].add(x)
			}
		}
	}
	if err := s.Questions.CapacityCounters(ctx, v, ids, from, to, readings, add(byLine)); err != nil {
		return nil, err
	}
	place := map[uint32]int{}
	var open []model.Circuit
	wait := max(late, 2*s.Step())
	for i, m := range all {
		m.counters, m.since, m.share = m.known() > 0, from, min(m.way[model.In].read(wait), m.way[model.Out].read(wait))
		if m.share < goodEnough {
			place[m.circuit.ID] = i
			open = append(open, m.circuit)
		}
	}
	other, byLine, ids := lines(open, from, to, cell)
	seen, since, err := s.Questions.CapacityFlows(ctx, v, ids, from, to, minutes, add(byLine))
	if err != nil {
		return nil, err
	}
	for _, m := range other {
		if i := place[m.circuit.ID]; all[i].known() < goodEnough*m.known() {
			m.since = since
			if x := s.Questions.Interface(m.circuit.Interface); x != nil {
				m.seen = seen[x.Router]
			}
			m.share = m.seen.Share
			all[i] = m
		}
	}
	return all, nil
}

// Percentiles gives the 95th percentile of both ways of an interface, as the list of circuits has it for the same period.
type Percentiles struct {
	In, Out  *float64
	Mean     time.Duration // it is of means as long as this
	Counters bool          // the interface measured it. Else it is from the flows
}

// Percentiles takes means over an hour for a period that no circuit is measured over, and where the minutes are gone.
func (s *Service) Percentiles(ctx context.Context, v model.Viewer, line uint32, from, to time.Time) (p Percentiles, err error) {
	long := to.Sub(from)
	if long <= 0 {
		return Percentiles{Mean: quarter}, nil
	}
	if long <= longest {
		if p, err = s.percentiles(ctx, v, line, from, to, quarter, query.CapacityMinutes); err != nil || p.In != nil || p.Out != nil || long < time.Hour {
			return p, err
		}
	}
	return s.percentiles(ctx, v, line, from, to, time.Hour, time.Hour)
}

func (s *Service) percentiles(ctx context.Context, v model.Viewer, line uint32, from, to time.Time, mean, step time.Duration) (p Percentiles, err error) {
	if from, to, err = s.Questions.CapacityPeriod(model.TimeRange{From: from, To: to}, step); err != nil {
		return p, err
	}
	all, err := s.measure(ctx, v, []model.Circuit{{Interface: line}}, from, to, mean)
	if err != nil {
		return p, err
	}
	m := all[0]
	return Percentiles{m.way[model.In].percentile95(always), m.way[model.Out].percentile95(always), mean, m.counters}, nil
}

// Circuits holds each circuit of a selection against its rate, the fullest first.
func (s *Service) Circuits(ctx context.Context, v model.Viewer, in model.Focus) (*apitypes.CircuitUses, error) {
	list, unused, err := s.Questions.CapacityCircuits(ctx, v, in.Selection, in.Search)
	if err != nil {
		return nil, err
	}
	r, err := s.report(ctx, v, list, in.Time)
	if err != nil {
		return nil, err
	}
	if len(unused) > 0 {
		r.notes = append(r.notes, "The use of a circuit is that of all its traffic. "+strings.Join(unused, ", ")+" in the selection changes nothing here.")
	}
	if err := s.cover(ctx, v, r); err != nil {
		return nil, err
	}
	return &apitypes.CircuitUses{Items: r.items, Info: r.info}, nil
}

// Forecast says how one circuit does over time, and gives the other circuits of its site. Its info is about the one circuit: each of
// the others has its own coverage.
func (s *Service) Forecast(ctx context.Context, v model.Viewer, id int64, in model.Focus) (*apitypes.CircuitForecast, error) {
	now := s.Settings.Current()
	i := slices.IndexFunc(now.Circuits, func(c model.Circuit) bool { return int64(c.ID) == id })
	if i < 0 {
		return nil, apitypes.NotFound("circuit")
	}
	list := []model.Circuit{now.Circuits[i]}
	if site := s.siteOf(&now.Circuits[i]); site != 0 {
		for _, c := range now.Circuits {
			if int64(c.ID) != id && s.siteOf(&c) == site && len(list) <= maxBeside {
				list = append(list, c)
			}
		}
	}
	r, err := s.report(ctx, v, list, in.Time)
	if err != nil {
		return nil, err
	}
	out := &apitypes.CircuitForecast{Beside: []apitypes.CircuitUse{}, Days: r.days, InDays: r.in[uint32(id)], OutDays: r.out[uint32(id)]}
	found := false
	for _, u := range r.items {
		if u.Circuit.Id == id {
			out.Use, found = u, true
		} else {
			out.Beside = append(out.Beside, u)
		}
	}
	if !found {
		return nil, apitypes.NotFound("circuit") // deleted a moment ago
	}
	m := r.measured[slices.IndexFunc(r.measured, func(m *measured) bool { return int64(m.circuit.ID) == id })]
	r.measured = []*measured{m}
	if err := s.cover(ctx, v, r); err != nil {
		return nil, err
	}
	cells := (m.way[model.In].cells + maxPoints - 1) / maxPoints
	out.Start, out.Step = r.info.From.Truncate(quarter), int64(cells)*int64(quarter.Seconds())
	out.Info, out.Info.Step = r.info, out.Step
	out.In, out.Out = m.way[model.In].points(cells), m.way[model.Out].points(cells)
	return out, nil
}

// siteOf is the site of the router that a circuit ends on, or 0.
func (s *Service) siteOf(c *model.Circuit) uint32 {
	x := s.Questions.Interface(c.Interface)
	if x == nil {
		return 0
	}
	routers := s.Settings.Current().Routers
	if i := slices.IndexFunc(routers, func(r model.Router) bool { return r.ID == x.Router }); i >= 0 {
		return routers[i].Site
	}
	return 0
}

// report is what both routes give.
type report struct {
	items    []apitypes.CircuitUse
	info     model.Info
	notes    []string
	gaps     []string // when no collector ran
	dark     bool     // none ran in all of the period
	measured []*measured
	days     []string
	in, out  map[uint32]apitypes.BusyDays
}

func (s *Service) report(ctx context.Context, v model.Viewer, list []model.Circuit, time_ model.TimeRange) (*report, error) {
	from, to, err := s.Questions.CapacityPeriod(time_, query.CapacityMinutes)
	if err != nil {
		return nil, err
	}
	r := &report{items: []apitypes.CircuitUse{}, in: map[uint32]apitypes.BusyDays{}, out: map[uint32]apitypes.BusyDays{}}
	if r.gaps, r.dark, err = s.Questions.CapacityGaps(ctx, v, from, to); err != nil {
		return nil, err
	}
	if to.Sub(from) > longest {
		from = to.Add(-longest)
		r.notes = append(r.notes, "Circuits are measured over 31 days at most. The period begins on "+from.In(s.Questions.Zone()).Format("January 2")+".")
	}
	if len(list) > maxItems {
		r.notes = append(r.notes, "The list has the first "+format.Count(maxItems)+" of "+format.Plural(len(list), "circuit")+". Select a region or a site.")
		list = list[:maxItems]
	}
	stored, err := s.Stored(ctx, v)
	if err != nil {
		return nil, err
	}
	list = slices.DeleteFunc(slices.Clone(list), func(c model.Circuit) bool { _, there := stored[int64(c.ID)]; return !there })
	w := newWindow(to, s.Questions.Zone())
	var past []*measured
	var both sync.WaitGroup
	var failed error
	both.Go(func() { past, failed = s.measure(ctx, v, list, w.from, w.to, time.Hour) })
	r.measured, err = s.measure(ctx, v, list, from, to, quarter)
	both.Wait()
	if err = cmp.Or(err, failed); err != nil {
		return nil, err
	}
	r.days = w.days
	hours := business(from.Truncate(quarter), quarter, int(to.Sub(from)/quarter)+2, s.Questions.Zone())
	for i, m := range r.measured {
		u := apitypes.CircuitUse{Circuit: stored[int64(m.circuit.ID)], Site: s.Questions.Ref("site", s.siteOf(&m.circuit)), FromCounters: m.counters, Coverage: m.coverage(from, s.Questions.Zone(), r.gaps),
			In: m.way[model.In].answer(hours), Out: m.way[model.Out].answer(hours)}
		r.in[m.circuit.ID], r.out[m.circuit.ID] = w.grow(past[i], &u)
		r.items = append(r.items, u)
	}
	slices.SortStableFunc(r.items, func(a, b apitypes.CircuitUse) int {
		return cmp.Or(cmp.Compare(fullness(&b), fullness(&a)), strings.Compare(a.Circuit.Name, b.Circuit.Name))
	})
	r.info, err = s.Questions.CapacityInfo(ctx, from, to)
	return r, err
}

// fullness is the 95th percentile of the fuller way as a share of its rate. -1: not known, so it comes last.
func fullness(u *apitypes.CircuitUse) float64 {
	most := -1.0
	for _, w := range []apitypes.UseOneWay{u.In, u.Out} {
		if w.P95 != nil {
			most = max(most, *w.P95/float64(w.Rate))
		}
	}
	return most
}

// answer turns what is known of a way into the figures of the contract.
func (w *way) answer(hours []bool) apitypes.UseOneWay {
	u := apitypes.UseOneWay{Rate: int64(w.rate), P95: w.percentile95(always), BusinessP95: w.percentile95(func(i int) bool { return hours[i] })}
	if w.known > 0 {
		u.Average = new(w.total * 8 / w.known)
	}
	if w.peak < 0 {
		return u
	}
	u.Peak, u.PeakAt, u.MinutesOver80 = &w.peak, time.Unix(w.peakAt, 0).UTC(), new(int64(w.over80/60+0.5))
	return u
}
