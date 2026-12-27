package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/mockapi"
)

func TestATimeThatNobodyReads(t *testing.T) {
	for _, args := range []string{"top apps --from yesterday", "top apps --from 09:00 --to 25:00", "explain --interface s01-wan-r01:Te0/0/1 --at 2026-13-01"} {
		if _, errOut, code := runMock(t, "", strings.Fields(args)...); code != ExitUsage || !strings.Contains(errOut, timeForm) {
			t.Errorf("%s ended with %d: %s", args, code, errOut)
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
