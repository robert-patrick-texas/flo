package model

import (
	"strings"
	"time"
)

// ReadMoment reads a time as a person types it, in the time zone of flo: 2026-12-14, 2026-12-14T10:05 or 10:05. A date alone is the
// start of that day, and a time alone the last time that the clock showed it.
func ReadMoment(text string, now time.Time, zone *time.Location) (at time.Time, ok bool) {
	text = strings.ToUpper(strings.TrimSpace(text))
	for _, form := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04", time.DateTime, "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(form, text, zone); err == nil {
			return t.UTC(), true
		}
	}
	if t, err := time.ParseInLocation(time.DateOnly, text, zone); err == nil {
		if t.Hour() == 23 { // the clocks skip this midnight: the day begins with the change
			_, t = t.ZoneBounds()
		}
		return t.UTC(), true
	}
	on, ok := clockTime(text)
	if !ok {
		return time.Time{}, false
	}
	if today := on(now.In(zone), 0); !today.After(now) {
		return today, true
	}
	return on(now.In(zone), -1), true
}

// ReadEnd reads the end of a period in the same way, but an end without a date is the first such time after the start, today or not.
func ReadEnd(text string, from, now time.Time, zone *time.Location) (at time.Time, ok bool) {
	on, ok := clockTime(strings.TrimSpace(text))
	if !ok {
		return ReadMoment(text, now, zone)
	}
	if same := on(from.In(zone), 0); same.After(from) {
		return same, true
	}
	return on(from.In(zone), 1), true
}

// clockTime reads a time without a date. It gives that time on the day of another one, or some days from it.
func clockTime(text string) (on func(day time.Time, plus int) time.Time, ok bool) {
	for _, form := range []string{"15:04", time.TimeOnly} {
		if t, err := time.Parse(form, text); err == nil {
			return func(d time.Time, plus int) time.Time {
				return time.Date(d.Year(), d.Month(), d.Day()+plus, t.Hour(), t.Minute(), t.Second(), 0, d.Location()).UTC()
			}, true
		}
	}
	return nil, false
}
