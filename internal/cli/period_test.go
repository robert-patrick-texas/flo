package cli

import (
	"testing"
	"time"
)

func TestTypedTime(t *testing.T) {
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
		got, err := typedTime(c.typed, now, zone(c.zone))
		if err != nil || got.Format(time.RFC3339) != c.want {
			t.Errorf("%s in %s is %s (%v), want %s", c.typed, c.zone, got.Format(time.RFC3339), err, c.want)
		}
	}
	for _, typed := range []string{"", "yesterday", "25:00", "2026-13-01", "10"} {
		if got, err := typedTime(typed, now, time.UTC); err == nil || exitCode(err) != ExitUsage {
			t.Errorf("%q gave %s and %v", typed, got, err)
		}
	}
}
