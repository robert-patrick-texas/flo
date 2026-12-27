package exporter

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/decode/wire"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// A router that was silent when flod stopped is silent until a packet comes, however long the stop was and however often flod
// started. No minute goes out as one in which it was there, not even for a moment.
func TestARestartKeepsASilence(t *testing.T) {
	for name, stops := range map[string][][2]float64{ // the seconds of each stop and start
		"inside a minute":  {{605, 625}},
		"over a minute":    {{650, 665}},
		"for two hours":    {{605, 7805}},
		"twice":            {{605, 7805}, {7870, 7930}},
		"twice, both long": {{605, 7805}, {7870, 9005}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.at(10)
			r.normal(r01, s01)
			tick := func(from, to float64) {
				for m := math.Ceil(from / 60); m*60+2.5 < to; m++ {
					r.at(m*60 + 2.5)
				}
				r.at(to)
			}
			from := 0.0
			for _, s := range stops {
				tick(from, s[0])
				_ = r.group.Close()
				r.clock.Set(time.UnixMilli(start + int64(s[1]*1000)))
				r.open()
				from = s[1]
			}
			tick(from, from+300)
			if got := r.events(r01); !slices.Equal(got, []model.EventKind{model.EventSilent}) {
				t.Errorf("events: %v", got)
			}
			back := int64(from+300) / 60
			r.normal(r01, s01)
			tick(from+300, from+500)
			for _, h := range r.sink.Health() {
				for _, x := range h.Routers {
					if m := (x.Time - start/1000) / 60; x.Router == r01 && m > 3 && x.Reporting != (m >= back) {
						t.Errorf("minute %d: %+v", m, x)
					}
				}
			}
			if got := r.events(r01); !slices.Equal(got, []model.EventKind{model.EventSilent, model.EventBack}) {
				t.Errorf("events after a packet: %v", got)
			}
		})
	}
}

// A router that was quiet when flod stopped, and not silent yet. After a short stop its quiet minutes count together. After a
// long one nobody knows what it sent in between.
func TestARestartOfAQuietRouter(t *testing.T) {
	for again, reports := range map[float64]bool{185: false, 1805: true} {
		r := newRig(t)
		r.at(10)
		r.normal(r01, s01)
		r.at(62.5)
		r.at(130)
		_ = r.group.Close()
		r.clock.Set(time.UnixMilli(start + int64(again*1000)))
		r.open()
		r.at(again + 57.5)
		for _, m := range []int64{1, 2, int64(again) / 60} {
			if got := r.row(r01, m); got.Reporting != reports {
				t.Errorf("start after %v seconds, minute %d: %+v", again, m, got)
			}
		}
	}
}

// A router that meters both ways, on a LAN where nobody works for a while: quiet, and not unmetered.
func TestAQuietInterfaceIsMetered(t *testing.T) {
	r := newRig(t)
	for m := range 40 {
		r.at(float64(m*60 + 10))
		if r.v9(r01, template); m != 1 && m != 25 {
			continue
		}
		r.v9(r01, wire.Set(256, r.flows(1, s01, 1)))
		r.at(float64(m*60 + 12))
		r.v9(r01, wire.Set(256, r.flows(1, s01, 1, func(f *wire.Flow) { f.Direction = 1 })))
	}
	r.at(40*60 + 2.5)
	for m := range int64(40) {
		r.wantShare(s01, model.Out, m, 1, 1, 1)
	}
}
