package api

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spool"
)

// seenRight is what flo knows of a router of its second day that does all as it should. change makes something else of it.
func seenRight(change func(*lookedAt)) *lookedAt {
	now := time.Now().UTC().Truncate(time.Minute)
	hour := now.Add(-time.Hour)
	at := &lookedAt{until: now, seen: map[uint32]*measured{301: {Router: 301, Last: now.Unix(), Seen: now.Unix(), Reporting: true, Sampling: 1}}, faults: map[uint32][]apitypes.RouterFault{}, learned: map[uint32]learned{},
		states: map[uint32]routerTimes{301: {301, hour.Unix(), 60_000, 15_000}}, metered: &metered{map[uint32]*meteredBy{}, map[uint32]bool{301: true}, map[uint32]int{}, map[uint32]bool{}}, proposals: map[uint32]int{},
		once: &apitypes.CountedOnce{From: &hour, To: &now}, bytes: map[uint32]*lines{301: {circuit: true, read: true, hours: []hourCounted{{name: "Gi1", flo: 98e6, counter: 100e6}}}}}
	change(at)
	return at
}

// faulty gives the router a fault of today.
func faulty(kind apitypes.RouterFaultFault, detail string) func(*lookedAt) {
	return func(at *lookedAt) {
		at.faults[301] = append(at.faults[301], apitypes.RouterFault{Fault: kind, Detail: detail, Next: "Do this."})
	}
}

func fallenSilent(at *lookedAt) {
	at.seen[301].Last, at.seen[301].Reporting = at.until.Add(-12*time.Minute).Unix(), false
	faulty("silent", "Nothing came for 12 minutes.")(at)
}

// neverHeard is accepted, and nothing came.
func neverHeard(at *lookedAt) {
	*at.seen[301] = measured{Router: 301, Seen: at.until.Unix()}
	delete(at.states, 301)
	at.metered.busy[301] = false
	faulty("silent", "Nothing came in this period.")(at)
}

func notMeasuredYet(at *lookedAt) {
	at.fresh = true
	delete(at.seen, 301)
	delete(at.states, 301)
	at.bytes = nil
}

var ofQuiet = map[string]string{"clock": "Nothing came in the past hour", "loss": "Nothing came in the past hour", "roles": "Nothing came in the past hour", "counted-once": "Nothing came in the past hour", "fields": "No template yet", "timeouts": "No long flow yet"}
var ofUnmeasured = map[string]string{"sends": "Not measured yet", "clock": "Not measured yet", "loss": "Not measured yet", "roles": "Not measured yet", "counted-once": "Not measured yet", "fields": "No template yet", "timeouts": "No long flow yet", "bytes": "No circuit to compare"}

// stateCases has what makes a router other than right, and what First week says then. All that is not named is good.
var stateCases = map[string]struct {
	change       func(*lookedAt)
	fix, unknown map[string]string
}{
	"all is right":                {func(*lookedAt) {}, nil, nil},
	"it is silent":                {fallenSilent, map[string]string{"sends": "Nothing came for 12 minutes"}, nil},
	"it was silent and sends now": {faulty("silent", "Nothing came for 5 minutes of this period. At its end the router sends again."), nil, nil},
	"nothing came yet":            {neverHeard, map[string]string{"sends": "Nothing came in the past hour"}, ofQuiet},
	"it is new":                   {notMeasuredYet, nil, ofUnmeasured},
	"packets come twice":          {faulty("copies", "9 packets came twice."), map[string]string{"sends": "Packets come twice"}, nil},
	"fields are missing": {func(at *lookedAt) {
		at.learned[301] = learned{Missing: []string{"INPUT_SNMP", "TCP_FLAGS", "TOS"}}
		faulty("missing-field", "It does not send INPUT_SNMP, TCP_FLAGS, TOS.")(at)
	}, map[string]string{"fields": "No input interface, TCP flags and 1 more"}, nil},
	"no direction": {func(at *lookedAt) {
		at.seen[301].Undirected = true
		faulty("missing-field", "It measures both directions, and its records do not say which one they are of.")(at)
	}, map[string]string{"fields": "No direction"}, nil},
	"30 minutes":        {func(at *lookedAt) { at.states[301] = routerTimes{301, 0, 1_800_000, 15_000} }, map[string]string{"timeouts": "30 minutes, not 60 seconds"}, nil},
	"both are too long": {func(at *lookedAt) { at.states[301] = routerTimes{301, 0, 120_000, 30_000} }, map[string]string{"timeouts": "2 minutes, not 60 seconds. Inactive 30 seconds, not 15"}, nil},
	"a tenth more":      {func(at *lookedAt) { at.states[301] = routerTimes{301, 0, 66_000, 16_000} }, nil, nil},
	"more than a tenth": {func(at *lookedAt) { at.states[301] = routerTimes{301, 0, 67_000, 15_000} }, map[string]string{"timeouts": "67 seconds, not 60 seconds"}, nil},
	"no long flow":      {func(at *lookedAt) { at.states[301] = routerTimes{301, 0, 0, 15_000} }, nil, map[string]string{"timeouts": "No long flow yet"}},
	"no end of a flow":  {func(at *lookedAt) { at.states[301] = routerTimes{301, 0, 60_000, 0} }, nil, map[string]string{"timeouts": "No inactive timeout seen yet"}},
	"the clock is behind": {func(at *lookedAt) {
		at.seen[301].ClockMs = 90_000
		faulty("clock", "Its clock is 90 seconds behind.")(at)
	}, map[string]string{"clock": "The clock is 90 seconds behind"}, nil},
	"times of no use":   {faulty("bad-times", "3 records had a time of no use."), map[string]string{"clock": "Some times cannot be right"}, nil},
	"it samples":        {func(at *lookedAt) { at.seen[301].Sampling = 100; faulty("sampled", "")(at) }, map[string]string{"loss": "One packet in 100"}, nil},
	"it loses":          {func(at *lookedAt) { at.seen[301].LostAll = 0.03; faulty("losing", "")(at) }, map[string]string{"loss": "3.0% is lost"}, nil},
	"no traffic":        {func(at *lookedAt) { at.metered.busy[301] = false }, nil, map[string]string{"roles": "No traffic in the past hour"}},
	"a role is missing": {func(at *lookedAt) { at.metered.bare[301] = 2 }, map[string]string{"roles": "2 interfaces without a role"}, nil},
	"a proposal that mends it": {func(at *lookedAt) {
		at.proposals[301] = 3
		faulty("arrival-not-metered", "")(at)
		faulty("egress-metering", "")(at)
	}, map[string]string{"roles": "3 proposals"}, nil},
	"a LAN at the wrong end": {func(at *lookedAt) { at.metered.deaf[301] = true; faulty("egress-metering", "")(at) }, map[string]string{"roles": "Not measured as it arrives"}, nil},
	"no LAN as it arrives": {func(at *lookedAt) { // the fault names a second way, and flo advises against it for a LAN
		at.metered.deaf[301], at.seen[301].Unmetered = true, true
		faulty("arrival-not-metered", "Or say that it is measured where its traffic leaves.")(at)
		faulty("egress-metering", "")(at)
	}, map[string]string{"roles": "Not measured as it arrives"}, nil},
	"a monitor too many":          {faulty("egress-metering", ""), map[string]string{"roles": "Also measured as it leaves"}, nil},
	"the sample is not there yet": {func(at *lookedAt) { at.once = &apitypes.CountedOnce{} }, nil, map[string]string{"counted-once": "Not looked at yet"}},
	"it counted twice": {func(at *lookedAt) {
		at.once.Items = []apitypes.CountedOnceFinding{{Kind: "twice", Router: apitypes.Ref{Id: "301"}, Interface: apitypes.Ref{Name: "Te0/0/1"}, Share: 0.38, Text: "a", Next: "b"}, {Kind: "nowhere", Router: apitypes.Ref{Id: "302"}}}
	}, map[string]string{"counted-once": "38% counts twice on Te0/0/1"}, nil},
	"findings that nobody lists": {func(at *lookedAt) { at.once.Total = 200 }, nil, map[string]string{"counted-once": "Too many findings elsewhere"}},
	"addresses are missing":      {faulty("no-addresses", ""), map[string]string{"counted-once": "Addresses are missing"}, nil},
	"too few bytes":              {func(at *lookedAt) { at.bytes[301].hours[0].flo = 5e7 }, map[string]string{"bytes": "50% of what Gi1 counted. Good: 90 to 102%"}, nil},
	"no counters":                {func(at *lookedAt) { at.bytes[301] = &lines{circuit: true} }, nil, map[string]string{"bytes": "No counters yet"}},
}

// TestEachCheckInEachState has what the page First week says, and that nothing else changes with it.
func TestEachCheckInEachState(t *testing.T) {
	for name, x := range stateCases {
		at := seenRight(x.change)
		now := time.Now()
		got := at.checks(&model.Router{ID: 301}, now.Add(-30*time.Hour), now)
		if got.Day != 2 || !got.Shown || len(got.Checks) != 8 {
			t.Errorf("%s: %+v", name, got)
		}
		for i, id := range []string{"sends", "fields", "timeouts", "clock", "loss", "roles", "counted-once", "bytes"} {
			c := got.Checks[i]
			state, text := apitypes.RouterCheckState("good"), c.Text
			if x.fix[id] != "" {
				state, text = "fix", x.fix[id]
			} else if x.unknown[id] != "" {
				state, text = "unknown", x.unknown[id]
			}
			if strings.Contains(c.Next, "where its traffic leaves") {
				t.Errorf("%s: %q", name, c.Next)
			}
			if string(c.Id) != id || c.State != state || c.Text != text || c.Text == "" || state == "fix" && c.Next == "" {
				t.Errorf("%s: %s is %+v, want %s %q", name, id, c, state, text)
			}
		}
	}
}

// TestTheWordsOfTheLoss: that a router names no sampling is a sentence of its own, also when a little is lost.
func TestTheWordsOfTheLoss(t *testing.T) {
	for want, m := range map[string]measured{
		"Nothing is lost": {Sampling: 1}, "Nothing is lost. The router names no sampling": {}, "under 0.1% is lost": {Sampling: 1, LostAll: 0.0005}, "under 0.1% is lost. The router names no sampling": {LostAll: 0.0005},
	} {
		if got := lossWords(&m); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// TestASourceThatARouterLeft: a router that is set up anew sends from another source ID, and the row of the old one stays. It says nothing of today.
func TestASourceThatARouterLeft(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	made[apitypes.Effect](w.bench, w.admin, "POST", "/interfaces/roles", apitypes.RoleChange{Interfaces: []int64{w.ports["S01 wan"]}, Measured: "leaving"}) // so that a direction is asked for
	number := uint64(1)
	says := func(what string, wrong bool, states ...model.RouterState) {
		t.Helper()
		for i := range states {
			states[i].Router, states[i].First = uint32(w.router["S01"]), w.end.Add(-72*time.Hour)
		}
		number++
		w.put(&spool.Batch{Number: number, Collector: 1, Health: []model.Health{{Collector: model.CollectorMinute{Time: w.end.Unix(), Name: "flo01"}, States: states}}})
		checks := made[apitypes.RouterChecksList](w.bench, w.admin, "GET", "/routers/checks?router="+text(w.router["S01"]), nil).Items[0].Checks
		want := map[bool][2]string{true: {"No direction. No TCP flags", "30 minutes, not 60 seconds"}, false: {"No field is missing", "60 and 15 seconds"}}[wrong]
		if checks[1].Text != want[0] || checks[2].Text != want[1] {
			t.Errorf("%s: %q and %q, want %q", what, checks[1].Text, checks[2].Text, want)
		}
		if got := slices.Contains(w.faultsOf("1h")["S01-r01"], "missing-field"); got != wrong {
			t.Errorf("%s: Data quality says that a field is missing: %v", what, got)
		}
	}
	w.sql("TRUNCATE TABLE router_state")
	old := model.RouterState{Domain: 7, Last: w.end.Add(-48 * time.Hour), ActiveMs: 1_800_000, IdleMs: 15_000, Missing: []string{"TCP_FLAGS", "DIRECTION"}, Undirected: true}
	says("its only source, that is silent", true, old)
	now := model.RouterState{Domain: 8, Last: old.Last.Add(30 * time.Minute), ActiveMs: 60_000, IdleMs: 15_000}
	says("two sources at once", true, now)
	now.Last = w.end
	says("the old one is silent", false, now)
}

// TestHowLongARouterStays: after its first days it goes, unless there is something to fix. One that a file named and nobody turned on goes too.
func TestHowLongARouterStays(t *testing.T) {
	now := time.Now()
	for name, x := range map[string]struct {
		days   int
		limit  int64
		change func(*lookedAt)
		day    int64
		shown  bool
	}{
		"the seventh day": {6, 7, func(*lookedAt) {}, 7, true}, "the eighth day": {7, 7, func(*lookedAt) {}, 8, false}, "another limit": {7, 8, func(*lookedAt) {}, 8, true},
		"something to fix": {30, 7, func(at *lookedAt) { at.metered.bare[301] = 1 }, 31, true}, "not known": {30, 7, func(at *lookedAt) { at.bytes = nil }, 31, false},
		"nobody turned it on": {30, 7, func(at *lookedAt) {
			delete(at.states, 301)
			at.seen[301].Last, at.seen[301].Reporting = 0, false
			at.faults[301] = []apitypes.RouterFault{{Fault: "silent"}}
		}, 31, false},
	} {
		at := seenRight(x.change)
		at.limits = model.LimitsOf(map[model.LimitKey]int64{model.LimitRouterDays: x.limit})
		if got := at.checks(&model.Router{ID: 301}, now.Add(-time.Duration(x.days)*day), now); got.Day != x.day || got.Shown != x.shown {
			t.Errorf("%s: day %d, shown %v", name, got.Day, got.Shown)
		}
	}
}

// TestTheFirstDaysOfARouter: a file can name a router long before it begins to send. Its days count from its first packet, on First week and for the
// way that Welcome leads.
func TestTheFirstDaysOfARouter(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	now := w.clock.Now()
	for _, x := range []struct {
		what         string
		added, first time.Time
		page         string
	}{
		{"a new router", now, now.Add(-time.Hour), "/admin/first-week"},
		{"older routers", now.Add(-8 * day), now.Add(-8 * day), "/quality"},
		{"one that a file named long ago", now.Add(-8 * day), now.Add(-time.Hour), "/admin/first-week"},
	} {
		_, err := w.db.Exec(t.Context(), "UPDATE router SET created_at = $1", x.added)
		must(t, err)
		w.sql(`ALTER TABLE router_state UPDATE state = replaceRegexpOne(state, '"first":"[^"]*"', '"first":"%s"') WHERE 1`, x.first.UTC().Format(time.RFC3339))
		if steps, _ := stepsOf(w.bench); steps["flows"].Page != x.page {
			t.Errorf("with %s Welcome leads to %s", x.what, steps["flows"].Page)
		}
		all := made[apitypes.RouterChecksList](w.bench, w.admin, "GET", "/routers/checks?all=true", nil).Items
		if young := slices.ContainsFunc(all, func(r apitypes.RouterChecks) bool { return r.Day <= 7 }); young != (x.page != "/quality") {
			t.Errorf("with %s First week says that one is new: %v", x.what, young)
		}
	}
}

// TestThePageJudgesAnew: a limit that an admin changes counts at once, and the answer names it.
func TestThePageJudgesAnew(t *testing.T) {
	w := newWorld(t)
	w.clock.Set(w.clock.Now().Truncate(time.Hour).Add(10 * time.Minute))
	w.end = model.Settled(w.clock.Now())
	w.carry(usual...)
	for from := 0; from < 3600; from += 900 {
		w.reads("S01", 2, from, 900, 9e6)
	}
	at := w.clock.Now().Truncate(time.Hour).Add(-time.Hour).Unix()
	w.sql("INSERT INTO interface_1h (time, router, interface, direction, category, dscp, collector, bytes, packets, flows, batch) SELECT %d, %d, 2, %d, 1, 0, 1, 32400000, 1, 1, 1", at, w.router["S01"], model.In)
	_, err := w.db.Exec(t.Context(), "UPDATE router SET created_at = $1", w.clock.Now().Add(-5*day))
	must(t, err)
	w.sql(`ALTER TABLE router_state UPDATE state = replaceRegexpOne(replace(state, '"missing":["dscp"]', '"missing":[]'), '"first":"[^"]*"', '"first":"2026-01-01T00:00:00Z"') WHERE 1`)
	get := func(path string) apitypes.RouterChecksList {
		t.Helper()
		return made[apitypes.RouterChecksList](w.bench, w.admin, "GET", "/routers/checks"+path, nil)
	}
	bytes := func() apitypes.RouterCheck {
		t.Helper()
		return get("?router=" + text(w.router["S01"])).Items[0].Checks[7]
	}
	revision := int64(0)
	set := func(key string, value int64) {
		t.Helper()
		revision = made[apitypes.CheckLimits](w.bench, w.admin, "PUT", "/check-limits?revision="+text(revision), apitypes.CheckLimitsInput{Items: []apitypes.CheckLimitInput{{Key: key, Value: &value}}}).Revision
	}
	if c := bytes(); c.State != "good" || c.Text != "90% of what its interfaces counted. Good: 90 to 102%" {
		t.Errorf("%+v", c)
	}
	set("bytes-low", 95)
	if c := bytes(); c.State != "fix" || c.Text != "90% of what Te2 counted. Good: 95 to 102%" {
		t.Errorf("%+v", c)
	}
	set("bytes-low", 50)
	if c := bytes(); c.State != "good" || c.Text != "90% of what its interfaces counted. Good: 50 to 102%" {
		t.Errorf("%+v", c)
	}
	names := func(l apitypes.RouterChecksList) (out string) {
		for _, x := range l.Items {
			out += x.Router.Name[:3] + " "
		}
		return out
	}
	// S02 lost records, so it stays. The two others go after their first days.
	if got := get(""); names(got) != "S02 DC1 S01 " || got.Fix != 1 || got.Total != 3 || got.Items[0].Day != 6 {
		t.Errorf("%s: %+v", names(got), got)
	}
	set("router-days", 5)
	if got := get(""); names(got) != "S02 " || got.Limits[0].Value != 5 || got.Limits[0].Shipped != 7 {
		t.Errorf("%s: %+v", names(got), got)
	}
	if got := get("?all=true"); names(got) != "S02 DC1 S01 " {
		t.Error(names(got))
	}
	w.wants(w.admin, "GET", "/routers/checks?router=999999", nil, 404, "not_found")
	if got := made[apitypes.CheckLimits](w.bench, w.reader, "GET", "/check-limits", nil); got.Revision != revision || got.Items[0].Value != 5 {
		t.Errorf("%+v", got)
	}
}
