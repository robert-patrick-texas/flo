package model

import (
	"testing"
	"time"
)

func TestReadMoment(t *testing.T) {
	zone := func(name string) *time.Location {
		z, err := time.LoadLocation(name)
		if err != nil {
			t.Fatal(err)
		}
		return z
	}
	now := time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC) // 10:00 in New York
	for _, c := range []struct{ zone, typed, want string }{
		{"America/New_York", "2026-12-14", "2026-12-14T05:00:00Z"},
		{"America/New_York", "2026-07-14", "2026-07-14T04:00:00Z"},
		{"America/New_York", "2026-12-14T10:05", "2026-12-14T15:05:00Z"},
		{"America/New_York", "2026-12-14 10:05:30", "2026-12-14T15:05:30Z"},
		{"America/New_York", "2026-12-14T10:05:00Z", "2026-12-14T10:05:00Z"},
		{"America/New_York", "2026-12-14T10:05:00+02:00", "2026-12-14T08:05:00Z"},
		{"America/New_York", "09:59", "2026-12-26T14:59:00Z"},
		{"America/New_York", "10:00", "2026-12-26T15:00:00Z"},
		{"America/New_York", "10:05", "2026-12-25T15:05:00Z"},    // it is not 10:05 yet today
		{"America/Havana", "2026-03-08", "2026-03-08T05:00:00Z"}, // the clocks skip this midnight
		{"UTC", "15:00:00", "2026-12-26T15:00:00Z"},
	} {
		got, ok := ReadMoment(c.typed, now, zone(c.zone))
		if !ok || got.Format(time.RFC3339) != c.want {
			t.Errorf("%s in %s is %s (%v), want %s", c.typed, c.zone, got.Format(time.RFC3339), ok, c.want)
		}
	}
	// An end without a date is the first such time after the start. A start at 22:00 was yesterday.
	for _, c := range []struct{ from, to, want string }{{"10:00", "23:59", "2026-12-27T04:59:00Z"}, {"09:00", "10:30", "2026-12-26T15:30:00Z"}, {"22:00", "06:00", "2026-12-26T11:00:00Z"}, {"10:00", "10:00", "2026-12-27T15:00:00Z"},
		{"2026-12-14T08:00", "09:00:30", "2026-12-14T14:00:30Z"}, {"2026-03-07T12:00", "11:00", "2026-03-08T15:00:00Z"}, {"08:00", "2026-12-26", "2026-12-26T05:00:00Z"}} {
		from, _ := ReadMoment(c.from, now, zone("America/New_York"))
		if to, ok := ReadEnd(c.to, from, now, zone("America/New_York")); !ok || to.Format(time.RFC3339) != c.want {
			t.Errorf("from %s to %s ends at %s (%v), want %s", c.from, c.to, to.Format(time.RFC3339), ok, c.want)
		}
	}
	for _, typed := range []string{"", "yesterday", "25:00", "2026-13-01", "10"} {
		if got, ok := ReadMoment(typed, now, time.UTC); ok {
			t.Errorf("%q gave %s", typed, got)
		}
	}
}

// Twice a year the clock shows an hour twice, or skips one. A time that it skips means the same as on the pages: 02:30 gives 03:30.
func TestTypedTimesAroundAClockChange(t *testing.T) {
	const newYork, chicago, berlin, lordHowe = "America/New_York", "America/Chicago", "Europe/Berlin", "Australia/Lord_Howe"
	for _, c := range []struct{ zone, now, from, to, wantFrom, wantTo string }{
		// The hour that comes twice: the first such time after the start.
		{newYork, "2026-11-05T12:00:00Z", "2026-11-01T01:10:00-04:00", "01:45", "2026-11-01T05:10:00Z", "2026-11-01T05:45:00Z"},
		{newYork, "2026-11-05T12:00:00Z", "2026-11-01T01:50:00-04:00", "01:45", "2026-11-01T05:50:00Z", "2026-11-01T06:45:00Z"},
		{newYork, "2026-11-05T12:00:00Z", "2026-11-01T01:10:00-05:00", "01:45", "2026-11-01T06:10:00Z", "2026-11-01T06:45:00Z"},
		{newYork, "2026-11-05T12:00:00Z", "2026-11-01T01:50:00-05:00", "01:45", "2026-11-01T06:50:00Z", "2026-11-02T06:45:00Z"},
		{newYork, "2026-11-05T12:00:00Z", "2026-10-31T22:00", "01:45", "2026-11-01T02:00:00Z", "2026-11-01T05:45:00Z"},
		{lordHowe, "2026-04-08T12:00:00Z", "2026-04-05T01:50:00+11:00", "01:45", "2026-04-04T14:50:00Z", "2026-04-04T15:15:00Z"},
		// And the last such time before now.
		{chicago, "2026-11-01T07:50:00Z", "01:30", "01:40", "2026-11-01T07:30:00Z", "2026-11-01T07:40:00Z"},
		{chicago, "2026-11-01T07:20:00Z", "01:30", "01:10", "2026-11-01T06:30:00Z", "2026-11-01T07:10:00Z"},
		{chicago, "2026-11-01T06:20:00Z", "01:30", "01:40", "2026-10-31T06:30:00Z", "2026-10-31T06:40:00Z"},
		// With its date it is the one that the pages take.
		{newYork, "2026-11-05T12:00:00Z", "2026-11-01T01:30", "03:00", "2026-11-01T05:30:00Z", "2026-11-01T08:00:00Z"},
		{berlin, "2026-11-05T12:00:00Z", "2026-10-25T02:30", "03:00", "2026-10-25T01:30:00Z", "2026-10-25T02:00:00Z"},
		// The hour that the clock skips.
		{newYork, "2026-03-10T12:00:00Z", "2026-03-08T02:30", "2026-03-08 04:00", "2026-03-08T07:30:00Z", "2026-03-08T08:00:00Z"},
		{berlin, "2026-03-30T12:00:00Z", "2026-03-29T02:30", "04:00", "2026-03-29T01:30:00Z", "2026-03-29T02:00:00Z"},
		{newYork, "2026-03-10T12:00:00Z", "2026-03-08T01:45", "02:15", "2026-03-08T06:45:00Z", "2026-03-08T07:15:00Z"},
		{newYork, "2026-03-10T12:00:00Z", "2026-03-08T01:10", "02:30", "2026-03-08T06:10:00Z", "2026-03-08T07:30:00Z"},
		{newYork, "2026-03-08T14:00:00Z", "02:30", "03:45", "2026-03-08T07:30:00Z", "2026-03-08T07:45:00Z"},
	} {
		zone, err := time.LoadLocation(c.zone)
		if err != nil {
			t.Fatal(err)
		}
		now, _ := time.Parse(time.RFC3339, c.now)
		from, okFrom := ReadMoment(c.from, now, zone)
		to, okTo := ReadEnd(c.to, from, now, zone)
		if got := [2]string{from.Format(time.RFC3339), to.Format(time.RFC3339)}; !okFrom || !okTo || got != [2]string{c.wantFrom, c.wantTo} {
			t.Errorf("%s: %s to %s is %s, want %s to %s", c.zone, c.from, c.to, got, c.wantFrom, c.wantTo)
		}
	}
}
