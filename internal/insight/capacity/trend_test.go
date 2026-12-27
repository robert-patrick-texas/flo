package capacity

import (
	"math"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

const gigabit = 1_000_000_000

// grown makes what the counters of a line said over the window: of(day) bit/s in the busy hours of each day, and a tenth at night.
func grown(w *span, rate uint64, of func(day int) float64) *measured {
	m := &measured{circuit: model.Circuit{RateIn: rate, RateOut: rate}, counters: true, way: [3]*way{model.In: newWay(rate, w.from, w.to, time.Hour), model.Out: newWay(rate, w.from, w.to, time.Hour)}}
	for at := w.from; at.Before(w.to); at = at.Add(time.Hour) {
		bits := of(int(at.Sub(w.from) / (24 * time.Hour)))
		if bits < 0 {
			continue
		}
		if at.Hour() < 8 || at.Hour() > 17 {
			bits /= 10
		}
		m.way[model.In].add(step(at, 3600, bits))
		m.way[model.Out].add(step(at, 3600, 1e6))
	}
	return m
}

func TestGrowth(t *testing.T) {
	w := newWindow(time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC), time.UTC) // the last day is Monday, December 21, day 59 or 60
	last := int(w.to.Sub(w.from)/(24*time.Hour)) - 1
	noise := rand.New(rand.NewPCG(1, 2))
	for name, c := range map[string]struct {
		rate   uint64
		of     func(int) float64
		full   string
		grows  float64 // -1: not known
		steady bool
		words  string
	}{
		"5 Mbps a day, 600 Mbps now": {gigabit, func(d int) float64 { return 600e6 - 5e6*float64(last-d) }, "2027-03-11", 0.25, false, "goes on growing"},
		"holidays do not bend it": {gigabit, func(d int) float64 {
			if d%9 == 0 {
				return 20e6
			}
			return 600e6 - 5e6*float64(last-d)
		}, "2027-03-11", 0.25, false, "goes on growing"},
		"only noise":       {gigabit, func(int) float64 { return 500e6 + 50e6*noise.Float64() }, "", 0, true, "usual ups and downs"},
		"it shrinks":       {gigabit, func(d int) float64 { return 600e6 - 5e6*float64(d) }, "", -0.5, false, "does not grow"},
		"slowly":           {gigabit, func(d int) float64 { return 100e6 + 0.1e6*float64(d) }, "", 0.03, false, "2 years"},
		"over the rate":    {gigabit, func(d int) float64 { return 1.2e9 + 1e6*float64(d) }, "2026-12-21", 0.02, false, "already"},
		"no rate":          {0, func(d int) float64 { return 100e6 + 5e6*float64(d) }, "", 0.38, false, "rate of the circuit is not known"},
		"a week of days":   {gigabit, func(d int) float64 { return map[bool]float64{true: 500e6, false: -1}[d > last-7] }, "", -1, false, "No forecast yet"},
		"nothing at all":   {gigabit, func(int) float64 { return -1 }, "", -1, false, "No forecast yet"},
		"a line with none": {gigabit, func(int) float64 { return 0 }, "", 0, true, "usual ups and downs"},
	} {
		t.Run(name, func(t *testing.T) {
			var u apitypes.CircuitUse
			in, _ := w.grow(grown(w, c.rate, c.of), &u)
			full := ""
			if u.FullOn != nil {
				full = *u.FullOn
			}
			if full != c.full {
				t.Errorf("it is full on %q, want %q", full, c.full)
			}
			if got := known(u.Grows); math.Abs(got-c.grows) > 0.02 {
				t.Errorf("it grows by %v, want %v", got, c.grows)
			}
			if u.Steady != c.steady || !strings.Contains(strings.Join(u.Assumptions, " "), c.words) {
				t.Errorf("steady %v, %q", u.Steady, u.Assumptions)
			}
			if in.FullOn != nil && (in.Over80On == nil || *in.Over80On > *in.FullOn) {
				t.Errorf("80%% on %v, and full on %s", in.Over80On, *in.FullOn)
			}
		})
	}
}

// TestAnIdleLine has nothing in both ways on all of its days, as a backup often has. That is known: it does not grow.
func TestAnIdleLine(t *testing.T) {
	w := newWindow(time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC), time.UTC)
	m := grown(w, gigabit, func(int) float64 { return 0 })
	m.way[model.Out] = m.way[model.In]
	var u apitypes.CircuitUse
	if w.grow(m, &u); known(u.Grows) != 0 || !u.Steady || u.Fills == "" || u.FullOn != nil {
		t.Errorf("it grows by %v, steady %v, fills %q, full on %v", known(u.Grows), u.Steady, u.Fills, u.FullOn)
	}
}

// TestFullOnAWeekend: a line that is full already is so since the last working day, because the page holds the date against that day.
func TestFullOnAWeekend(t *testing.T) {
	w := newWindow(time.Date(2026, 12, 27, 14, 0, 0, 0, time.UTC), time.UTC) // a Sunday
	var u apitypes.CircuitUse
	in, _ := w.grow(grown(w, gigabit, func(int) float64 { return 1.2e9 }), &u)
	if last := w.days[len(w.days)-1]; last != "2026-12-25" || in.FullOn == nil || *in.FullOn != last || *in.Over80On != last || *u.FullOn != last {
		t.Errorf("the last working day is %s. Over 80%% on %v, full on %v", last, in.Over80On, in.FullOn)
	}
	in, _ = w.grow(grown(w, gigabit, func(d int) float64 { return 790e6 + 5e6*float64(d-60) }), &u)
	if in.Over80On == nil || *in.Over80On != "2026-12-29" { // counted from today, and not from Friday
		t.Errorf("10 Mbps below 80%%, and 5 Mbps more each day: over 80%% on %v", in.Over80On)
	}
}

// TestNoiseGivesNoDate: the line goes up a little, by less than the days differ.
func TestNoiseGivesNoDate(t *testing.T) {
	var after []float64
	var busy []*float64
	for i := range 43 {
		after, busy = append(after, float64(i)), append(busy, new(500+100*float64(i*7%11)+0.5*float64(i)))
	}
	l := fit(after, busy)
	if l.slope <= 0 || l.clear {
		t.Fatalf("this is not the case that the test needs: %+v", l)
	}
	if days, ok := l.reaches(l.on(42)+10*l.slope, 42); ok {
		t.Errorf("it names a day in %v days", days)
	}
}

// TestTheDaysOfTheLine are the working days, in the time zone of flo. A day with a gap of 5 hours is not known.
func TestTheDaysOfTheLine(t *testing.T) {
	zone, err := time.LoadLocation("America/Chicago")
	if err != nil {
		t.Fatal(err)
	}
	w := newWindow(time.Date(2026, 11, 9, 14, 40, 0, 0, zone), zone) // the clocks went back on November 1
	if first, last := w.days[0], w.days[len(w.days)-1]; first != "2026-09-10" || last != "2026-11-09" || len(w.days) != 43 {
		t.Errorf("%d days from %s to %s", len(w.days), first, last)
	}
	x := newWay(gigabit, w.from, w.to, time.Hour)
	gap := time.Date(2026, 10, 6, 9, 0, 0, 0, zone)
	for at := w.from; at.Before(w.to); at = at.Add(time.Hour) {
		if at.Before(gap) || !at.Before(gap.Add(5*time.Hour)) {
			x.add(step(at, 3600, 1000))
		}
	}
	for i, b := range w.busy(x) {
		if missing := w.days[i] == "2026-10-06" || w.days[i] == "2026-11-09"; (b == nil) != missing { // today has not 20 hours yet
			t.Errorf("%s: %v", w.days[i], b)
		}
	}
}

func TestMiddle(t *testing.T) {
	for _, c := range []struct {
		weeks []float64
		want  float64
	}{{nil, -1}, {[]float64{5}, -1}, {[]float64{5, 7}, 6}, {[]float64{9, 1, 5}, 5}, {[]float64{100, 1, 3, 5}, 4}} {
		if got := known(Middle(c.weeks)); got != c.want {
			t.Errorf("of %v it is %v, want %v", c.weeks, got, c.want)
		}
	}
}

// TestEarlier is the same hour of the clock, also over a change of the clocks.
func TestEarlier(t *testing.T) {
	zone, err := time.LoadLocation("America/Chicago")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 3, 10, 0, 0, 0, zone)
	if got := Earlier(now, 1, zone); got.Hour() != 10 || got.Day() != 27 || now.Sub(got) != 7*24*time.Hour+time.Hour {
		t.Errorf("a week before %s is %s", now, got)
	}
}
