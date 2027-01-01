//go:build e2e

package e2e

import (
	"testing"

	"github.com/robert-patrick-texas/flo/internal/truth"
)

// TestPT01Totals is PT-01. flogen sends an hour, and then a day, of the whole network to flod. Every total, asked through
// the query layer, equals the truth file: in all, and by site, pair of sites, application, interface, organization, group,
// published list and host. Each minute does too.
func TestPT01Totals(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"hour", "day"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := play(t, name)
			if missing := p.truth.Total.Bytes - truth.MustShow(p.truth).Bytes; missing > 0 {
				t.Fatalf("the scenario leaves out %d bytes: it is not for this test", missing)
			}
			p.equal(t)
			p.complete(t)
		})
	}
}
