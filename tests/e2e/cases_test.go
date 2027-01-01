//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/truth"
)

// clockAhead is the one case that takes its real time, 9 minutes: a clock that is ahead shows only against the clock of the system.
const clockAhead = "case-clock-ahead"

// TestPT02HardCases is PT-02. Each hard case and each usual flow has the right total. Where the scenario takes something
// away on purpose, the total is lower by exactly that, and the answer says that it is not complete.
func TestPT02HardCases(t *testing.T) {
	t.Parallel()
	for _, pattern := range []string{"case-*", "flow-*"} {
		files, err := filepath.Glob(filepath.Join(scenarios, pattern+".toml"))
		if err != nil || len(files) == 0 {
			t.Fatalf("no scenarios %s: %v", pattern, err)
		}
		for _, file := range files {
			name := strings.TrimSuffix(filepath.Base(file), ".toml")
			t.Run(name, func(t *testing.T) {
				if name == clockAhead && os.Getenv("FLO_TEST_SLOW") == "" {
					t.Skip("it takes 9 minutes: FLO_TEST_SLOW=1 runs it. TestClocks in internal/exporter has the case with a clock of its own")
				}
				t.Parallel()
				p := play(t, name)
				if truth.MustShow(p.truth) == p.truth.Total {
					p.equal(t)
				} else {
					p.lacks(t)
					p.minutes(t, 1)
				}
				p.complete(t)
				if name == clockAhead {
					p.reportsClock(t, "s03-wan-r01")
				}
			})
		}
	}
}

// reportsClock wants the event about the clock of one router, and of no other one.
func (p *played) reportsClock(t *testing.T, router string) {
	t.Helper()
	for _, r := range p.settings.Routers {
		n, err := chdb.Number(t.Context(), p.flows, fmt.Sprintf("SELECT count() AS n FROM router_event WHERE kind = 'clock' AND router = %d", r.ID))
		if err != nil {
			t.Fatal(err)
		}
		if (n > 0) != (r.Name == router) {
			t.Errorf("flod reported the clock of %s %d times", r.Name, n)
		}
	}
}
