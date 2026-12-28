package api

import (
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spool"
)

// TestAMinuteFromTheFuture: the clock was a day ahead for one minute, and flod stored what it measured then. That minute hides neither a full
// spool nor a collector that stopped.
func TestAMinuteFromTheFuture(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	h := model.Health{Collector: model.CollectorMinute{Time: w.end.Add(24 * time.Hour).Unix(), Name: "flo01", Version: "0.0.0", Settings: w.store.Current().Version, Records: 600, SpoolLimit: 1 << 30}}
	w.put(&spool.Batch{Number: 2, Collector: 1, Health: []model.Health{h}})
	h.Collector.Time, h.Collector.SpoolBytes, h.Collector.SpoolRecords, h.Collector.Records = w.end.Unix(), 9<<30/10, 5_000_000, 0
	w.put(&spool.Batch{Number: 3, Collector: 1, Health: []model.Health{h}})
	w.later(time.Minute)
	st := made[apitypes.Status](w.bench, w.reader, "GET", "/status", nil)
	if st.SpoolRecords != 5_000_000 || st.RecordsPerSecond != 0 || !strings.Contains(strings.Join(st.Faults, " "), "more than half full") {
		t.Errorf("a full spool: %+v", st)
	}
	w.later(3 * time.Hour)
	if h := made[apitypes.Health](w.bench, w.nobody, "GET", "/health", nil); h.Status != "degraded" {
		t.Errorf("without a collector for three hours /health says %s", h.Status)
	}
	if c := made[listOf[apitypes.Collector]](w.bench, w.admin, "GET", "/collectors", nil).Items[0]; c.RecordsPerSecond != 0 || !strings.Contains(strings.Join(c.Warnings, " "), "has not reported for 3 hours") {
		t.Errorf("without a collector for three hours: %+v", c)
	}
	if r := w.send(w.admin, "GET", "/metrics", nil); !strings.Contains(string(r.body), "\nflo_records_per_second 0\n") {
		t.Errorf("%s", r.body)
	}
}

// TestLiveAfterAClockThatWasAhead: the pages heard of data from tomorrow while the clock was there. They hear of the flows that come after it.
func TestLiveAfterAClockThatWasAhead(t *testing.T) {
	w := newWorld(t)
	right := w.end
	w.end = right.Add(24 * time.Hour)
	w.clock.Set(w.end)
	w.carry(usual[0])
	w.s.live.look(t.Context())
	w.clock.Set(right.Add(time.Minute))
	to, err := w.s.live.join(model.Viewer{Key: "a person"})
	must(t, err)
	w.end = right
	w.carry(usual...)
	eventually(t, "the pages hear of the new flows", func() bool { // the server looks by itself now: somebody reads
		for {
			select {
			case e := <-to:
				if e.kind == "newest" && strings.Contains(e.data, right.Add(-time.Hour).UTC().Format("2006-01-02T15:04")) {
					return true
				}
			default:
				return false
			}
		}
	})
	w.later(5 * time.Hour)
	if st := made[apitypes.Status](w.bench, w.reader, "GET", "/status", nil); st.AgeSeconds == nil || *st.AgeSeconds < int64((5*time.Hour).Seconds()) {
		t.Errorf("after five hours without a flow the newest data is of %s", st.Newest)
	}
}
