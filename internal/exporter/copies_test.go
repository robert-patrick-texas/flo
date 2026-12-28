package exporter

import (
	"net/netip"
	"runtime"
	"slices"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/capture"
	"github.com/robert-patrick-texas/flo/internal/decode/wire"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// sender is an exporter of a router, with numbers of its own.
type sender struct {
	domain, sequence uint32
	port             uint16
}

func (r *rig) send(s *sender, sets ...[]byte) {
	h := r.head(r01)
	h.Domain, h.Sequence = s.domain, s.sequence
	s.sequence++
	r.group.Receive(capture.Datagram{At: r.clock.Now(), From: netip.AddrPortFrom(addresses[r01], s.port), Data: wire.V9(h, sets...)})
}

// An old monitor was left on the interface: the same exporter sends each flow twice, the second time some seconds later.
func TestTwoMonitorsThatSendTheSame(t *testing.T) {
	r := newRig(t)
	for m := range 3 {
		r.at(float64(60*m) + 10.7)
		flows := r.flows(10, s01, 1)
		r.v9(r01, template, wire.Set(256, flows))
		r.at(float64(60*m) + 14.2)
		r.v9(r01, template, wire.Set(256, flows))
		r.at(float64(60*m) + 40)
		r.v9(r01, wire.Set(256, r.flows(10, s01, 1))) // other flows with the same amounts
	}
	r.at(3*60 + 2.5)
	r.wantShare(s01, model.Out, 1, 1, 1, 1)
	if got := r.events(r01); !slices.Equal(got, []model.EventKind{model.EventTwice}) {
		t.Errorf("events %v", got)
	}
	_ = r.group.Close()
	if n := r.stored(); n != 60 {
		t.Errorf("%d flows are stored, and the router metered 60", n)
	}
}

// A router empties its cache to one exporter, and then to the other: thousands of records lie between a record and its double.
func TestTwoExportersOneAfterTheOther(t *testing.T) {
	const packets = 240
	r := newRig(t)
	one, two := &sender{0, 100, 5000}, &sender{0, 9000, 6000}
	r.at(20)
	var bodies [][]byte
	for range packets {
		bodies = append(bodies, r.flows(25, s01, 1))
	}
	for _, s := range []*sender{one, two} {
		for _, b := range bodies {
			r.send(s, template, wire.Set(256, b))
		}
		r.at(35)
	}
	r.at(62.5)
	r.wantShare(s01, model.Out, 0, 1, 1, 1)
	_ = r.group.Close()
	if n := r.stored(); n != 25*packets {
		t.Errorf("%d flows are stored, and the router metered %d", n, 25*packets)
	}
}

// Someone removes the second exporter, as flo says. A line card that goes silent an hour later is missing, as before.
func TestASilenceAfterTwoExporters(t *testing.T) {
	for _, domain := range []uint32{0, 10} { // of the second exporter: that of the first, or its own
		r := newRig(t)
		first := []*sender{{1, 100, 5000}, {2, 100, 5000}}
		second := []*sender{{1 + domain, 9000, 6000}, {2 + domain, 9000, 6000}}
		for m := range 75 {
			r.at(float64(60*m) + 20)
			for i := range first {
				if i == 1 && m >= 65 {
					continue
				}
				flows := wire.Set(256, r.flows(10, s01, 1))
				if r.send(first[i], template, flows); m < 5 {
					r.send(second[i], template, flows)
				}
			}
		}
		r.at(75*60 + 2.5)
		for m, want := range map[int64]float32{3: 1, 20: 1, 60: 1} {
			if got, _ := r.share(s01, model.Out, m); got.Share != want {
				t.Errorf("domain %d more: the share of minute %d is %v, want %v", domain, m, got.Share, want)
			}
		}
		if got, _ := r.share(s01, model.Out, 70); got.Share >= 1 {
			t.Errorf("domain %d more: a line card is silent, and the share is %v", domain, got.Share)
		}
		if got := r.events(r01); !slices.Contains(got, model.EventSilent) {
			t.Errorf("domain %d more: events %v", domain, got)
		}
	}
}

// What it costs to know each record for 15 to 30 seconds, for a router with 100,000 records a second and for one with 1,000.
func BenchmarkKnownRecords(b *testing.B) {
	for name, second := range map[string]int{"100000 a second": 100_000, "1000 a second": 1000} {
		b.Run(name, func(b *testing.B) {
			c := newCopies()
			rec := model.Record{Src: netip.MustParseAddr("198.18.1.1"), Dst: netip.MustParseAddr("2001:db8::1"), Bytes: 1000, Packets: 2, Start: start, End: start + 1000}
			var before, after runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&before)
			n := 0
			for b.Loop() {
				n++
				rec.SrcPort, rec.DstPort = uint16(n), uint16(n>>16)
				c.record(&rec, 0, 5000, start-1000, start+int64(n*1000/second))
			}
			b.StopTimer()
			runtime.GC()
			runtime.ReadMemStats(&after)
			b.ReportMetric(float64(after.HeapAlloc-min(before.HeapAlloc, after.HeapAlloc))/1e6, "MB")
			runtime.KeepAlive(c)
		})
	}
}
