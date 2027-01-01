package exporter

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// run lets every router send once a minute, from one minute to before another, and the clock is shifted by some minutes.
func (r *rig) run(from, to, shift int) {
	for m := from; m < to; m++ {
		r.at(float64((m+shift)*60 + 10))
		r.everybody()
	}
	r.at(float64((to+shift)*60) + 2.5)
}

// The clock of the server goes back, by more than flo can correct. The measures go on at once, also after a quick restart, and
// flod says why.
func TestTheMeasuresGoOnAfterAStepBack(t *testing.T) {
	for _, step := range []int{12, 20, 60, 5 * 60} {
		r := newRig(t)
		r.run(0, 60, 0)
		r.group.opened = r.group.opened.Add(-time.Hour) // flod has run for a while
		sent := len(r.sink.Health())
		r.run(60, 65, -step)
		if n := len(r.sink.Health()) - sent; n != 5 {
			t.Errorf("a step of %d minutes: %d of 5 minutes have measures", step, n)
		}
		if f := r.group.Faults(); len(f) != 1 || !strings.Contains(f[0], "clock of this server went back") {
			t.Errorf("a step of %d minutes: the faults are %q", step, f)
		}
		first := int64(60 - step)
		if c, _ := r.share(s01, model.Out, first); c.Share == 1 {
			t.Errorf("a step of %d minutes: the minute of the step counts as complete", step)
		}
		r.wantShare(s01, model.Out, first+2, 1, 1, 1)
		r.wantShare(s01, model.In, first+2, 1, 1, 1)
		if got := r.row(r01, first+2); got.Records != 10 {
			t.Errorf("a step of %d minutes: %+v", step, got)
		}
		r.restart()
		r.run(65, 68, -step)
		if n := len(r.sink.Health()) - sent; n != 8 {
			t.Errorf("a step of %d minutes and a restart: %d of 8 minutes have measures", step, n)
		}
	}
}

// The clock was a day ahead for a minute. A flod that starts with a clock that is ahead is the same.
func TestTheMeasuresGoOnAfterAClockThatWasAhead(t *testing.T) {
	const day = 24 * 60
	r := newRig(t)
	r.run(0, 5, 0)
	r.run(5, 7, day)
	if r.run(7, 12, 0); len(r.group.Faults()) != 1 { // of the clock, and not of the spool
		t.Errorf("the faults are %q", r.group.Faults())
	}
	r.wantShare(s01, model.Out, 9, 1, 1, 1)
	r.wantShare(s01, model.In, 9, 1, 1, 1)

	r = newRig(t)
	_ = r.group.Close()
	r.clock.Set(time.UnixMilli(start + day*minute))
	r.dir = t.TempDir()
	r.open()
	r.everybody()
	r.run(0, 5, 0)
	r.wantShare(s01, model.Out, 3, 1, 1, 1)
}

// After a step that flo can correct, each minute that came twice has the records of both times.
func TestASmallStepBackIsCorrected(t *testing.T) {
	r := newRig(t)
	r.run(0, 30, 0)
	r.run(30, 45, -10)
	for m := int64(20); m < 30; m++ {
		if got := r.row(r01, m); got.Records != 20 {
			t.Errorf("minute %d: %+v", m, got)
		}
	}
}

// flod stops 20 seconds into a minute, and the routers go on. That minute lacks records, however long the stop was.
func TestTheMinuteOfAStopIsIncomplete(t *testing.T) {
	for _, minutes := range []int64{5, 30, 600} {
		r := newRig(t)
		r.at(10)
		r.everybody()
		r.at(20)
		r.everybody()
		_ = r.group.Close()
		for k := range addresses {
			r.seq[k] += uint32(minutes * 6) // one packet each 10 seconds went by
		}
		r.clock.Set(time.UnixMilli(start + minutes*minute + 25_000))
		r.open()
		r.everybody()
		r.at(float64(minutes*60) + 62.5)
		c, _ := r.share(s01, model.Out, 0)
		if got := r.row(r01, 0); got.LostRecords < 35 || got.LostRecords > 40 || c.Share > 0.4 {
			t.Errorf("a stop of %d minutes: %d records are lost in its minute, and the share is %v", minutes, got.LostRecords, c.Share)
		}
	}
}

// refusing is a spool that takes no measures.
type refusing struct{ model.HealthSink }

func (refusing) PutHealth(context.Context, model.Health) error { return errors.New("no space left") }

// The spool takes no measures for 40 minutes, and flod starts again. All of them go out then.
func TestMeasuresThatWaitLiveThroughARestart(t *testing.T) {
	r := newRig(t)
	r.group.Health = refusing{r.sink}
	r.run(0, 40, 0)
	r.restart()
	r.run(40, 42, 0)
	for m := range int64(42) {
		r.wantShare(s01, model.In, m, 1, 1, 1)
	}
	var minutes []int64
	for _, h := range r.sink.Health() {
		minutes = append(minutes, h.Collector.Time)
	}
	if !slices.IsSorted(minutes) || len(minutes) != 42 {
		t.Errorf("%d minutes went out, in order: %v", len(minutes), slices.IsSorted(minutes))
	}
	r.group.Health = refusing{r.sink}
	r.run(42, 42+maxUnsent+1, 0)
	if f := strings.Join(r.group.Faults(), " "); !strings.Contains(f, "flod gives up the oldest") {
		t.Errorf("the faults are %q", f)
	}
}

// A field site with a line of its own to the Internet: its own router counts what comes in there.
func TestASiteWithALineOfItsOwn(t *testing.T) {
	r := newRig(t)
	r.group.Use(settings(2, func(s *model.Settings) {
		s.Interfaces = append(s.Interfaces, model.Interface{ID: 1, Router: r01, Role: model.RoleFirewall, Indexes: []model.IndexPeriod{{Index: 4}}})
	}))
	r.run(0, 2, 0)
	for m := 2; m < 8; m++ {
		r.at(float64(m*60 + 10))
		r.normal(r02, s02)
		r.normal(hub, dc1)
	}
	r.at(8*60 + 2.5)
	r.wantShare(s01, model.In, 0, 2, 2, 1)
	r.wantShare(s01, model.In, 4, 2, 1, 0.5)
	r.wantShare(s01, model.Out, 4, 1, 0, 0)
	r.wantShare(s02, model.In, 4, 1, 1, 1)
	r.wantShare(dc1, model.In, 4, 1, 1, 1)
}

// A sender of another format waits in the list too: an admin who looks for a new router finds it there.
func TestASenderOfAnotherFormatIsListed(t *testing.T) {
	s := newSenders(2)
	five := make([]byte, 72)
	five[1], five[3] = 5, 1
	a, b, c := netip.MustParseAddr("192.0.2.9"), netip.MustParseAddr("192.0.2.10"), netip.MustParseAddr("192.0.2.11")
	for _, x := range []struct {
		from    netip.Addr
		packet  []byte
		version uint16
	}{{a, five, 5}, {b, []byte("this is something else"), 0x7468}, {c, five, 5}} {
		if version, full := s.see(x.from, x.packet, start, false); version != x.version || full {
			t.Errorf("%s: version %d, full %v", x.from, version, full)
		}
	}
	list, all := s.minute(start / minute)
	want := []model.Sender{{Time: start / 1000, Address: a, Format: "netflow-v5", Packets: 1}, {Time: start / 1000, Address: b, Format: "other", Packets: 1}}
	if !slices.Equal(list, want) || all != 3 {
		t.Errorf("%d packets, and the list has %+v", all, list)
	}
}

// After a loss of power the counters must not know flows that are gone: the flows go to the disk first.
func TestTheFlowsAreFlushedBeforeTheCounters(t *testing.T) {
	r := newRig(t)
	flushed, counters := -1, true
	r.group.Flush = func() {
		flushed = len(r.sink.Flows())
		_, err := os.Stat(filepath.Join(r.dir, countersFile))
		counters = err == nil
	}
	r.at(10)
	r.everybody()
	if err := r.group.Save(); err != nil {
		t.Fatal(err)
	}
	if flushed != 40 || counters {
		t.Errorf("at the flush %d of 40 flows were there, and the counters were written: %v", flushed, counters)
	}
}

// The clock was behind for some minutes, and is right again: nobody measured the time in between, and what was said of it before
// stays. Once a flod starts with such a clock, and once it goes back while flod runs.
func TestAClockThatWasBehindLeavesTheMeasures(t *testing.T) {
	const minutes, wrong = 300, 3
	for _, restart := range []bool{true, false} {
		r := newRig(t)
		r.run(0, minutes, 0)
		if restart {
			_ = r.group.Close()
			r.clock.Set(time.UnixMilli(start + 5000))
			r.open()
			r.run(0, wrong, 0)
		} else {
			r.group.opened = r.group.opened.Add(-time.Hour)
			r.run(minutes, minutes+wrong, -minutes)
		}
		r.step(time.UnixMilli(start + (minutes+wrong)*minute + 10_000))
		r.run(minutes+wrong, minutes+wrong+3, 0)
		for m := int64(wrong + 1); m < minutes; m++ {
			if got := r.row(r01, m); got.Records != 10 || !got.Reporting {
				t.Fatalf("restart %v: minute %d: %+v", restart, m, got)
			}
			r.wantShare(s01, model.Out, m, 1, 1, 1)
		}
		r.wantShare(s01, model.Out, minutes+wrong+1, 1, 1, 1)
		if f := r.group.Faults(); len(f) != 1 || !strings.Contains(f[0], "went ahead by") {
			t.Errorf("restart %v: the faults are %q", restart, f)
		}
	}
}

// A flod that was killed before it ever saved its state cannot say what is lost. So the minute in which the next one starts never
// counts as complete.
func TestAFlodThatNeverSavedItsState(t *testing.T) {
	r := newRig(t)
	for _, second := range []float64{10, 12, 14, 70} {
		r.at(second)
		r.open()
		r.everybody()
	}
	r.at(4*60 + 2.5)
	for m := range int64(2) {
		r.wantShare(s01, model.Out, m, 0, 0, 0)
	}
}
