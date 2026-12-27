package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/mockapi"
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
	// An end without a date is the first such time after the start. A start at 22:00 was yesterday.
	for _, c := range []struct{ from, to, want string }{{"10:00", "23:59", "2026-12-27T04:59:00Z"}, {"09:00", "10:30", "2026-12-26T15:30:00Z"}, {"22:00", "06:00", "2026-12-26T11:00:00Z"}, {"10:00", "10:00", "2026-12-27T15:00:00Z"},
		{"2026-12-14T08:00", "09:00:30", "2026-12-14T14:00:30Z"}, {"2026-03-07T12:00", "11:00", "2026-03-08T15:00:00Z"}, {"08:00", "2026-12-26", "2026-12-26T05:00:00Z"}} {
		from, err := typedTime(c.from, now, zone("America/New_York"))
		if err != nil {
			t.Fatal(err)
		}
		if to, err := typedEnd(c.to, from, now, zone("America/New_York")); err != nil || to.Format(time.RFC3339) != c.want {
			t.Errorf("from %s to %s ends at %s (%v), want %s", c.from, c.to, to.Format(time.RFC3339), err, c.want)
		}
	}
	for _, typed := range []string{"", "yesterday", "25:00", "2026-13-01", "10"} {
		if got, err := typedTime(typed, now, time.UTC); err == nil || exitCode(err) != ExitUsage {
			t.Errorf("%q gave %s and %v", typed, got, err)
		}
	}
}

// The command of the help at 10:00, and one to an hour that comes later today.
func TestAPeriodThatEndsLaterToday(t *testing.T) {
	for _, args := range []string{"compare sites --from 10:00 --to 11:00 --with previous", "compare sites --from 10:00 --to 23:59 --with previous", "tag rebuild teams-unmarked --from 09:00 --to 11:00 --dry-run"} {
		now := func() time.Time { return mockapi.Now.Add(30 * time.Minute) } // 10:30
		if errOut, code := runAt(t, now, strings.Fields(args)...); code == ExitUsage {
			t.Errorf("%s ended with %d: %s", args, code, errOut)
		}
	}
}

// Another length would look like a change: an hour against five hours.
func TestTwoPeriodsHaveTheSameLength(t *testing.T) {
	for args, same := range map[string]bool{
		"--from 2026-12-14T01:30 --to 2026-12-14T02:30 --with-from 2026-12-13T21:30 --with-to 2026-12-14T02:30": false,
		"--last 30m --with-from 2026-12-14 --with-to 2026-12-15":                                                false,
		"--from 2026-12-14 --to 2026-12-15 --with-from 2026-12-01 --with-to 2026-12-08":                         false,
		"--last 30m --with-from 08:00 --with-to 08:30":                                                          true,
		"--from 2026-11-01 --to 2026-11-02 --with-from 2026-10-25 --with-to 2026-10-26":                         true, // a day with 25 hours
	} {
		_, errOut, code := runMock(t, "", append([]string{"compare", "sites"}, strings.Fields(args)...)...)
		if same != (code == ExitOK) || !same && (code != ExitUsage || !strings.Contains(errOut, "the same length")) {
			t.Errorf("%s ended with %d: %s", args, code, errOut)
		}
	}
}
