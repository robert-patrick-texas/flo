package tunnels

import (
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// TestASlowPartner: the questions of each connection are not answered in their time. The page stands, and says of a connection with typed ranges that it is not
// measured. One whose inside is a site lacks only its number of addresses, and nothing that is missing is 0.
func TestASlowPartner(t *testing.T) {
	w := newWorld(t, nil)
	w.ownTime = time.Nanosecond
	got, by := w.compare(t.Context())
	for name, want := range map[string]apitypes.ConnectionComparedFit{"VPN East": "fits", "VPN West": "fits", "Cloud access": "fits", "Example supplier": "not-measured"} {
		if x := by[name]; x.Fit != want || x.Addresses != nil {
			t.Errorf("%s: %s, %v addresses: %s", name, x.Fit, x.Addresses, x.Text)
		}
	}
	if x := by["Example supplier"]; x.Text != "flo does not know the inside of this time. That took too long." || x.Next != "Choose a shorter period." || x.Inside.In != nil || x.Outside.In != nil || len(x.Tunnels) == 0 || got.Look != 1 {
		t.Errorf("%d need a look: %+v", got.Look, x)
	}
	one, err := w.Compare(t.Context(), reader, apitypes.ConnectionsCompare{Time: w.period, Connection: int64(w.connection("Cloud access").ID)})
	must(t, err)
	if x := one.Items[0]; one.Start != (time.Time{}) || x.Points.In != nil || len(x.Tunnels[0].Points.In) != 0 || x.Fit != "fits" {
		t.Errorf("points from %v: %+v", one.Start, x)
	}
}
