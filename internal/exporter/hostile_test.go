package exporter

import (
	"math"
	"net/netip"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/decode/wire"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Times that no clock has must not stop flod: they count as wrong, and the record is stored.
func TestTimesThatNoClockHas(t *testing.T) {
	r := newRig(t)
	r.at(10)
	packet := func(start, end int64) []byte {
		f := wire.Flow{Src: netip.MustParseAddr("198.18.101.1"), Dst: netip.MustParseAddr("203.0.113.1"), NextHop: netip.MustParseAddr("192.0.2.99"), In: 1, Start: start, End: end}
		h := wire.Head{Time: uint32(r.clock.Now().Unix()), Sequence: r.seq[r01]}
		r.seq[r01]++
		return wire.IPFIX(h, wire.Set(2, wire.Template(256, wire.FlowIPFIX...)), wire.Set(256, f.Record(nil, 0)))
	}
	for _, x := range [][2]int64{{math.MinInt64, math.MaxInt64}, {math.MaxInt64, math.MinInt64}, {-1, start}, {0, 0}, {start, 1 << 60}} {
		r.packet(r01, packet(x[0], x[1]))
	}
	r.at(62.5)
	if got := r.row(r01, 0); got.BadTime != 5 || got.Records != 5 {
		t.Errorf("%+v", got)
	}
	_ = r.group.Close()
	for _, f := range r.sink.Flows() {
		if from, to := f.Span(); from > to || to != f.Received {
			t.Errorf("from %d to %d, and it came at %d", from, to, f.Received)
		}
	}
}

// FuzzRouter sends two packets to the worker of a router, and closes two minutes. Nothing may panic, and no minute may
// have a share above 1. PT-09.
func FuzzRouter(f *testing.F) {
	r := newRig(&testing.T{})
	r.clock.Set(time.UnixMilli(start + 10_000))
	h := wire.Head{Time: uint32(start/1000 + 10), Uptime: 110_000}
	f.Add(wire.V9(h, template), wire.V9(h, wire.Set(256, r.flows(2, s01, 1))))
	f.Add(wire.V9(h, wire.Set(256, r.flows(2, s01, 1))), wire.V9(h, template))
	f.Add(wire.V9(h, wire.Set(1, wire.OptionsV9(260, []wire.Field{{ID: 1, Length: 4}}, []wire.Field{{ID: 34, Length: 4}})), wire.Set(260, wire.U32(nil, 1, 100))), wire.IPFIX(h, wire.Set(300, make([]byte, 60))))
	f.Add(wire.IPFIX(h, wire.Set(2, wire.Template(256, wire.FlowIPFIX...))), wire.IPFIX(h, wire.Set(256, wire.Flow{Src: addresses[r01], Dst: addresses[r02], NextHop: addresses[r03], Start: -1, End: math.MaxInt64}.Record(nil, 0))))
	f.Fuzz(func(t *testing.T, a, b []byte) {
		w := r.group.newRouter(r01, start)
		at := start + 10_000
		w.read(&queued{data: a, at: at})
		w.read(&queued{data: b, at: at + 70_000, port: 1})
		for m := start / minute; m < start/minute+2; m++ {
			round := &round{plan: newPlan(network()), minute: m, begin: start / minute, window: []int64{start / minute, start/minute + 1}, rows: map[int64][]model.RouterRows{}, from: map[int64]map[uint32]bool{start / minute: {}, start/minute + 1: {}}}
			w.collect(round)
			for _, rows := range round.rows {
				for _, x := range rows {
					if c := model.RouterCoverage(x.Rows); c < 0 || c > 1 {
						t.Fatalf("coverage %v of %+v", c, x)
					}
				}
			}
		}
		if s := w.marshal(false); s.err != nil {
			t.Fatal(s.err)
		}
	})
}
