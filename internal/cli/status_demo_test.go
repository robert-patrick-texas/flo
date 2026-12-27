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
	for _, args := range [][]string{{"status"}, {"explain", "198.18.3.16"}, {"top", "apps", "--last", "1h"}, {"status", "-o", "json"}, {"status", "-o", "csv"}} {
		out, errOut, code := runOver(t, mark, "", "", args...)
		if code != ExitOK || strings.Count(out+errOut, note) != 1 {
			t.Errorf("flo %s in the demo gives %d:\n%s%s", strings.Join(args, " "), code, out, errOut)
		}
		if out, errOut, _ := runMock(t, "", args...); strings.Contains(out+errOut, note) {
			t.Errorf("flo %s of the real network says that it is the demo", strings.Join(args, " "))
		}
	}
}
