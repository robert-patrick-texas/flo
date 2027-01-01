package rebuild

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// The totals by server follow a corrected day when flod delivers again. Until they are right the day counts as half corrected, also when the job fails
// there, and the next try makes them. internal/jobs/servercount has the test of the totals themselves.
func TestTheTotalsByServerFollowACorrection(t *testing.T) {
	t.Parallel()
	run := scenario(t, "case-not-set")
	right := run.Network.Settings
	wrong := clone(t, right)
	ids := without("s03-wan-r01", model.RoleNotSet)(wrong)
	a := collected(t, run, wrong)
	a.deliver(0)
	from := run.Scenario.From
	raw, err := json.Marshal(settings.RoleRebuild{Interfaces: ids, Rebuild: apitypes.Rebuild{Kind: "role", From: from.Add(-time.Hour), To: from.Add(2 * time.Hour)}})
	must(t, err)
	f := &flod{world: a, version: right.Version}
	r := a.rebuilder(testdb.Postgres(t), right, f)
	const half = "SELECT count() AS n FROM half_day"
	calls, fails := 0, true
	r.o.Counts = func(_ context.Context, begin, end time.Time) error {
		calls++
		if f.holding || a.count(half) == 0 {
			t.Errorf("flod is held: %v. Half corrected: %d", f.holding, a.count(half))
		}
		if begin.After(from.Add(-time.Hour)) || end.Before(from.Add(2*time.Hour)) || begin != begin.Truncate(hour) || end != end.Truncate(hour) {
			t.Errorf("from %s to %s", begin, end)
		}
		if fails {
			return errors.New("the disk is full")
		}
		return nil
	}
	if _, err := r.run(t.Context(), raw, func(float64) {}); err == nil || !strings.Contains(err.Error(), "Its servers, Host pairs and tunnels are not") {
		t.Errorf("the job says %v", err)
	}
	if a.count(half) == 0 {
		t.Error("the totals by server are not right, and nothing says so")
	}
	fails = false
	if _, err := r.run(t.Context(), raw, func(float64) {}); err != nil {
		t.Error(err)
	}
	if calls != 2 || a.count(half) != 0 {
		t.Errorf("%d calls, and %d days are half corrected", calls, a.count(half))
	}
	a.agrees()
}
