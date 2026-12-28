package exporter

import (
	"net/netip"
	"runtime"
	"slices"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/capture"
	"github.com/robert-patrick-texas/flo/internal/decode"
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

// A router with several chips counts a flow on each of them. Two packets of one ms, such as two questions of one host for a name, then make two
// records that look the same. Both count, and nobody hears that the router sends twice. A monitor that was left does send twice: then each
// record counts once, also those of a moment.
func TestTwoChipsAreNoSecondMonitor(t *testing.T) {
	for _, monitor := range []bool{false, true} {
		r := newRig(t)
		moment := func(f *wire.Flow) { f.Start = f.End; f.Bytes, f.Packets = 60, 1 }
		sent := 0
		for m := range 20 {
			r.at(float64(60*m) + 20)
			usual, short := r.flows(20, s01, 1), r.flows(5, s01, 1, moment)
			r.v9(r01, template, wire.Set(256, usual), wire.Set(256, short))
			if m < 10 { // flo has to see some flows first
				sent += 25
				continue
			}
			if r.at(float64(60*m) + 22); monitor {
				r.v9(r01, wire.Set(256, usual))
				sent -= 5
			}
			r.v9(r01, wire.Set(256, short))
			sent += 30
		}
		r.at(20*60 + 2.5)
		if got := slices.Contains(r.events(r01), model.EventTwice); got != monitor {
			t.Errorf("a second monitor: %v, and flo names one: %v", monitor, got)
		}
		_ = r.group.Close()
		if n := len(r.sink.Flows()); n != sent {
			t.Errorf("a second monitor: %v: %d flows are stored, and the router metered %d", monitor, n, sent)
		}
	}
}

// What it costs to know each record for 15 to 30 seconds, and the last one of each long flow. One router with 30,000 records a second, half of
// them of long flows, for three minutes with -benchtime 5400000x: as Cisco sends them, and with the start of the whole flow in each. On a server
// of 2024 that is 0.27 and 0.34 microseconds a record, and 35 and 99 MB.
func BenchmarkRecord(b *testing.B) {
	for name, repeats := range map[string]bool{"usual": false, "repeats the start": true} {
		b.Run(name, func(b *testing.B) {
			const second, long = 30_000, 15_000 * 60
			r := &Router{copies: newCopies(), long: longFlows{flows: map[uint64]longRecord{}, most: mostLong}, domains: map[uint32]*domain{}}
			d, c := newDomain(1, decode.IPFIX, start), new(counts)
			var before, after runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&before)
			for n := 0; b.Loop(); n++ {
				at := start + int64(n)*1000/second
				rec := model.Record{Src: netip.MustParseAddr("198.18.1.1"), Dst: netip.MustParseAddr("2001:db8::1"), Protocol: 6, InIf: 1, OutIf: 2,
					SrcPort: uint16(n), DstPort: uint16(n >> 16), Bytes: 1000 + uint64(n%7), Packets: 2, Start: at - 1000, End: at}
				if n%2 == 0 {
					flow := n / 2 % long
					if rec.SrcPort, rec.DstPort, rec.Start = uint16(flow), uint16(flow>>16), at-60_000; repeats {
						rec.Start = start - 600_000 + int64(flow)*1000/15_000
					}
				}
				note := decode.Note{Start: uint64(rec.Start)}
				flow := r.flow(&rec, note.Start)
				if r.twice(d, c, &rec, flow, 5000, at) {
					b.Fatal("a record comes twice")
				}
				d.times.see(&rec, r.goesOn(d, c, &rec, &note, flow, at))
			}
			b.StopTimer()
			runtime.GC()
			runtime.ReadMemStats(&after)
			b.ReportMetric(float64(after.HeapAlloc-min(before.HeapAlloc, after.HeapAlloc))/1e6, "MB")
			b.ReportMetric(float64(len(r.long.flows)), "flows")
			runtime.KeepAlive(r)
		})
	}
}
