package demo

import (
	"fmt"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/insight/tunnels"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestTheTunnelsOfTheDemo: outside, each packet of VPN East is larger by its headers, and nothing else is there. The page shows no more than what the story
// has wrong: VPN West misses a gateway, and people of the zero trust service also come in where flo does not count them.
func TestTheTunnelsOfTheDemo(t *testing.T) {
	t.Parallel()
	_, w := filled(t)
	must(t, w.Flows.Do(t.Context(), ch.Query{Body: fmt.Sprintf("INSERT INTO counted SELECT * REPLACE (toDateTime(%d, 'UTC') AS until, version + 1 AS version) FROM counted FINAL WHERE what = 'tunnels'", now.Unix())}))
	page := tunnels.Page{Questions: w.Questions(settingsOf(t)), Settings: w.Store}
	got, err := page.Compare(t.Context(), model.Viewer{Key: "test", Role: model.ReadOnly}, apitypes.ConnectionsCompare{Time: model.TimeRange{From: now.Add(-6 * time.Hour), To: now.Add(-time.Hour)}})
	must(t, err)
	fit := map[string]apitypes.ConnectionComparedFit{"VPN East": "fits", "VPN West": "less", "Cloud access": "fits", "Example supplier": "fits"}
	for _, x := range got.Items {
		if x.Fit != fit[x.Connection.Name] {
			t.Errorf("%s: %s, %s", x.Connection.Name, x.Fit, x.Text)
		}
		if x.Connection.Name == "VPN East" && (x.Added == nil || *x.Added < 62 || *x.Added > 66) {
			t.Errorf("VPN East adds 64 bytes to a packet, and the page says %s", x.Text)
		}
	}
	if len(got.Items) != len(fit) {
		t.Errorf("%d connections", len(got.Items))
	}
}
