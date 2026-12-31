package cli

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// TestAnEmptyListSaysSo: the note about the demo or about the period alone leaves a person in doubt whether the list was printed.
func TestAnEmptyListSaysSo(t *testing.T) {
	demo := routes{"*": func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Flo-Demo", "1") }}
	for args, want := range map[string]string{
		"tag list": "There is none.", "category list": "There is none.", "routers events": "There is none.", "routers list --waiting": "There is none.", "disabled list": "There is none.", "import sources": "There is none.", "user token list": "There is none.",
		"security rare-ports": "No rare port is known.", "security fan-out": "No host stands out.", "security new-destinations": "No host is known to have contacted a new network.", "security contacts": "No contact with a watched or threat range is known.",
		"internet servers":            "No server was published in this period. Operators and admins add a public address to a server on the page Servers.",
		"servers list":                "No server is in use. To add one: flo servers add. To see those that have ended: flo servers list --ended",
		"servers list --find payroll": "No server is like that. To see those that have ended: flo servers list --ended",
		"alerts list":                 "No open alert to show here.", "alerts list --state closed": "No closed alert to show here.", "alerts list --state all": "No alert to show here.",
	} {
		out, errOut, code := runOver(t, demo, "state=empty", "", strings.Fields(args)...)
		if first, _, _ := strings.Cut(out, "\n"); code != ExitOK || !strings.HasPrefix(first, want) {
			t.Errorf("flo %s ends with %d and says:\n%s%s", args, code, out, errOut)
		}
	}
}

// TestWhatAnEmptyAnswerDoesNotKnow: no advice to type the same command again, and nothing about sites that nobody measured.
func TestWhatAnEmptyAnswerDoesNotKnow(t *testing.T) {
	in := asked{zone: time.UTC}
	all := strings.Join(capacityTable(apitypes.CircuitUses{}, in, "full", 20, true).Notes, " ")
	in.Search = "S01"
	some := strings.Join(capacityTable(apitypes.CircuitUses{}, in, "full", 20, true).Notes, " ")
	if !strings.Contains(all, "no circuit yet") || strings.Contains(all, "To see all") || !strings.Contains(some, "No circuit fits.") {
		t.Errorf("without a circuit: %q, and with a selection: %q", all, some)
	}
	for state, want := range map[string]bool{"none": false, "complete": true} {
		own := routes{"POST /internet/exits": says(200, `{"items":[],"own":[],"mean_seconds":300,"info":{"from":"2026-12-26T14:00:00Z","to":"2026-12-26T15:00:00Z","coverage":{"status":"`+state+`"}}}`)}
		if out, _, _ := runOver(t, own, "", "", "internet", "exits"); strings.Contains(out, "No site here is known") != want {
			t.Errorf("exits with data that is %s:\n%s", state, out)
		}
	}
}
