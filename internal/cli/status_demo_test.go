package cli

import (
	"net/http"
	"strings"
	"testing"
)

// TestEachCommandSaysThatItIsTheDemo: flo-api marks each answer about the demo network, and every form of the output says so once. A command
// about the real network does not.
func TestEachCommandSaysThatItIsTheDemo(t *testing.T) {
	const note = "This belongs to the demo network."
	mark := routes{"*": func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Flo-Demo", "1") }}
	for _, args := range [][]string{{"routers", "list"}, {"explain", "198.18.3.16"}, {"top", "apps", "--last", "1h"}, {"routers", "list", "-o", "json"}, {"routers", "list", "-o", "csv"}} {
		out, errOut, code := runOver(t, mark, "", "", args...)
		if code != ExitOK || strings.Count(out+errOut, note) != 1 {
			t.Errorf("flo %s in the demo gives %d:\n%s%s", strings.Join(args, " "), code, out, errOut)
		}
		if out, errOut, _ := runMock(t, "", args...); strings.Contains(out+errOut, note) {
			t.Errorf("flo %s of the real network says that it is the demo", strings.Join(args, " "))
		}
	}
}

// TestTheStatusIsOfTheOwnNetwork: a silent router must not hide behind the demo, and a person hears which network it is.
func TestTheStatusIsOfTheOwnNetwork(t *testing.T) {
	own := routes{"GET /version": says(200, `{"version":"1.2.3","commit":"","time_zone":"America/New_York","demo":true}`),
		"GET /status": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("network") != "own" {
				t.Errorf("flo status asks %s", r.URL)
			}
			says(200, `{"newest":"2026-12-26T14:59:00Z","faults":["s14-wan-r01 is silent."]}`)(w, r)
		}}
	out, _, _ := runOver(t, own, "", "", "status")
	holds(t, "status", out, "Fault: s14-wan-r01 is silent.", "This is your own network. The pages and the other commands show the demo network now.")
}

// 0 days says that the limit is reached, and no more: perhaps nothing is left that flo may remove, and a fault under it says so.
func TestTheSpaceThatIsLeft(t *testing.T) {
	for days, want := range map[float64]string{0: "no more days: the limit of the disk is reached", 0.4: "<1 day", 41.5: "41 days"} {
		if got := showSpace(days); got != want {
			t.Errorf("%g days: %q, want %q", days, got, want)
		}
	}
}
