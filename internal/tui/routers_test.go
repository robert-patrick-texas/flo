package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/mockapi"
)

// What a person needs to know of a router is on the screen, also on a small one.
func TestTheHealthOfARouter(t *testing.T) {
	for _, size := range sizes {
		r := newRig(t, "", size[0], size[1])
		r.press("5", "s")
		list, _ := got[apitypes.RouterList](r.Model, "rows")
		h := &list.Items[slices.IndexFunc(list.Items, func(x apitypes.Router) bool { return x.Name == "dc1-wan-r01" })].Health
		h.ClockMs, h.RecordsPerSecond = 540_000, 0.4
		if text := strings.Join(strings.Fields(r.text()), " "); !strings.Contains(text, "Clock 9 minutes behind") || !strings.Contains(text, "reporting <1 0%") {
			t.Errorf("%v:\n%s", size, text)
		}
		h.ClockMs, h.State, h.Lost = -540_000, apitypes.RouterHealthStateSilent, 0.5
		if text := strings.Join(strings.Fields(r.text()), " "); !strings.Contains(text, "Clock 9 minutes ahead") || strings.Contains(text, "50%") {
			t.Errorf("%v: nobody knows what a silent router lost\n%s", size, text)
		}
	}
	if got := clockWords(-300); got != "right" {
		t.Error(got)
	}
}

func TestWhatARouterSends(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.press("5", "enter")
	page, _ := got[apitypes.RouterPage](r.Model, "page")
	d := &page.Report.Domains[0]
	d.Sampling, d.RecordsPerSecond = 0, 0.2
	r.wants("<1 records/s", "does not say if it samples").lacks("SAMPLED")
	d.Sampling, d.Egress, d.Missing = 100, true, []string{"the input interface", "the TCP flags"}
	text := strings.Join(strings.Fields(r.text()), " ")
	for _, want := range []string{"! SAMPLED 1 in 100: totals are wrong", "! also measures what leaves", "! misses the input interface, the TCP flags"} {
		if !strings.Contains(text, want) {
			t.Errorf("it does not say %q:\n%s", want, text)
		}
	}
	page.Report.MeasuredLeaving = []apitypes.Ref{{Kind: "interface", Id: "1"}} // the settings ask for it
	r.lacks("also measures what leaves")
	d.Egress = false
	r.wants("! does not measure what leaves")
	page.Router.Health.Faults = []string{"One.", "Two.", "Three.", "Four."}
	r.wants("! One.", "! Two.", "! 2 more").lacks("Three.")
}

func TestAllTheWordsOfAnEvent(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.press("5", "enter", "e")
	page, _ := got[apitypes.RouterPage](r.Model, "page")
	page.Events = []apitypes.RouterEvent{{At: mockapi.Now, Kind: "restart", Detail: "The router restarted. Its interface numbers can be other ones now, and flo has asked for their names again."}}
	if text := strings.Join(strings.Fields(r.text()), " "); !strings.Contains(text, "and flo has asked for their names again.") {
		t.Error(text)
	}
	page.Events = nil
	r.wants("Nothing happened")
}

// Every fault that flo knows of can be read here, and not only counted.
func TestAllThatIsWrong(t *testing.T) {
	r := newRig(t, "", 80, 24)
	for _, screen := range []string{"1", "5"} {
		r.press(screen)
		s, _ := got[apitypes.Status](r.Model, "status")
		days := 1.2
		s.DiskDaysLeft, s.Faults = &days, []string{"s14-wan-r01 is silent.", "flo keeps 6 days of flow records.", "The spool is 80% full."}
		words := "! 2 more are wrong. Key i shows them."
		if screen == "5" {
			words = "! 3 things are wrong. Key i shows them."
		}
		r.wants(words, "space for 1 day\n")
		days = 0.4
		r.wants("space for <1 day")
		days = 0
		r.wants("disk limit reached")
		r.press("i").wants("Wrong now", "! s14-wan-r01 is silent.", "! flo keeps 6 days of flow records.", "! The spool is 80% full.")
		r.press("esc")
	}
}

func TestWhatTheNumbersOfARouterMean(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.press("2").lacks("as routers saw it")
	r.press("g", "end", "up", "up", "enter").wants("Routers, largest first").press("enter").wants("as routers saw it")
	r.press("i").wants("counted or not. Never add it to")
	r.press("esc", "6").lacks("as routers saw it")
}

// The words before a small chart are whole or not there: half of "Dec 25" is another day.
func TestTheWordsOfASmallChart(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.press("5", "enter", "t", "home", "down", "down", "down", "down", "enter")
	a, _ := got[apitypes.Answer](r.Model, "time")
	page, _ := got[apitypes.RouterPage](r.Model, "page")
	page.Info.From = mockapi.Now.AddDate(0, 0, -7)
	a.Peak.At = mockapi.Now.AddDate(0, 0, -1)
	a.Total.PointsIn[3] = nil
	r.wants("× no data", " at Dec 25, 10:00 ").lacks("Dec 2…")
	r.do(tea.WindowSizeMsg{Width: leastWidth, Height: leastHeight})
	r.wants("Gbps  × no data  ", "> Te0/0/0").lacks("peak")
}

func TestAnInterfaceThatNobodyReads(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.press("5", "enter", "enter")
	a, _ := got[apitypes.InterfacePage](r.Model, "page")
	a.CounterIn, a.CounterOut, a.FlowIn = []*float64{nil, nil}, []*float64{nil, nil}, []*float64{bits(5e8), bits(4e8)}
	r.wants("In by flows, 500 Mbps at most")
}

func TestTheReasonsOfAGap(t *testing.T) {
	r := newRig(t, "", 120, 40)
	half := 0.5
	r.instead = one(apitypes.Answer{Measure: apitypes.MeasureBitsPerSecond, Info: apitypes.Info{From: mockapi.Now.Add(-time.Hour), To: mockapi.Now, Coverage: apitypes.Coverage{Status: apitypes.CoverageStatusIncomplete, Share: &half, Lost: 0.0004}}})
	r.press("2").wants("! 50.0% covered: under 0.1% of the records were lost")
	// Over a change of the clocks 01:30 is there twice, so each end has its zone.
	if got := r.period(time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC), time.Date(2026, 11, 1, 6, 30, 0, 0, time.UTC)); got != "Nov 1, 01:30 EDT to 01:30 EST" {
		t.Error(got)
	}
}

func TestAListThatIsNotWhole(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.press("7")
	list, _ := got[apitypes.DisabledList](r.Model, "rows")
	list.Total = 900
	r.wants("Disabled things, oldest first, 1 of 900")
}
