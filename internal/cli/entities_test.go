package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

func TestTheServerCommand(t *testing.T) {
	var b strings.Builder
	for _, x := range []one{{args: "server 192.0.2.77"}, {args: "server 192.0.2.77 --list services --last 2h"}, {args: "server 192.0.2.77 --list needs -o csv"}, {args: "server 2001:db8::1 --list needs -o jsonl"},
		{scene: "state=partial", args: "server 192.0.2.77 --period yesterday"}, {scene: "state=empty", args: "server 192.0.2.77"}, {args: "server S01"}, {args: "server"}, {args: "server 192.0.2.77 --list nothing"}, {scene: "state=failed", args: "server 192.0.2.77"}} {
		out, errOut, code := runWith(t, x.scene, x.in, cutAtSpaces(x.args)...)
		fmt.Fprintf(&b, "$ flo %s\n", x.args)
		if x.scene != "" {
			fmt.Fprintf(&b, "(%s)\n", x.scene)
		}
		fmt.Fprintf(&b, "%s%s\n(exit %d)\n\n", out, errOut, code)
	}
	sameAsKept(t, "server", b.String())
}

// TestWhatTheServerCommandSends: the address in the path, and the period that was typed. A list that was cut says so.
func TestWhatTheServerCommandSends(t *testing.T) {
	var sent apitypes.Focus
	own := routes{"POST /servers/2001:db8::1": func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(apitypes.ServerPage{Outage: "3 hosts used it.", MoreServices: true, Services: []apitypes.ServiceUse{{Protocol: 1, Clients: 3, Bytes: 5000}, {Protocol: 47}, {Protocol: 17}}})
	}}
	out, errOut, code := runOver(t, own, "", "", "server", "2001:db8::1", "--last", "6h", "--list", "services", "-o", "csv")
	if code != 0 || sent.Time.Last != "6h" || !strings.Contains(out, "icmp,,3,0,5000\ngre,,0,0,0\nudp/0,,0,0,0\n") || !strings.Contains(errOut, "These are the 3 with the most traffic. There are more.") {
		t.Errorf("exit %d, sent %+v\n%s\n%s", code, sent, out, errOut)
	}
}
