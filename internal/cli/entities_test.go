package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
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

// TestPairsOfAnAddressInAnotherForm: some routers print an IPv6 address in upper case, or not in its shortest form. It is the same host, and the row is seen from it.
func TestPairsOfAnAddressInAnotherForm(t *testing.T) {
	for typed, host := range map[string]string{"2001:db8::10": "2001:db8::10", "2001:DB8::10": "2001:db8::10", "2001:db8:0:0::10": "2001:db8::10", "::ffff:198.18.1.10": "198.18.1.10"} {
		own := routes{"POST /relations/pairs": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(apitypes.HostPairs{Total: 1, Items: []apitypes.HostPair{{Client: apitypes.PairHost{Id: host}, Server: apitypes.PairHost{Id: "2001:db8::99"}, Sent: 5000, Received: 7, Hours: 1, Known: true}}})
		}}
		out, errOut, code := runOver(t, own, "", "", "pairs", typed, "-o", "csv")
		if code != 0 || !strings.Contains(out, "\n2001:db8::99,") || !strings.Contains(out, ",5000,7,1,") || !strings.Contains(out, ",host\n") {
			t.Errorf("%s: exit %d\n%s%s", typed, code, out, errOut)
		}
	}
}

// TestARowOnTwoPages: a flow that comes late moves a row to the next page while flo reads. The list has it once, and says that another one can be missing.
func TestARowOnTwoPages(t *testing.T) {
	const host = "198.18.1.10"
	address := func(n int) string { return "198.18.200." + strconv.Itoa(n) }
	pair := func(n int) apitypes.HostPair {
		return apitypes.HostPair{Client: apitypes.PairHost{Id: host}, Server: apitypes.PairHost{Id: address(n)}, Known: true}
	}
	talk := func(n int) apitypes.Conversation {
		return apitypes.Conversation{Near: apitypes.FlowEnd{Address: host}, Far: apitypes.FlowEnd{Address: address(n)}, Protocol: 6}
	}
	for _, moved := range []bool{false, true} {
		second := []int{3, 4}
		if moved {
			second = []int{2, 3}
		}
		own := routes{
			"POST /relations/pairs": inTwoPages(t, func(next string, n []int) any {
				return apitypes.HostPairs{Total: 4, Next: next, Items: []apitypes.HostPair{pair(n[0]), pair(n[1])}}
			}, second),
			"POST /conversations": inTwoPages(t, func(next string, n []int) any {
				return apitypes.ConversationPage{Next: next, Items: []apitypes.Conversation{talk(n[0]), talk(n[1])}}
			}, second),
		}
		for _, typed := range []string{"pairs " + host, "conversations"} {
			out, errOut, code := runOver(t, own, "", "", append(strings.Fields(typed), "-o", "csv")...)
			if code != 0 || strings.Count(out, address(2)+",") != 1 || strings.Count(out, address(3)+",") != 1 || strings.Contains(errOut, "a row can be missing") != moved {
				t.Errorf("flo %s, moved: %v: exit %d\n%s%s", typed, moved, code, out, errOut)
			}
		}
	}
}

// inTwoPages answers with the rows 1 and 2, and then with those of the second page.
func inTwoPages(t *testing.T, page func(next string, rows []int) any, second []int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var asked struct{ Cursor string }
		if err := json.NewDecoder(r.Body).Decode(&asked); err != nil {
			t.Error(err)
		}
		next, rows := "more", []int{1, 2}
		if asked.Cursor != "" {
			next, rows = "", second
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(page(next, rows))
	}
}
