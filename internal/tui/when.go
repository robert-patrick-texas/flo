package tui

import (
	"fmt"
	"time"
)

// Times are in the time zone of flo, and not in that of the terminal (D-14).

func (m *Model) clock(t time.Time) string   { return t.In(m.Zone).Format("15:04") }
func (m *Model) seconds(t time.Time) string { return t.In(m.Zone).Format(time.TimeOnly) }

// exact has its day when that is not today: old data must not read as that of this moment.
func (m *Model) exact(t time.Time) string {
	if m.day(t) == m.day(m.now()) {
		return m.seconds(t)
	}
	return m.day(t) + ", " + m.seconds(t)
}

// moment is a time that stands alone: "Dec 26, 09:58 EST".
func (m *Model) moment(t time.Time) string {
	if t.IsZero() {
		return "not known"
	}
	return m.day(t) + t.In(m.Zone).Format(", 15:04 MST")
}

// day has its year when that is not this one.
func (m *Model) day(t time.Time) string {
	t = t.In(m.Zone)
	if t.Year() != m.now().In(m.Zone).Year() {
		return t.Format("Jan 2, 2006")
	}
	return t.Format("Jan 2")
}

// period is "Dec 26, 09:58 to 10:58 EST". Over a change of the clocks both ends have their zone.
func (m *Model) period(from, to time.Time) string {
	a, b := from.In(m.Zone), to.In(m.Zone)
	start, end := m.day(a)+", "+m.clock(a), m.clock(b)
	if a.YearDay() != b.YearDay() || a.Year() != b.Year() {
		end = m.day(b) + ", " + end
	}
	if zone := a.Format("MST"); zone != b.Format("MST") {
		start += " " + zone
	}
	return start + " to " + end + b.Format(" MST")
}

// length is "40 s", "12 minutes", "3 hours" or "14 days".
func length(d time.Duration) string {
	s := max(0, d.Round(time.Second))
	switch {
	case s < 2*time.Minute:
		return fmt.Sprintf("%.0f s", s.Seconds())
	case s < 2*time.Hour:
		return fmt.Sprintf("%.0f minutes", s.Minutes())
	case s < 48*time.Hour:
		return fmt.Sprintf("%.0f hours", s.Hours())
	}
	return fmt.Sprintf("%.0f days", s.Hours()/24)
}
