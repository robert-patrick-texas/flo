//go:build load

package load

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/tests/rig"
)

// TestPT03Rate is PT-03. 100,000 records a second for an hour, and 250,000 for 15 minutes. No record is lost without a report, the
// spool empties, and every total equals the truth of flogen.
func TestPT03Rate(t *testing.T) {
	t.Run("steady", func(t *testing.T) {
		dir := t.TempDir()
		r := send(t, dir, steady(t, dir, seconds(t)))
		r.result(t, fmt.Sprintf("PT-03: %s records a second for %d s", word(rate(t)), seconds(t)), rate(t), r.truth.To)
	})
	burst, long := size(t, "BURST_RATE", 250_000), size(t, "BURST_SECONDS", 900)
	t.Run("burst", func(t *testing.T) {
		if long == 0 {
			t.Skip("FLO_LOAD_BURST_SECONDS=0 leaves the burst out")
		}
		// The first minute of a burst is not full yet, so it is one minute longer. A small run has less around it.
		before, after := 240, 600
		if long < 900 {
			before, after = 60, 60
		}
		dir := t.TempDir()
		from, to := before, before+long+60
		file := scenario(t, dir, "load-burst", map[string]string{"records_per_second = 100000": fmt.Sprintf("records_per_second = %d", rate(t)),
			"records_per_second = 250000": fmt.Sprintf("records_per_second = %d", burst), "minutes = .*": fmt.Sprintf("minutes = %d", (to+after+59)/60),
			"from = 240": fmt.Sprintf("from = %d", from), "to = .*": fmt.Sprintf("to = %d", to)})
		r := send(t, dir, file)
		r.result(t, fmt.Sprintf("PT-03: %s records a second for %d s, after %s", word(burst), long, word(rate(t))), burst, r.truth.From.Add(time.Duration(to)*time.Second))
	})
}

// steady is the scenario of the steady load, with the size of this run.
func steady(t *testing.T, dir string, seconds int) string {
	t.Helper()
	return scenario(t, dir, "load-steady", map[string]string{"records_per_second = .*": fmt.Sprintf("records_per_second = %d", rate(t)),
		"minutes = .*": fmt.Sprintf("minutes = %d", (seconds+59)/60)})
}

// late is how many seconds behind its time flogen may be. More, and the rate is not the one of the test.
const late = 1.0

// result judges a run, and says what it measured. over is when the highest rate ended.
func (r *traffic) result(t *testing.T, title string, highest int, over time.Time) *loss {
	t.Helper()
	l := losses(t, r)
	w := r.watch
	out := &table{Title: title, Columns: []string{"What", "Value", "Unit"}}
	out.add("Sent by flogen", l.sent, "records")
	out.add("Sent by flogen", l.packets, "packets")
	out.add("Stored", l.stored, "records")
	out.add("Lost", l.lost, "records")
	out.add("Lost, says flod", l.said, "records")
	out.add("Of these, names of interfaces and the sampling", l.tables, "records of IPFIX that are no flows")
	out.add("Dropped by the kernel", w.drops, "packets")
	out.add("Dropped by the kernel, says flod", l.kernel, "packets")
	out.add("The sender was late by at most", r.late, "s")
	for _, n := range numbers(t, r.flows, "SELECT [intDiv(max(records), 60), intDiv(max(peak_10s), 10)] AS n FROM collector_1m FINAL") {
		out.add("Read by flod in its busiest minute", n[0], "records/s")
		out.add("Read by flod in its busiest 10 seconds", n[1], "records/s")
	}
	r.spool(t, out, highest, over)
	r.cost(out)
	r.disk(t, out, l.stored)
	answer := r.says(t)
	out.Notes = append(out.Notes, "The answer about the total says: "+answer)
	say(t, out)

	for _, line := range l.silent {
		t.Error(line)
	}
	if l.lost > 0 && strings.HasPrefix(answer, "complete") {
		t.Errorf("%d records are lost, and flo calls the total complete", l.lost)
	}
	if r.late > late {
		t.Errorf("flogen was up to %.1f s late: the sender or this host is the limit here, and not flod. The rate was not the one of this test", r.late)
	}
	if l.lost > 0 {
		t.Logf("%d records are lost, so the totals cannot equal the truth, and are not compared", l.lost)
		return l
	}
	rig.Equal(t, rig.Questions(r.flows, r.settings, r.truth), r.settings, r.truth)
	return l
}

// spool says how much waited, and for how long. A spool that empties holds less than ten seconds of flows: a batch always fills.
func (r *traffic) spool(t *testing.T, out *table, highest int, over time.Time) {
	t.Helper()
	w := r.watch
	most := w.highest()
	out.add("The spool held at most", most.records, "records")
	out.add("The spool held at most", slices.MaxFunc(append(w.samples, sample{}), func(a, b sample) int { return int(int64(a.bytes) - int64(b.bytes)) }).bytes/1_000_000, "MB")
	out.add("That was", most.at.Sub(w.began).Seconds(), "s after the start")
	back := w.below(over, uint64(10*highest))
	out.add("The spool held less than 10 s of flows again", back, "s after the highest rate")
	out.add("The spool was empty", r.empty, "s after the last packet")
	if n := len(w.samples); n == 0 {
		t.Error("flod never said how much waits in its spool")
	} else {
		out.add("The spool held at last", w.samples[n-1].records, "records")
	}
	if back == nil {
		t.Error("the spool did not empty after the highest rate")
	}
	ages := w.ages(r.truth.To)
	out.add("Arrival to searchable: half of the questions found flows of", share(ages, 50), "s ago")
	out.add("Arrival to searchable: 95 of 100", share(ages, 95), "s ago")
	out.add("Arrival to searchable: at most", share(ages, 100), "s ago")
	for _, n := range numbers(t, r.flows, "SELECT [toUInt64(avg(searchable_ms)), toUInt64(max(searchable_ms)), toUInt64(max(write_ms))] AS n FROM collector_1m FINAL WHERE records > 0") {
		out.add("Arrival to searchable, says flod: mean, and mean of the slowest minute", fmt.Sprintf("%.2f and %.2f", float64(n[0])/1000, float64(n[1])/1000), "s")
		out.add("Time to write a batch, says flod: slowest minute", n[2], "ms")
	}
}

// cost says what each program took.
func (r *traffic) cost(out *table) {
	for _, name := range slices.Sorted(maps.Keys(r.watch.program)) {
		p := r.watch.program[name]
		out.add(name+" used", p.mean(), "processors, as a mean of the whole run")
		out.add(name+" used in its busiest minute", p.busiest(), "processors")
		out.add(name+" held at most", p.highest>>20, "MB of memory")
	}
	for f := range r.watch.faults {
		out.Notes = append(out.Notes, "flod says: "+f)
	}
}

// disk says what a record takes in each table.
func (r *traffic) disk(t *testing.T, out *table, stored uint64) {
	t.Helper()
	tables := space(t, r.flows)
	all := uint64(0)
	for _, name := range slices.Sorted(maps.Keys(tables)) {
		s := tables[name]
		all += s[0]
		if s[1] > 0 && stored > 0 {
			out.add("Table "+name, float64(s[0])/float64(stored), fmt.Sprintf("bytes for each record sent, in %s rows", word(s[1])))
		}
	}
	out.add("All tables", float64(all)/float64(max(1, stored)), "bytes for each record")
}

// says gives the word of flo on how whole the total is.
func (r *traffic) says(t *testing.T) string {
	t.Helper()
	a, err := rig.Questions(r.flows, r.settings, r.truth).Query(t.Context(), rig.Viewer, model.Query{Kind: "total", View: "counted", Measure: "bytes", Time: model.TimeRange{From: r.truth.From, To: r.truth.To}})
	if err != nil {
		t.Fatal(err)
	}
	c := a.Info.Coverage
	return fmt.Sprintf("%s, lost %.6f %q", c.Status, c.Lost, c.Notes[:min(3, len(c.Notes))])
}
