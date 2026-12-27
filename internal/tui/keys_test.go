package tui

import (
	"net/http"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/mockapi"
)

func TestNarrowPivotAndBack(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.press("2", "down", "enter").wants("Microsoft 365\n", "Sites, largest first")
	r.press("enter").wants("Microsoft 365 + S01", "Hosts, largest first")
	r.press("t", "home", "down", "down", "enter").wants("Dec 26, 03:58 to 09:58 EST")
	// A step back takes the choice back, with the row that was marked. The period stays.
	r.press("esc", "esc").wants("All traffic", "Applications, largest first", "> Microsoft 365", "03:58 to 09:58")
	r.press("right").wants("Sites, largest first")
	r.press("g", "end", "up", "up", "enter").wants("Routers, largest first")
	r.press("s").wants("Routers, most in first")
	r.press("c").wants("Routers, largest change first, against the period before", "Before", "+4.2%")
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
	r.hear(mockapi.Now)
	if got := r.hear(mockapi.Now.Add(time.Hour)); strings.Contains(got, "POST /query") {
		t.Errorf("a period that is over is asked again:\n%s", got)
	}
	// One that ends later today goes on until then, and a little longer: the last numbers come late.
	r = newRig(t, "", 80, 24)
	r.press("t", "end", "enter", "08:00 to 11:00", "enter").wants("Dec 26, 08:00 to 11:00 EST")
	r.hear(mockapi.Now)
	for _, c := range []struct {
		minutes time.Duration
		asks    bool
	}{{30, true}, {63, true}, {90, false}} {
		at := mockapi.Now.Add(c.minutes * time.Minute)
		r.now = func() time.Time { return at }
		if got := r.hear(at); strings.Contains(got, "POST /query") != c.asks {
			t.Errorf("after %d minutes:\n%s", c.minutes, got)
		}
	}
}

func TestALongPeriodIsAskedLessOften(t *testing.T) {
	for last, want := range map[string]time.Duration{"15m": time.Minute, "24h": time.Minute, "7d": 5 * time.Minute, "720h": 5 * time.Minute} {
		if got := (selection{time: apitypes.TimeRange{Last: last}, now: mockapi.Now}).every(); got != want {
			t.Errorf("%s is asked again after %s", last, got)
		}
	}
}

func TestReadPeriod(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 26, 14, 58, 0, 0, time.UTC) // 09:58 there
	at := func(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 0, 0, 0, zone).UTC() }
	for text, want := range map[string]apitypes.TimeRange{
		"90m":                                  {Last: "90m"},
		" 7D ":                                 {Last: "7d"},
		"2026-12-24 08:00 to 2026-12-25 07:00": {From: at(24, 8), To: at(25, 7)},
		"2026-12-24t08:00 TO 2026-12-25":       {From: at(24, 8), To: at(25, 0)},
		"2026-12-24 to 2026-12-25":             {From: at(24, 0), To: at(25, 0)},
		"2026-12-24t08:00:00z to 09:00":        {From: at(24, 3), To: at(24, 9)},
		// A time alone is the last one that the clock showed. As an end it is the first one after the start, as in the commands.
		"08:00 to 09:00":    {From: at(26, 8), To: at(26, 9)},
		"08:00 to 23:00":    {From: at(26, 8), To: at(26, 23)},
		"14:00 to 16:00:00": {From: at(25, 14), To: at(25, 16)},
		"22:00 to 02:00":    {From: at(25, 22), To: at(26, 2)},
	} {
		if got, err := readPeriod(text, now, zone); err != nil || got != want {
			t.Errorf("%q: %+v, %v", text, got, err)
		}
	}
	for _, text := range []string{"", "x", "0m", "2026-12-25 to 2026-12-24", "2026-12-25 10:00 to 2026-12-25 09:00", "8 to 9", "to", " to ", "99999999999d"} {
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
}

// A key that can change nothing here asks nothing, and the last line does not offer it.
func TestKeysThatDoNothing(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.press("3")
	r.since()
	if got := r.press("m").since(); got != "" {
		t.Errorf("conversations have no measure, and m asked\n%s", got)
	}
	for _, key := range []string{"6", "7", "5"} {
		r.press(key)
		r.since()
		if got := r.press("m", "d", "t").since(); got != "" {
			t.Errorf("screen %s asked\n%s", key, got)
		}
		r.wants("As it is now").lacks("t period", "Another period")
	}
	r.press("enter").wants("in and out", "t period") // the page of a router
}

func TestASuggestedHostHasItsName(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.instead = func(w http.ResponseWriter, path string) bool {
		if path != "/search/suggest" {
			return false
		}
		_ = apitypes.Write(w, apitypes.Suggestions{Items: []apitypes.Suggestion{
			{Text: "192.0.2.26", Ref: apitypes.Ref{Kind: "host", Id: "192.0.2.26", Name: "s01-ws-026.example.com", Detail: "192.0.2.26"}},
			{Text: "a\x1b[2J\nb", Ref: apitypes.Ref{Kind: "site", Name: "S01", Detail: "Alabama"}},
		}}) // the test went away
		return true
	}
	r.press("/", "s01-ws", "tab").wants("> 192.0.2.26  host s01-ws-026.example.com\n", "site S01 Alabama\n")
	r.press("tab").wants("\n> a\ufffd[2J b\n") // a text of the API is clean in the line too
}

func TestALongTextInWideLetters(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.press("/")
	r.do(tea.PasteMsg{Content: strings.Repeat("日本語", 30) + "end"})
	r.wants("日本語end\n")
	r.press("home").wants("> 日本語日")
	for range 45 {
		r.press("right")
		r.text()
	}
}

func TestAnAlertLeadsToItsTraffic(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.press("d", "d", "6")
	list, _ := got[apitypes.AlertList](r.Model, "alerts")
	x := &list.Items[0]
	x.About = []apitypes.Ref{{Kind: "site", Id: "114", Name: "S14"}, {Kind: "router", Id: "314", Name: "s14-wan-r01"}}
	x.Focus = apitypes.Focus{Time: apitypes.TimeRange{Last: "6h"}, Direction: apitypes.FocusDirectionIn, Search: "S01", Selection: []apitypes.Term{{Field: "site", Values: []string{"114"}}, {Field: "app", Op: apitypes.TermOpNot, Values: []string{"104"}}}}
	r.press("enter").wants(">1 Overview", "site:S14 + not app:(name not known) + S01 Alabama", "Dec 26, 03:58 to 09:58 EST", "in only")
	// The alert chose the period and the direction, so a step back takes them back.
	r.press("esc", "esc").wants(">6 Alerts").press("1").wants("Dec 26, 08:58 to 09:58 EST", "out only")
	r.press("6")
	list, _ = got[apitypes.AlertList](r.Model, "alerts")
	list.Items[0].Focus.Direction = "" // then it is about both
	r.press("enter").wants("in and out").press("6")
	list, _ = got[apitypes.AlertList](r.Model, "alerts")
	list.Items[0].About = x.About
	r.press("o").wants("Router ")
}

func TestANarrowWindowShowsFewerLists(t *testing.T) {
	r := newRig(t, "", 60, 16)
	r.wants(">Applications", "Sites").lacks("Hosts")
	r.press("tab", "tab").wants("Sites", ">Hosts").lacks("Applications")
}
