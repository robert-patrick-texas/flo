//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/truth"
)

// TestPT02HardCases is PT-02. Each hard case and each usual flow has the right total. Where the scenario takes something
// away on purpose, the total is lower by exactly that, and the answer says that it is not complete.
func TestPT02HardCases(t *testing.T) {
	for _, pattern := range []string{"case-*", "flow-*"} {
		files, err := filepath.Glob(filepath.Join(scenarios, pattern+".toml"))
		if err != nil || len(files) == 0 {
			t.Fatalf("no scenarios %s: %v", pattern, err)
		}
		for _, file := range files {
			name := strings.TrimSuffix(filepath.Base(file), ".toml")
			t.Run(name, func(t *testing.T) {
				if name == "case-clock-ahead" {
					t.Skip("it needs the clock of the system and 5 minutes of real time: TestClocks in cmd/flod has the case")
				}
				t.Parallel()
				p := play(t, name)
				if truth.MustShow(p.truth) == p.truth.Total {
					p.equal(t)
				} else {
					p.lacks(t)
				}
				p.complete(t)
			})
		}
	}
}
