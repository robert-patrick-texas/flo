package tui

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/mockapi"
)

func bits(v float64) *float64 { return &v }

// one answers every POST /query with this answer.
func one(a apitypes.Answer) func(http.ResponseWriter, string) bool {
	return func(w http.ResponseWriter, path string) bool {
		if path != "/query" {
			return false
		}
		_ = apitypes.Write(w, a) // the test went away
		return true
	}
}

func key(name string) []apitypes.Key { return []apitypes.Key{{Id: "7", Name: name}} }

func TestNoDataIsNeverZero(t *testing.T) {
	r := newRig(t, "", 80, 24)
	share := 1.0
	r.instead = one(apitypes.Answer{Measure: apitypes.MeasureBitsPerSecond, Columns: []string{"app"}, Info: apitypes.Info{From: mockapi.Now.Add(-time.Hour), To: mockapi.Now, Coverage: apitypes.Coverage{Status: apitypes.CoverageStatusIncomplete, Share: &share}},
		Rows:  []apitypes.Row{{Key: key("Only in"), In: bits(3e9)}, {Key: key("Nothing known")}, {Key: key("Measured 0"), In: bits(0), Out: bits(0), BeforeIn: bits(0), BeforeOut: bits(0)}},
		Total: apitypes.Row{In: bits(3e9)}})
	r.press("2").wants("! Not complete", "Only in                 ≥3.00 Gbps      -  3.00 Gbps    no data", "Nothing known              no data      -    no data    no data", "Measured 0                   0 bps      -      0 bps      0 bps")
	r.press("c").wants("Not sure", "Nothing known                no data    no data           -       -", "Measured 0                     0 bps      0 bps      +0 bps      0%")
	r.press("d").wants("Only in                    3.00 Gbps") // only in was asked for, and it is known
}

// The least complete answer on the screen decides, also when it is that of the other period.
func TestTheWorstCoverageIsSaid(t *testing.T) {
	r := newRig(t, "", 80, 24)
	whole, half := 1.0, 0.5
	info := apitypes.Info{From: mockapi.Now.Add(-time.Hour), To: mockapi.Now, Coverage: apitypes.Coverage{Status: apitypes.CoverageStatusComplete, Share: &whole}}
	before := info
	before.Coverage = apitypes.Coverage{Status: apitypes.CoverageStatusIncomplete, Share: &half, Notes: []string{"No collector ran."}}
	r.instead = one(apitypes.Answer{Measure: apitypes.MeasureBitsPerSecond, Columns: []string{"app"}, Info: info, Before: before})
	r.press("2", "c").wants("! 50.0% covered: No collector ran.", "Not sure", "No traffic")
	info.Coverage = apitypes.Coverage{Status: apitypes.CoverageStatusNone}
	r.instead = one(apitypes.Answer{Measure: apitypes.MeasureBitsPerSecond, Columns: []string{"app"}, Info: info})
	r.press("r").wants("! No data", "Nothing seen").lacks("No traffic")
}

func TestChanged(t *testing.T) {
	both := apitypes.QueryDirectionBoth
	for _, c := range []struct {
		in, out, beforeIn, beforeOut *float64
		by, percent                  string
	}{
		{bits(3), bits(1), bits(1), bits(1), "+2 bps", "+100%"},
		{bits(1), bits(0), bits(2), bits(2), "-3 bps", "-75%"},
		{bits(3), bits(1), bits(0), bits(0), "+4 bps", "new"},
		{bits(3), nil, bits(1), bits(1), "-", "-"},
		{bits(3), bits(1), nil, nil, "-", "-"},
	} {
		by, percent := changed(apitypes.Row{In: c.in, Out: c.out, BeforeIn: c.beforeIn, BeforeOut: c.beforeOut}, both)
		if got := signed(by, apitypes.MeasureBitsPerSecond); got != c.by || percent != c.percent {
			t.Errorf("%+v: %s, %s", c, got, percent)
		}
	}
}

// The same as in web/src/lib/format.test.ts.
func TestFigures(t *testing.T) {
	for _, c := range []struct {
		v    float64
		m    apitypes.Measure
		want string
	}{
		{0, apitypes.MeasureBitsPerSecond, "0 bps"}, {0.001, apitypes.MeasureBitsPerSecond, "<0.01 bps"}, {12, apitypes.MeasureBitsPerSecond, "12 bps"}, {999.6, apitypes.MeasureBitsPerSecond, "1.00 kbps"},
		{6.56e9, apitypes.MeasureBitsPerSecond, "6.56 Gbps"}, {36.54e6, apitypes.MeasureBitsPerSecond, "36.5 Mbps"}, {99.96e6, apitypes.MeasureBitsPerSecond, "100 Mbps"}, {5e18, apitypes.MeasureBitsPerSecond, "5000 Pbps"},
		{999, apitypes.MeasureFlows, "999"}, {12345, apitypes.MeasureFlows, "12.3 k"}, {512, apitypes.MeasureBytes, "512 bytes"},
	} {
		if got := amount(&c.v, c.m); got != c.want {
			t.Errorf("%v %s is %q, want %q", c.v, c.m, got, c.want)
		}
	}
	for share, want := range map[float64]string{0: "0%", 0.0004: "under 0.1%", 0.029: "2.9%", 0.304: "30%", 0.9996: "99.9%", 1: "100%", 12.5: "1,250%"} {
		if got := percent(share); got != want {
			t.Errorf("%v is %q, want %q", share, got, want)
		}
	}
	if narrow(0.0004) != "<0.1%" || narrow(0.304) != "30%" {
		t.Error(narrow(0.0004), narrow(0.304))
	}
	if rate(0.4) != "<1" || rate(0) != "0" || rate(0.6) != "1" || rate(8120) != "8,120" {
		t.Error(rate(0.4), rate(0), rate(0.6), rate(8120))
	}
	if count(1234567) != "1,234,567" || count(12) != "12" {
		t.Error(count(1234567), count(12))
	}
}

// A page about a router, an interface or a circuit reads what the routers saw, and not the counted records alone.
func TestTheViewFollowsTheSelection(t *testing.T) {
	r := newRig(t, "", 80, 24)
	if got := r.since(); strings.Count(got, `"view":"counted"`) != 4 || strings.Contains(got, `"view":"interface"`) {
		t.Errorf("the overview asked\n%s", got)
	}
	r.press("5", "enter", "enter")
	r.since()
	r.press("2")
	if got := r.since(); !strings.Contains(got, `"view":"interface"`) || !strings.Contains(got, `"field":"interface"`) {
		t.Errorf("the ranking of an interface asked\n%s", got)
	}
}

// The address of the page names the host, so what is sent beside it holds only what narrows it.
func TestWhatThePageOfAHostAsks(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.press("3", "o")
	r.since()
	r.press("tab", "enter")
	got := r.since()
	if !strings.Contains(got, `POST /hosts/198.18.0.10 {"direction":"both","selection":[{"field":"app","values":["101"]}],"time":{"last":"1h"}}`) {
		t.Errorf("it asked\n%s", got)
	}
}

// No answer of the selection before ever shows under the words of the new one.
func TestALateAnswerIsDropped(t *testing.T) {
	r := newRig(t, "", 80, 24)
	late := answerMsg{round: r.round, name: "rows", value: &apitypes.Answer{Measure: apitypes.MeasureBytes, Rows: []apitypes.Row{{Key: key("Late")}}}}
	r.press("2")
	r.do(late)
	r.lacks("Late")
	before := r.asking
	r.press("enter")
	if before.Err() == nil {
		t.Error("the questions of the screen before still run")
	}
}

func TestOldNumbersSayThatTheyAreOld(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.press("2")
	r.scene = "state=failed"
	r.press("r").wants("! Old numbers. The flow database does not answer.", "4.92 Gbps")
	r.scene = "state=refused" // not one that passes: what the role may not see goes away
	r.press("r").wants("Your role cannot do this. Ask an admin.")
	r.lacks("4.92 Gbps")
	r.scene = ""
	r.press("r").wants("100% covered", "4.92 Gbps")
}

// Names come from routers, DNS and files. None may reach the terminal as a command.
func TestANameCannotChangeTheScreen(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.instead = one(apitypes.Answer{Measure: apitypes.MeasureBitsPerSecond, Columns: []string{"app"}, Total: apitypes.Row{In: bits(1), Out: bits(1)}, Rows: []apitypes.Row{{Key: key("a\x1b[2J\u009b31m\nb\x07"), In: bits(1), Out: bits(1)}}})
	r.press("2").wants("> a\ufffd[2J")
	r.press("enter", "2").wants("\na\ufffd[2J\ufffd31m b\ufffd\n")
	if text := codes.ReplaceAllString(r.View().Content, ""); strings.ContainsAny(text, "\x1b\u009b\x07") {
		t.Errorf("%q", text)
	}
	r.text() // it still has its size
	if got := left("日本語のルーター", 7); got != "日本語…" {
		t.Errorf("%q", got)
	}
}
