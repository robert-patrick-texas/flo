package exporter

import (
	"encoding/binary"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/decode/wire"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// rates is option data with one rate for each interface: index, rate, index, rate.
func rates(x ...uint32) []byte {
	var rows []byte
	for i := 0; i < len(x); i += 2 {
		rows = append(wire.U32(rows, x[i], x[i+1]), 2)
	}
	return slices.Concat(wire.Set(1, wire.OptionsV9(300, []wire.Field{{ID: 2, Length: 4}}, []wire.Field{{ID: 34, Length: 4}, {ID: 35, Length: 1}})), wire.Set(300, rows))
}

// A router can sample on one interface only. The highest rate holds for the router, whatever came last.
func TestSamplingByInterface(t *testing.T) {
	r := newRig(t)
	for m := range 3 {
		r.at(float64(m*60 + 10))
		r.v9(r01, template, rates(1, 100, 2, 1), rates(1, 100), rates(2, 1), wire.Set(256, r.flows(10, s01, 1)))
	}
	r.at(182.5)
	for m := range int64(3) {
		if got := r.row(r01, m); got.Sampling != 100 {
			t.Errorf("%+v", got)
		}
		r.wantShare(s01, model.Out, m, 1, 1, 0.01)
	}
	if got := r.events(r01); !slices.Equal(got, []model.EventKind{model.EventSampled}) {
		t.Errorf("events: %v", got)
	}
}

// Of the rates in flow records the highest one holds, and it is reported once.
func TestSampledAndUnsampledRecords(t *testing.T) {
	r := newRig(t)
	r.at(10)
	r.v9(r01, wire.Set(0, wire.Template(256, append(slices.Clone(wire.FlowV9), wire.Field{ID: 34, Length: 4})...)))
	for i := range 100 {
		r.v9(r01, wire.Set(256, wire.U32(r.flows(1, s01, 1), uint32(100-99*(i%2)))))
	}
	r.at(62.5)
	h := r.sink.Health()[0]
	if got := r.events(r01); !slices.Equal(got, []model.EventKind{model.EventSampled}) || len(h.States) != 1 || h.States[0].Sampling != 100 {
		t.Errorf("events %v, states %+v", got, h.States)
	}
}

// Somebody turns sampling off, and the router says no more of it. A silence of the router is not the same.
func TestSamplingThatEnds(t *testing.T) {
	r := newRig(t)
	send := func(m int, sets ...[]byte) {
		r.at(float64(m*60 + 5))
		r.v9(r01, append(sets, template, wire.Set(256, r.flows(10, s01, 1)))...)
	}
	for m := range 30 {
		send(m, rates(1, 100))
	}
	r.restart()
	for m := 30 + 180; m < 30+180+45; m++ { // three hours later it still samples, and has not said it again
		send(m)
	}
	r.at((30+180+44)*60 + 62.5)
	if got := r.row(r01, 30+180+44); got.Sampling != 100 {
		t.Errorf("after a silence: %+v", got)
	}
	for m := 30 + 180 + 45; m < 30+180+75; m++ {
		send(m)
	}
	r.at((30+180+74)*60 + 62.5)
	if got := r.row(r01, 30+180+74); got.Sampling != 0 {
		t.Errorf("an hour after the last word of sampling: %+v", got)
	}
	r.wantShare(s01, model.Out, 30+180+74, 1, 1, 1)
}

// flo refuses a template with too many fields. Its data must not be read with the one before, also after a restart.
func TestARefusedTemplateStaysRefused(t *testing.T) {
	r := newRig(t)
	r.at(10)
	r.normal(r01, s01)
	if err := r.group.Save(); err != nil {
		t.Fatal(err)
	}
	fields := []wire.Field{{ID: 1, Length: 4}, {ID: 8, Length: 4}, {ID: 12, Length: 4}}
	for i := range 130 {
		fields = append(fields, wire.Field{ID: uint16(400 + i), Length: 1})
	}
	for range 2 {
		r.v9(r01, wire.Set(0, wire.Template(256, fields...)))
	}
	data := wire.Set(256, make([]byte, 142*4))
	r.v9(r01, data)
	r.restart()
	r.v9(r01, data)
	r.at(62.5)
	if got := r.row(r01, 0); got.Records != 10 || got.NoTemplate == 0 {
		t.Errorf("%+v", got)
	}
	if got := r.events(r01); !slices.Equal(got, []model.EventKind{model.EventTemplate}) {
		t.Errorf("events: %v", got)
	}
}

// After a restart of the router its old start time says nothing. Until the new one comes, the times are marked as bad.
func TestAnOldStartTimeIsForgotten(t *testing.T) {
	r := newRig(t)
	said := func(boot int64) []byte {
		return slices.Concat(wire.Set(3, wire.OptionsIPFIX(260, []wire.Field{{ID: 149, Length: 4}}, []wire.Field{{ID: 160, Length: 8}})),
			wire.Set(260, wire.U32(nil, 0, uint32(uint64(boot)>>32), uint32(boot))))
	}
	fields := wire.Set(2, wire.Template(256, wire.Field{ID: 8, Length: 4}, wire.Field{ID: 12, Length: 4}, wire.Field{ID: 1, Length: 4}, wire.Field{ID: 2, Length: 4}, wire.Field{ID: 10, Length: 4}, wire.Field{ID: 22, Length: 4}, wire.Field{ID: 21, Length: 4}))
	flow := wire.Set(256, wire.U32(nil, 0x0a006501, 0xcb007101, 500, 2, 1, 70_000, 95_000)) // from 30 to 5 s before second 400
	head := func(seq uint32) wire.Head {
		return wire.Head{Time: uint32(r.clock.Now().Unix()), Sequence: seq}
	}
	r.at(10)
	r.packet(r01, wire.IPFIX(head(5_000_000), said(start+10_000-36_000_000), fields))
	r.at(400) // it booted at second 300
	r.packet(r01, wire.IPFIX(head(0), fields, flow))
	r.packet(r01, wire.IPFIX(head(1), said(start+300_000), flow))
	r.at(422.5)
	if got := r.row(r01, 6); got.BadTime != 1 || got.Records != 2 {
		t.Errorf("%+v", got)
	}
	_ = r.group.Close()
	for i, want := range []int64{0, 5000} {
		f := r.sink.Flows()[i]
		if _, to := f.Span(); f.Received-to != want {
			t.Errorf("flow %d ended %d ms before it came, want %d", i, f.Received-to, want)
		}
	}
}

// A router with the wrong version of the format: flo says so, for one that is registered and for one that is not.
func TestVersion5(t *testing.T) {
	r := newRig(t)
	r.at(10)
	b := make([]byte, 24+48*10)
	binary.BigEndian.PutUint16(b, 5)
	r.packet(r01, b)
	r.group.Settle()
	if f := r.group.Faults(); len(f) != 1 || !strings.Contains(f[0], "r sends NetFlow version 5") {
		t.Errorf("faults: %q", f)
	}
	r.from(netip.MustParseAddr("198.51.100.9"), b)
	if f := r.group.Faults(); len(f) != 1 || !strings.Contains(f[0], "198.51.100.9 sends NetFlow version 5") {
		t.Errorf("faults: %q", f)
	}
	r.at(62.5)
	if h := r.sink.Health()[0]; len(h.States) != 0 || h.Collector.Unknown != 1 {
		t.Errorf("states %+v, unknown %d", h.States, h.Collector.Unknown)
	}
	if got := r.row(r01, 0); got.Broken == 0 {
		t.Errorf("%+v", got)
	}
}

func TestAFullWaitingList(t *testing.T) {
	r := newRig(t)
	for i := range 11 { // the limit is 10
		if f := r.group.Faults(); len(f) != 0 {
			t.Errorf("after %d senders: %q", i, f)
		}
		r.from(netip.AddrFrom4([4]byte{198, 51, 100, byte(i)}), wire.V9(r.head(r01), template))
	}
	if f := r.group.Faults(); len(f) != 1 || !strings.Contains(f[0], "collector.waiting_senders") {
		t.Errorf("faults: %q", f)
	}
}

// Small packets have a cost too: neither those that wait for a template nor those in the queue may take more memory.
func TestTheLimitsHoldForSmallPackets(t *testing.T) {
	r := newRig(t)
	r.at(10)
	for range 2 * maxWaiting / packetCost {
		r.v9(r01, wire.Raw(999, []byte{1}))
	}
	r.group.Settle()
	w := r.group.routers[r01]
	w.mu.Lock()
	n := len(w.waits)
	w.mu.Unlock()
	if n == 0 || n > maxWaiting/packetCost {
		t.Errorf("%d packets wait", n)
	}
	q := newQueue(10 * usualSize)
	for range 20 {
		q.put(&queued{data: make([]byte, 40)})
	}
	if list, _ := q.take(nil); len(list) != 10 {
		t.Errorf("%d packets are in the queue", len(list))
	}
}

func TestTimeoutsAfterARestart(t *testing.T) {
	r := newRig(t)
	last := func() (s model.RouterState) {
		for _, h := range r.sink.Health() {
			for _, x := range h.States {
				if x.Router == r01 {
					s = x
				}
			}
		}
		return s
	}
	for m := range 12 {
		r.at(float64(m*60 + 10))
		r.v9(r01, template, wire.Set(256, r.flows(20, s01, 1, func(f *wire.Flow) { f.Start = f.End - 60_000 })),
			wire.Set(256, r.flows(20, s01, 1, func(f *wire.Flow) { f.Start -= 15_000; f.End -= 14_000 })))
	}
	before := last()
	r.restart()
	r.at(12*60 + 5)
	if s := last(); before.ActiveMs != 60_000 || before.IdleMs != 15_000 || s.ActiveMs != before.ActiveMs || s.IdleMs != before.IdleMs {
		t.Errorf("before %d and %d, after %d and %d", before.ActiveMs, before.IdleMs, s.ActiveMs, s.IdleMs)
	}
}

// The export time has whole seconds, and some packets are late. The clock of the router did not change: after some packets each record has
// the same shift, right to some ms, and a clock near the limit is news once at most.
func TestAClockThatStandsStill(t *testing.T) {
	for behind, want := range map[int64][]model.EventKind{3900: nil, 5100: {model.EventClock}, 300_000: {model.EventClock}} {
		r := newRig(t)
		for i := range 300 {
			r.at(10 + float64(i)*0.373)
			h := r.head(r01)
			h.Time = uint32((r.clock.Now().UnixMilli() - behind) / 1000)
			if i%7 == 0 { // it is late
				h.Time = uint32((r.clock.Now().UnixMilli() - behind - 990) / 1000)
			}
			r.packet(r01, wire.V9(h, template, wire.Set(256, r.flows(1, s01, 1))))
			r.seq[r01]++
		}
		r.at(182.5)
		if got := r.events(r01); !slices.Equal(got, want) {
			t.Errorf("%d ms behind: events %v, want %v", behind, got, want)
		}
		_ = r.group.Close()
		flows := r.sink.Flows()
		if len(flows) != 300 {
			t.Fatalf("%d flows are stored", len(flows))
		}
		for _, f := range flows {
			if f.Clock < behind || f.Clock > behind+2000 || (f.ClockShift != 0) != (want != nil) || (f.ClockShift != 0 && f.ClockShift != f.Clock) {
				t.Fatalf("%d ms behind: the shift is %d and the clock %d", behind, f.ClockShift, f.Clock)
			}
		}
		for _, f := range flows[60:] {
			if f.Clock > behind+30 {
				t.Fatalf("%d ms behind: the clock is %d", behind, f.Clock)
			}
		}
	}
}
