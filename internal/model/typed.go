package model

import (
	"slices"
	"strings"
	"time"
)

// ReadMoment reads a time as a person types it, in the time zone of flo: 2026-12-14, 2026-12-14T10:05 or 10:05. A date alone is the
// start of that day, and a time alone the last time that the clock showed it.
func ReadMoment(text string, now time.Time, zone *time.Location) (at time.Time, ok bool) {
	text = strings.ToUpper(strings.TrimSpace(text))
	if t, err := time.Parse(time.RFC3339, text); err == nil {
		return t.UTC(), true
	}
	for _, form := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", time.DateTime, "2006-01-02 15:04", time.DateOnly} {
		if t, err := time.Parse(form, text); err == nil {
			return onWall(t, zone).UTC(), true
		}
	}
	for _, t := range slices.Backward(clockTimes(text, now.In(zone))) {
		if !t.After(now) {
			return t, true
		}
	}
	return time.Time{}, false
}

// ReadEnd reads the end of a period in the same way, but an end without a date is the first such time after the start, today or not.
func ReadEnd(text string, from, now time.Time, zone *time.Location) (at time.Time, ok bool) {
	for _, t := range clockTimes(strings.TrimSpace(text), from.In(zone)) {
		if t.After(from) {
			return t, true
		}
	}
	return ReadMoment(text, now, zone)
}

// clockTimes reads a time without a date. It gives when the clock shows it on the day of another time, on the day before and on the
// day after, the first one first. In the hour that comes twice in autumn it has both.
func clockTimes(text string, day time.Time) (at []time.Time) {
	t, err := time.Parse("15:04", text)
	if err != nil {
		if t, err = time.Parse(time.TimeOnly, text); err != nil {
			return nil
		}
	}
	zone := day.Location()
	for plus := -1; plus <= 1; plus++ {
		wall := time.Date(day.Year(), day.Month(), day.Day()+plus, t.Hour(), t.Minute(), t.Second(), 0, time.UTC)
		at = append(at, onWall(wall, zone).UTC())
		for _, near := range []int{-1, 1} { // by the clock before a change, and by the one after it
			if t := wall.Add(-ahead(wall.AddDate(0, 0, near).In(zone))); t.Add(ahead(t.In(zone))).Equal(wall) {
				at = append(at, t)
			}
		}
	}
	slices.SortFunc(at, time.Time.Compare)
	return at
}

// onWall gives the time at which the clock of a zone shows what wall shows in UTC. In an hour that the clock skips, 02:30 gives
// 03:30, as on the pages: as long after the change.
func onWall(wall time.Time, zone *time.Location) time.Time {
	t := time.Date(wall.Year(), wall.Month(), wall.Day(), wall.Hour(), wall.Minute(), wall.Second(), wall.Nanosecond(), zone)
	return t.Add(max(0, wall.Sub(t)-ahead(t)))
}

// ahead is how far the clock of a time is ahead of UTC.
func ahead(t time.Time) time.Duration {
	_, seconds := t.Zone()
	return time.Duration(seconds) * time.Second
}
