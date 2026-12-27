package tui

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

func TestNarrowPivotAndBack(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.press("2", "down", "enter").wants("Microsoft 365\n", "Sites, largest first")
	r.press("enter").wants("Microsoft 365 + S01", "Hosts, largest first")
	r.press("t", "home", "down", "down", "enter").wants("Dec 26, 03:58 to 09:58 EST")
	// A step back takes the choice back, with the row that was marked. The period stays.
	r.press("esc", "esc").wants("All traffic", "Applications, largest first", "> Microsoft 365", "03:58 to 09:58")
	r.press("right").wants("Sites, largest first")
	r.press("g", "end", "enter").wants("Circuits, largest first")
	r.press("s").wants("Circuits, most in first")
	r.press("c").wants("Circuits, largest change first, against the period before", "Before", "+4.2%")
	r.press("X").wants("All traffic")
}

func TestChoicesAreTakenOut(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.press("enter", "enter", "tab", "enter").wants("Voice and video + S01\n") // the second enter chose the same again
	r.press("x").wants("Voice and video\n")
	r.press("X").wants("All traffic")
	r.press("esc", "esc", "esc").wants("Voice and video\n")
	r.press("3", "o", "tab", "enter").wants("s01-ws-010.example.com + Voice and video")
	r.press("X").wants("s01-ws-010.example.com\n") // the page of a host stays about that host
	r.press("x").wants("Host s01-ws-010.example.com")
}

func TestDirectionAndMeasure(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.press("d").wants("in only", "In   13.3 Gbps")
	r.lacks("Out  ")
	r.press("m").wants("bytes", "5.99 TB")
	r.press("2").lacks("  In   ")
}

func TestSearch(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.press("/", "S01 fooo", "enter").wants(`! flo does not know "fooo".`, "\n> S01 fooo\n      ^^^^\n")
	r.press("backspace", "backspace", "backspace", "backspace", "S0", "tab").wants("> S01 site:S01", "site Alabama")
	r.press("tab").wants("> S01 site:S02")
	r.press("enter").wants("S01 Alabama + S02 Arizona", "Voice and video")
	r.press("/")
	r.do(tea.PasteMsg{Content: "S03\n"})
	r.press("enter").wants("+ S03 Arkansas")
	r.press("/", "zz", "tab").wants("Nothing begins with this.")
	r.press("esc", "q")
}

func TestAPeriodThatIsTyped(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.press("t", "end", "enter", "never", "enter").wants("! The period is not clear.")
	for range len("never") {
		r.press("backspace")
	}
	r.press("08:00 to 09:30", "enter").wants("Dec 26, 08:00 to 09:30 EST")
	if r.selection.every() != 0 {
		t.Error("a period with an end is asked again and again")
	}
}

func TestReadPeriod(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC)
	for text, want := range map[string]apitypes.TimeRange{
		"90m":                                  {Last: "90m"},
		" 7D ":                                 {Last: "7d"},
		"2026-12-24 08:00 to 2026-12-25 07:00": {From: time.Date(2026, 12, 24, 13, 0, 0, 0, time.UTC), To: time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)},
	} {
		if got, err := readPeriod(text, now, zone); err != nil || got != want {
			t.Errorf("%q: %+v, %v", text, got, err)
		}
	}
	for _, text := range []string{"", "x", "0m", "10:00 to 09:00", "to", " to ", "99999999999d"} {
		if got, err := readPeriod(text, now, zone); err == nil {
			t.Errorf("%q gave %+v", text, got)
		}
	}
}

func TestAReadOnlyAccountHasNoAdminScreen(t *testing.T) {
	r := newRig(t, "role=read-only", 80, 24)
	r.press("7").wants(">1 Overview")
	r.lacks("Disabled")
}

func TestPages(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.press("3", "n").wants(", page 2", "dc1-ws-110", "1 of 20")
	r.press("n").wants(", page 2") // it is the last one
	r.press("b").wants("s01-ws-010").lacks("page 2")
	r.press("w").wants("only one direction seen")
	r.press("enter").wants(">4 Flows", "+ other end 203.0.113.1")
}

func TestAnAlertLeadsToItsTraffic(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.press("6")
	list, _ := got[apitypes.AlertList](r.Model, "alerts")
	x := &list.Items[0]
	x.About = []apitypes.Ref{{Kind: "site", Id: "114", Name: "S14"}, {Kind: "router", Id: "314", Name: "s14-wan-r01"}}
	x.Focus = apitypes.Focus{Time: apitypes.TimeRange{Last: "6h"}, Search: "S01", Selection: []apitypes.Term{{Field: "site", Values: []string{"114"}}, {Field: "app", Op: apitypes.TermOpNot, Values: []string{"104"}}}}
	r.press("enter").wants(">1 Overview", "site:S14 + not app:104 + S01 Alabama", "Dec 26, 03:58 to 09:58 EST")
	r.press("esc", "esc", "6", "enter", "6")
	list, _ = got[apitypes.AlertList](r.Model, "alerts")
	list.Items[0].About = x.About
	r.press("o").wants("Router ")
}

func TestANarrowWindowShowsFewerLists(t *testing.T) {
	r := newRig(t, "", 60, 16)
	r.wants(">Applications", "Sites").lacks("Hosts")
	r.press("tab", "tab").wants("Sites", ">Hosts").lacks("Applications")
}
