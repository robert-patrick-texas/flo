package capacity

import (
	"fmt"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// span is the time that the straight lines look back over: whole days up to the end of the period.
type span struct {
	*calendar
	from, to time.Time
	today    float64
}

func newWindow(end time.Time, zone *time.Location) *span {
	w := &span{to: end.Truncate(time.Hour)}
	y, m, d := w.to.Add(-1).In(zone).Date()
	w.from = time.Date(y, m, d-window, 0, 0, 0, 0, zone).Truncate(time.Hour).UTC()
	w.calendar = newCalendar(w.from, w.to, zone)
	w.today = w.calendar.today(w.from, zone)
	return w
}

// grow says how a circuit grows, and when it will be full, with the assumptions in words.
func (w *span) grow(m *measured, u *apitypes.CircuitUse) (in, out apitypes.BusyDays) {
	in, inLine := w.answer(m.way[model.In], w.today)
	out, outLine := w.answer(m.way[model.Out], w.today)
	days, l, rate, word := in, inLine, m.way[model.In].rate, "inbound"
	u.Fills = apitypes.CircuitUseFillsIn
	if l == nil || outLine != nil && w.sooner(out, outLine, m.way[model.Out].rate, in, inLine, rate) {
		days, l, rate, word = out, outLine, m.way[model.Out].rate, "outbound"
		u.Fills = apitypes.CircuitUseFillsOut
	}
	if l == nil {
		u.Fills = ""
		u.Assumptions = []string{fmt.Sprintf("No forecast yet: flo needs %d working days of the last %d, with %d known hours in each.", fewest, window, fullDay)}
		return in, out
	}
	u.FullOn, u.Steady = days.FullOn, !l.clear
	switch now := l.on(w.today); {
	case now > 0:
		u.Grows = new(l.slope * month / now)
	case l.slope <= 0:
		u.Grows = new(0.0) // an idle line stays idle. From nothing upward, no share says how much
	}
	u.Assumptions = []string{
		fmt.Sprintf("Straight line through the busy hour of %d working days, %s: the way that fills first.", l.days, word),
		"The busy hour of a day is the 95th percentile of its hours. Holidays count as working days.",
		w.outlook(l, rate, days.FullOn),
	}
	if !m.counters {
		u.Assumptions = append(u.Assumptions, "From flows, which leave out framing. The line carries a little more, so it is full a little earlier.")
	}
	return in, out
}

// outlook says why there is a date, or why not.
func (w *span) outlook(l *line, rate float64, full *string) string {
	switch {
	case rate == 0:
		return "The rate of the circuit is not known, so there is no date."
	case l.on(w.today) >= rate:
		return "The line is at the rate already."
	case full != nil:
		return "It goes on growing by the same amount each day, and the rate stays the same."
	case !l.clear:
		return "The change is no more than the usual ups and downs, so there is no date."
	case l.slope <= 0:
		return "It does not grow, so there is no date."
	}
	return "At this pace it is not full within 2 years."
}

// sooner says whether the first way fills before the second one: by its date, else by how full it is.
func (w *span) sooner(a apitypes.BusyDays, al *line, aRate float64, b apitypes.BusyDays, bl *line, bRate float64) bool {
	switch {
	case a.FullOn != nil && b.FullOn != nil && *a.FullOn != *b.FullOn:
		return *a.FullOn < *b.FullOn
	case (a.FullOn != nil) != (b.FullOn != nil):
		return a.FullOn != nil
	case aRate == 0 || bRate == 0:
		return al.on(w.today) > bl.on(w.today)
	}
	return al.on(w.today)/aRate > bl.on(w.today)/bRate
}
