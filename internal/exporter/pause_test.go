package exporter

import (
	"math"
	"net/netip"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/capture"
	"github.com/robert-patrick-texas/flo/internal/decode/wire"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// A router sends nothing for a while, and begins its count again: so no number says that something is missing. The time between is a
// time in which it did not report, by the second, also when it is shorter than a silence, and when the router has another port since.
func TestAPauseThatEndsWithARestart(t *testing.T) {
	for _, c := range []struct {
		name     string
		from, to float64 // seconds
		port     uint16
		want     []float64 // the share of each minute
	}{
		{"across three minutes", 185, 350, 5000, []float64{1, 1, 1, 0.08, 0, 0.17, 1, 1}},
		{"inside one minute", 190, 220, 5000, []float64{1, 1, 1, 0.5, 1, 1, 1, 1}},
		{"with another port", 190, 215, 6000, []float64{1, 1, 1, 0.58, 1, 1, 1, 1}},
		{"a silence", 200, 460, 5000, []float64{1, 1, 1, 0.33, 0, 0, 0, 0.33}},
		{"a restart without a pause", 190, 191, 5000, []float64{1, 1, 1, 1, 1, 1, 1, 1}},
	} {
		r := newRig(t)
		port, boot := uint16(5000), int64(0)
		for s := 0; s < 8*60; s++ {
			r.at(float64(s))
			if float64(s) >= c.from && float64(s) < c.to {
				continue
			}
			if float64(s) == c.to {
				port, boot, r.seq[r01] = c.port, int64(s)*1000+99_000, 0
			}
			h := r.head(r01)
			h.Uptime -= uint32(boot)
			flows := r.flows(2, s01, 1, func(f *wire.Flow) { f.Start, f.End = f.Start+boot, f.End+boot })
			r.group.Receive(capture.Datagram{At: r.clock.Now(), From: netip.AddrPortFrom(addresses[r01], port), Data: wire.V9(h, template, wire.Set(256, flows))})
			r.seq[r01]++
		}
		r.at(8*60 + 2.5)
		for m, want := range c.want {
			if got, _ := r.share(s01, model.Out, int64(m)); math.Abs(float64(got.Share)-want) > 0.06 || (want < 1) != (got.Share < 1) {
				t.Errorf("%s: the share of minute %d is %v, want %v", c.name, m, got.Share, want)
			}
		}
	}
}
