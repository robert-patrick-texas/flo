package exporter

import (
	"math"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/decode/wire"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// perMinute spreads the flows of the sink over the minutes, as the summaries do.
func (r *rig) perMinute() map[int64]float64 {
	out := map[int64]float64{}
	for _, f := range r.sink.Flows() {
		from, to := f.Span()
		for m := from / minute; m <= to/minute; m++ {
			out[m-start/minute] += float64(f.Bytes) * float64(min(to, (m+1)*minute)-max(from, m*minute)) / float64(max(1, to-from))
		}
	}
	return out
}

// Routers report a long transfer each minute. Each record has the start of the whole transfer, with the bytes since the last record or with
// all of them, or it has a start of its own.
func TestRecordsOfALongFlow(t *testing.T) {
	const transfers, minutes = 4, 12
	for _, c := range []struct {
		name          string
		start, totals bool
		share         float64
		words         string
	}{
		{"a start of its own", false, false, 1, ""},
		{"the start of the whole transfer", true, false, 1, ""},
		{"the start and the bytes of the whole transfer", true, true, 0, "has the bytes of all of it"},
	} {
		r := newRig(t)
		begun, all := r.clock.Now().UnixMilli(), [transfers]uint64{}
		for m := range minutes {
			r.at(float64(60*m) + 60.4) // the header has the full second only, so the start that flo works out moves a little
			end := begun + int64(m+1)*60_000 - 500
			body := r.flows(3, s01, 2) // short ones that count elsewhere
			for i := range transfers {
				bytes := uint64(600_000 + 100_000*((m+i)%4)) // now more, now less
				all[i] += bytes
				f := func(f *wire.Flow) {
					f.DstPort, f.Start, f.End, f.Bytes = uint16(9000+i), begun, end, bytes
					if !c.start && m > 0 {
						f.Start = end - 60_000
					}
					if c.totals {
						f.Bytes = all[i]
					}
					f.Packets = f.Bytes / 1000
				}
				body = append(body, r.flows(1, s01, 1, f)...)
			}
			r.v9(r01, template, wire.Set(256, body))
		}
		r.at(60*minutes + 62.5)
		r.lacks(c.name, c.words, 3, c.share)
		r.lacks(c.name, c.words, minutes-1, c.share)
		if c.totals {
			continue
		}
		_ = r.group.Close()
		got := r.perMinute()
		for m := range int64(minutes) {
			if want := 4 * 750_000.0; m > 0 && math.Abs(got[m]-want) > 0.02*want {
				t.Errorf("%s: minute %d has %.0f bytes, want %.0f", c.name, m, got[m], want)
			}
		}
		for _, f := range r.sink.Flows() {
			if f.DstPort >= 9000 && c.start && f.Start > begun+1000 {
				t.Errorf("%s: the start that the router sent was changed to %d", c.name, f.Start-begun)
			}
		}
	}
}

// The state of flod says when the router reports each minute, whatever start its records name.
func TestTheTimeoutOfARouterThatRepeatsTheStart(t *testing.T) {
	r := newRig(t)
	begun := r.clock.Now().UnixMilli()
	for m := range 15 {
		r.at(float64(60*m) + 60)
		end := r.clock.Now().UnixMilli()
		r.v9(r01, template, wire.Set(256, r.flows(1, s01, 1, func(f *wire.Flow) { f.DstPort, f.Start, f.End, f.Bytes = 9000, begun, end, uint64(1000+m%3) })))
	}
	r.at(16*60 + 2.5)
	last := model.RouterState{}
	for _, h := range r.sink.Health() {
		for _, s := range h.States {
			last = s
		}
	}
	if !last.Repeats || last.ActiveMs > 61_000 || len(r.details(r01)) > 0 {
		t.Errorf("the active timeout is %d ms: %q", last.ActiveMs, r.details(r01))
	}
}

// Transfers that run for 40 minutes already when flo hears of the router, and flod starts again in between. flo knows the router by then: so
// each record goes into its own minute, also the first one after the start, and nobody hears of a long active timeout.
func TestARouterThatRepeatsTheStartAfterARestartOfFlod(t *testing.T) {
	const transfers, minutes = 8, 16
	r := newRig(t)
	begun := r.clock.Now().Add(-40 * time.Minute).UnixMilli()
	r.up = 3_000_000
	for m := range minutes {
		if r.at(float64(60*m) + 60.4); m == 9 {
			r.restart()
		}
		end := r.clock.Now().UnixMilli() - 900
		var body []byte
		for i := range transfers {
			body = append(body, r.flows(1, s01, 1, func(f *wire.Flow) {
				f.DstPort, f.Start, f.End, f.Bytes, f.Packets = uint16(9000+i), begun, end, uint64(600_000+100_000*((m+i)%4)), 1000
			})...)
		}
		r.v9(r01, template, wire.Set(256, body))
	}
	r.at(60*minutes + 62.5)
	_ = r.group.Close()
	if words := r.details(r01); len(words) > 0 {
		t.Errorf("flo tells a person to change the router: %q", words)
	}
	last := model.RouterState{}
	for _, h := range r.sink.Health() {
		for _, s := range h.States {
			last = s
		}
	}
	if last.ActiveMs == 0 || last.ActiveMs > 62_000 {
		t.Errorf("the active timeout is %d ms", last.ActiveMs)
	}
	got := r.perMinute()
	for m := int64(1); m < minutes-1; m++ {
		if want := transfers * 750_000.0; math.Abs(got[m]-want) > 0.03*want {
			t.Errorf("minute %d has %.0f bytes, want %.0f", m, got[m], want)
		}
	}
}
