package api

import (
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestTheWordsOfTheBytes has each answer of the check, without a database.
func TestTheWordsOfTheBytes(t *testing.T) {
	hour := func(name string, flo, counter float64) hourCounted {
		return hourCounted{name: name, flo: flo, counter: counter}
	}
	for name, x := range map[string]struct {
		in    *lines
		state apitypes.RouterCheckState
		text  string
	}{
		"nothing to compare":         {nil, "unknown", "No circuit to compare"},
		"no circuit":                 {&lines{}, "unknown", "No circuit to compare"},
		"only a line with a tunnel":  {&lines{tunnel: true}, "unknown", "A tunnel fills the line too"},
		"nobody reads the counters":  {&lines{circuit: true}, "unknown", "No counters yet"},
		"no hour is whole":           {&lines{circuit: true, read: true}, "unknown", "No whole hour yet"},
		"a quiet hour":               {&lines{circuit: true, read: true, hours: []hourCounted{hour("Gi1", 0, 999_999)}}, "unknown", "Under 1 MB in the hour"},
		"right":                      {&lines{circuit: true, read: true, hours: []hourCounted{hour("Gi1", 98e6, 100e6), hour("Gi2", 0, 10)}}, "good", "98% of what its interfaces counted. Good: 90 to 102%"},
		"at the lowest":              {&lines{circuit: true, read: true, hours: []hourCounted{hour("Gi1", 90e6, 100e6)}}, "good", "90% of what its interfaces counted. Good: 90 to 102%"},
		"at the highest":             {&lines{circuit: true, read: true, hours: []hourCounted{hour("Gi1", 102e6, 100e6)}}, "good", "102% of what its interfaces counted. Good: 90 to 102%"},
		"one interface lacks a part": {&lines{circuit: true, read: true, hours: []hourCounted{hour("Gi1", 98e6, 100e6), hour("Gi2", 72e6, 100e6), hour("Gi3", 80e6, 100e6)}}, "fix", "72% of what Gi2 counted. Good: 90 to 102%"},
		"nothing of it":              {&lines{circuit: true, read: true, hours: []hourCounted{hour("Gi1", 0, 100e6)}}, "fix", "0% of what Gi1 counted. Good: 90 to 102%"},
		"too much":                   {&lines{circuit: true, read: true, hours: []hourCounted{hour("Gi1", 200e6, 100e6)}}, "fix", "200% of what Gi1 counted. Good: 90 to 102%"},
	} {
		got := x.in.judge(90, 102)
		if got.State != x.state || got.Text != x.text || got.Id != "bytes" || got.State != "good" && got.Next == "" || (got.State == "fix") != (got.Lines.IosXe != "") {
			t.Errorf("%s: %+v, want %s %q", name, got, x.state, x.text)
		}
	}
}

// TestWhatToTypeForTheBytes: with too few, the lines show which monitors an interface has, and then put a missing one on it. With too many they only show.
func TestWhatToTypeForTheBytes(t *testing.T) {
	look, input := typed["look"], typed["input"]
	for flo, want := range map[float64]apitypes.RouterLines{5e7: {IosXe: look.IosXe + "\n" + input.IosXe, Junos: look.Junos + "\n" + input.Junos}, 2e8: look} {
		if got := (&lines{circuit: true, read: true, hours: []hourCounted{{name: "Gi1", flo: flo, counter: 1e8}}}).judge(90, 102).Lines; got != want {
			t.Errorf("with %g of 100 MB: %+v", flo, got)
		}
	}
	for _, line := range []string{"show flow interface ", "FLO-V4 statistics", "FLO-V6 statistics"} { // else nobody sees which monitor is missing
		if !strings.Contains(look.IosXe, line) {
			t.Errorf("the lines to look at a router lack %q", line)
		}
	}
}

// hour writes what flo and the counters have of one interface in the hour that began so many hours before the newest whole one. minutes is how many of
// the hour the router reported in.
func (w *world) hour(ago int, router string, index int, flo float64, packets, minutes int) {
	at := w.clock.Now().Truncate(time.Hour).Add(-time.Duration(ago+1) * time.Hour).Unix()
	w.sql("INSERT INTO interface_1h (time, router, interface, direction, category, dscp, collector, bytes, packets, flows, batch) SELECT %d, %d, %d, %d, 1, 0, 1, %d, %d, 1, 1", at, w.router[router], index, model.In, int64(flo), packets)
	w.sql("INSERT INTO router_1m (time, router, domain, collector, site, reporting, packets, records) SELECT %d + 60 * number, %d, 0, 1, 1, number < %d, 1, 1 FROM numbers(60)", at, w.router[router], minutes)
}

// reads writes a reading that began so many seconds after the newest whole hour did.
func (w *world) reads(router string, index, from, seconds int, bytes float64) {
	at := w.clock.Now().Truncate(time.Hour).Add(-time.Hour).Unix() + int64(from)
	w.sql("INSERT INTO interface_counter (time, router, interface, seconds, in_bytes, source) SELECT %d, %d, %d, %d, %d, 'snmp'", at, w.router[router], index, seconds, int64(bytes))
}

// TestACounterWithoutFraming: Junos leaves the layer 2 bytes out of its counters by default. Such an interface is good when the flows have all of it, whatever
// the size of its packets. A loss stays one, and so does a second monitor.
func TestACounterWithoutFraming(t *testing.T) {
	for name, x := range map[string]struct {
		size  float64 // bytes of a packet, without framing
		layer float64 // what the counter adds to each
		part  float64 // of the packets that the flows have
		state apitypes.RouterCheckState
		text  string
	}{
		"small packets":                      {80, 0, 1, "good", "100% of"},
		"packets of 600 bytes":               {600, 0, 1, "good", "100% of"},
		"large packets":                      {1500, 0, 1, "good", "101% of"},
		"half is missing":                    {300, 0, .5, "fix", "53% of"},
		"all of it twice":                    {600, 0, 2, "fix", "206% of"},
		"small packets twice":                {80, 0, 2, "fix", "245% of"},
		"with framing":                       {80, model.Framing, 1, "good", "100% of"},
		"with framing, an eighth is missing": {80, model.Framing, .875, "fix", "88% of"},
		"with framing, a tenth twice":        {600, model.Framing, 1.1, "fix", "110% of"},
	} {
		packets := 36e6 / x.size
		l := &lines{circuit: true, read: true, hours: []hourCounted{{"Gi1", x.part * packets * (x.size + model.Framing), x.part * 36e6, packets * (x.size + x.layer)}}}
		for range 2 { // the same answer each time
			if got := l.judge(90, 102); got.State != x.state || !strings.HasPrefix(got.Text, x.text) {
				t.Errorf("%s: %s %q, want %s %q", name, got.State, got.Text, x.state, x.text)
			}
		}
	}
}

// TestTheBytesAgainstTheCounters: the last whole hour that both have, for the index that the interface had then.
func TestTheBytesAgainstTheCounters(t *testing.T) {
	w := newWorld(t)
	w.clock.Set(w.clock.Now().Truncate(time.Hour).Add(10 * time.Minute))
	says := func(what, router, want string) {
		t.Helper()
		all, err := w.s.againstCounters(t.Context(), own, 0)
		must(t, err)
		if got := all[uint32(w.router[router])].judge(90, 102); !strings.HasPrefix(got.Text, want) {
			t.Errorf("%s: %q, want %q", what, got.Text, want)
		}
	}
	says("no circuit", "S02", "No circuit to compare")
	says("a circuit without counters", "S01", "No counters yet")
	quarter := func(from, seconds int) { w.reads("S01", 2, from, seconds, float64(seconds)*1e4) } // 36 MB an hour
	for i := range 4 {                                                                            // the hour before the last one, whole, with readings that begin 7 minutes late: so the first one covers a part of it
		quarter(-3600-480+900*i, 900)
	}
	w.hour(1, "S01", 2, 35e6, 1, 60)
	says("a reading for a part of the hour is missing", "S01", "No whole hour yet")
	quarter(-480, 900)
	says("two readings with a part of the hour", "S01", "97% of what its interfaces counted. ")
	w.hour(0, "S01", 2, 18e6, 1, 60)
	says("the last hour is not whole", "S01", "97% of what its interfaces counted. ")
	quarter(420, 900) // the counter began again in the reading after this one, so there is none
	quarter(2220, 900)
	quarter(3120, 900)
	says("a counter that began again", "S01", "97% of what its interfaces counted. ")
	quarter(1320, 900)
	says("the last hour is whole", "S01", "50% of what Te2 counted. ")
	w.hour(0, "S01", 2, 0, 900_000, 60) // the counter has 18 bytes more for each packet, which no flow has. With small packets that is a large part
	says("the line has small packets", "S01", "95% of what its interfaces counted. Good: 90 to 102%")
	for code, want := range map[string]int{"S01": 1, "S02": 0} { // a script that waits for one router asks for the counters of no other
		if one, err := w.s.againstCounters(t.Context(), own, uint32(w.router[code])); err != nil || len(one) != want || want == 1 && len(one[uint32(w.router[code])].hours) != 1 {
			t.Errorf("only %s: %+v %v", code, one, err)
		}
	}
	w.hour(0, "S01", 2, 16.2e6, 0, 60) // now the bytes of the flows alone are 95% of the counter, and with the framing 140%: this counter leaves it out
	says("the counter has no framing", "S01", "95% of ")
	w.sql("ALTER TABLE router_1m UPDATE reporting = false WHERE time = toStartOfHour(time) + 600 AND time >= %d", w.clock.Now().Truncate(time.Hour).Add(-time.Hour).Unix())
	says("the router was silent for a minute", "S01", "97% of what its interfaces counted. ")
	// The interface got the index 3 in the middle of the hour before the last one. What the index 2 has since is of another interface.
	_, err := w.db.Exec(t.Context(), "UPDATE interface_index SET valid = tstzrange(lower(valid), $1) WHERE interface_id = $2", w.clock.Now().Truncate(time.Hour).Add(-90*time.Minute), w.ports["S01 wan"])
	must(t, err)
	w.old()
	says("the index went to another interface", "S01", "No whole hour yet")
	// It goes on with the index 3, so its counter is whole. But the summary of that hour has under the index 2 what the other interface carried too.
	_, err = w.db.Exec(t.Context(), "INSERT INTO interface_index (interface_id, router_id, index, valid) SELECT $1, $2, 3, tstzrange($3, NULL)", w.ports["S01 wan"], w.router["S01"], w.clock.Now().Truncate(time.Hour).Add(-90*time.Minute))
	must(t, err)
	w.old()
	w.reads("S01", 3, -1380, 900, 9e6)
	w.reads("S01", 3, -480, 900, 9e6)
	w.hour(1, "S01", 3, 18e6, 1, 60)
	says("the interface got another index in that hour", "S01", "No whole hour yet")
	// A tunnel ends at the router.
	made[apitypes.Effect](w.bench, w.admin, "POST", "/interfaces/roles", apitypes.RoleChange{Interfaces: []int64{w.ports["S01 hosts"]}, Role: "tunnel"})
	says("a tunnel fills the line", "S01", "A tunnel fills the line too")
	made[apitypes.Effect](w.bench, w.admin, "POST", "/interfaces/roles", apitypes.RoleChange{Interfaces: []int64{w.ports["S01 hosts"]}, Role: "hosts"})
	made[apitypes.Effect](w.bench, w.admin, "POST", "/interfaces/roles", apitypes.RoleChange{Interfaces: []int64{w.ports["S01 wan"]}, Measured: "leaving"})
	says("the line is measured where traffic leaves", "S01", "No circuit to compare")
}
