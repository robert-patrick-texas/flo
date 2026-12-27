package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/mockapi"
)

func TestTheInternetCommands(t *testing.T) {
	var b strings.Builder
	for _, x := range []one{{args: "internet exits"}, {args: "internet exits -o csv"}, {args: "internet exits --limit 0"}, {args: "internet servers --last 2h"}, {args: "internet servers -o jsonl"}, {args: "internet sides --search app:backup"},
		{scene: "state=empty", args: "internet exits"}, {scene: "state=partial", args: "internet servers"}, {args: "internet sides --site S0X"}, {scene: "state=failed", args: "internet sides"}} {
		out, errOut, code := runWith(t, x.scene, x.in, cutAtSpaces(x.args)...)
		fmt.Fprintf(&b, "$ flo %s\n%s%s\n(exit %d)\n\n", x.args, out, errOut, code)
	}
	sameAsKept(t, "internet", b.String())
}

// TestASideThatIsMissing: what one side does not know is no 0, and the reason stands below.
func TestASideThatIsMissing(t *testing.T) {
	row := func(name string, in, out float64) apitypes.Row {
		return apitypes.Row{Key: []apitypes.Key{{Id: "1", Name: name}}, In: &in, Out: &out}
	}
	info := apitypes.Info{From: mockapi.Now.Add(-time.Hour), To: mockapi.Now}
	answer := apitypes.InsideOutside{NoOutside: "Addresses are translated.", Inside: apitypes.Answer{Rows: []apitypes.Row{row("Example Suite", 2e6, 1e6)}, Total: row("", 3e6, 2e6), Info: info}}
	own := routes{"POST /internet/both-sides": func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(answer)
	}}
	out, errOut, code := runOver(t, own, "", "", "internet", "sides", "-o", "csv")
	if code != 0 || !strings.Contains(out, "Example Suite,2000000,,1000000,\n") || !strings.Contains(errOut, "There is no view outside. Addresses are translated.") {
		t.Errorf("exit %d\n%s\n%s", code, out, errOut)
	}
}
