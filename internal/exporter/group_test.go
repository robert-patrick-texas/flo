package exporter

import (
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/capture"
	"github.com/robert-patrick-texas/flo/internal/decode/wire"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func TestAGoodMinute(t *testing.T) {
	r := newRig(t)
	r.at(20)
	r.everybody()
	r.at(35)
	r.normal(r01, s01)
	r.at(62.5)
	want := model.RouterMinute{Time: start / 1000, Router: r01, Site: s01, Reporting: true, Packets: 2, Records: 20, Peak10s: 10}
	if got := r.row(r01, 0); got != want {
		t.Errorf(" got %+v\nwant %+v", got, want)
	}
	for _, site := range []uint32{s01, s02, s03, dc1} {
		r.wantShare(site, model.Out, 0, 1, 1, 1)
		r.wantShare(site, model.In, 0, 1, 1, 1)
	}
	if _, ok := r.share(s99, model.Out, 0); ok {
		t.Error("S99 sent nothing that any router saw, and has a row")
	}
	c := r.sink.Health()[0].Collector
	if c.Packets != 5 || c.Records != 50 || c.Peak10s != 40 || c.Settings != 1 || c.Time != start/1000 {
		t.Errorf("the collector: %+v", c)
	}
	_ = r.group.Close()
	if n := len(r.sink.Flows()); n != 50 {
		t.Errorf("%d flows are stored, want 50", n)
	}
	f := r.sink.Flows()[0]
	if f.Received == 0 || f.Router == 0 || f.ClockShift != 0 || f.End > f.Exported {
		t.Errorf("a stored flow: %+v", f)
	}
}

// A site without a router: each total must say that it lacks it (number 20 of contract/flows.md).
func TestASiteThatNothingCounts(t *testing.T) {
	r := newRig(t)
	r.at(20)
	r.everybody()
	r.at(80)
	r.everybody()
	r.v9(hub, wire.Set(256, r.flows(3, s99, 2)))
	r.at(122.5)
	r.wantShare(s99, model.Out, 1, 0, 0, 0)
	if _, ok := r.share(s99, model.Out, 0); ok {
		t.Error("a row for a minute in which nothing came from S99")
	}
	r.at(182.5)
	if _, ok := r.share(s99, model.Out, 2); ok {
		t.Error("a row for a minute after it")
	}
}

func TestLossCopiesAndLatePackets(t *testing.T) {
	r := newRig(t)
	r.at(10)
	r.everybody()
	head := r.head(r01)
	packet := func(seq uint32) []byte {
		h := head
		h.Sequence = seq
		return wire.V9(h, wire.Set(256, r.flows(10, s01, 1, func(f *wire.Flow) { f.DstPort = uint16(100 + seq) })))
	}
	r.packet(r01, packet(1))
	r.packet(r01, packet(1)) // a copy
	r.packet(r01, packet(5)) // 2, 3 and 4 are missing
	r.packet(r01, packet(3)) // late
	r.at(62.5)
	got := r.row(r01, 0)
	if f := r.group.Faults(); !slices.ContainsFunc(f, func(s string) bool { return strings.Contains(s, "come twice") }) {
		t.Errorf("nobody hears of the copy: %q", f)
	}
	if got.Packets != 4 || got.Records != 40 || got.Copies != 1 || got.Late != 1 || got.LostPackets != 2 || got.LostRecords != 20 {
		t.Errorf("%+v", got)
	}
	r.wantShare(s01, model.Out, 0, 1, 1, 40.0/60)
	r.wantShare(s02, model.Out, 0, 1, 1, 1)
	if len(r.events(r01)) != 0 {
		t.Errorf("events: %v", r.events(r01))
	}
	// A packet that comes after its minute was written still corrects it.
	r.packet(r01, packet(2))
	r.packet(r01, packet(4))
	r.at(122.5)
	if got := r.row(r01, 0); got.LostPackets != 0 || got.LostRecords != 0 {
		t.Errorf("after the late packets: %+v", got)
	}
	r.wantShare(s01, model.Out, 0, 1, 1, 1)
}

// The first 3 minutes of a silence are sent again as silent. A shorter pause is quiet, and not silent.
func TestSilence(t *testing.T) {
	r := newRig(t)
	for m := range 9 {
		r.at(float64(m*60 + 10))
		for router, site := range map[uint32]uint32{r02: s02, r03: s03, hub: dc1} {
			r.normal(router, site)
		}
		if m == 0 || m == 3 || m == 8 { // quiet for minutes 1 and 2, silent from 4 to 7
			r.normal(r01, s01)
		}
		if m == 6 { // at 6:10 the minutes 4 and 5 are over: still only quiet
			r.wantShare(s01, model.Out, 4, 1, 1, 1)
			r.wantShare(s01, model.Out, 5, 1, 1, 1)
		}
		if m == 7 {
			r.wantShare(s01, model.Out, 4, 1, 0, 0)
			r.wantShare(s01, model.Out, 6, 1, 0, 0)
		}
	}
	for m := 9; m < 24; m++ {
		r.at(float64(m*60 + 10))
		r.everybody()
	}
	for m, reports := range []bool{true, true, true, true, false, false, false, false, true, true, true} {
		if got := r.row(r01, int64(m)); got.Reporting != reports {
			t.Errorf("minute %d: reporting %v, want %v", m, got.Reporting, reports)
		}
	}
	if got := r.events(r01); !slices.Equal(got, []model.EventKind{model.EventSilent, model.EventBack}) {
		t.Errorf("events: %v", got)
	}
	if got := r.events(r02); len(got) != 0 {
		t.Errorf("events of a router that is well: %v", got)
	}
	for _, h := range r.sink.Health() {
		for _, e := range h.Events { // each reader writes the time in the zone of flo, so the text has none
			if e.Kind == model.EventSilent && (e.Time != start/1000+4*60 || strings.ContainsAny(e.Detail, "0123456789")) {
				t.Errorf("%+v", e)
			}
		}
	}
}

func TestARouterThatNeverSent(t *testing.T) {
	r := newRig(t)
	r.at(10)
	r.normal(hub, dc1)
	r.at(62.5)
	if got := r.row(r03, 0); got.Reporting || got.Site != s03 {
		t.Errorf("%+v", got)
	}
	r.wantShare(s03, model.Out, 0, 1, 0, 0)
	r.wantShare(s03, model.In, 0, 1, 1, 1)
	if len(r.events(r03)) != 0 {
		t.Errorf("events: %v", r.events(r03))
	}
}

// What is missing after a long silence belongs to the silence: the first minute after it is whole.
func TestLossOverASilence(t *testing.T) {
	r := newRig(t)
	r.at(30)
	r.everybody()
	r.seq[r01] += 100
	r.at(300)
	r.normal(r01, s01)
	r.at(362.5)
	sum := uint64(0)
	for m := range int64(6) {
		sum += r.row(r01, m).LostPackets
	}
	if last := r.row(r01, 5); sum != 100 || last.LostPackets != 0 || last.Records != 10 {
		t.Errorf("lost %d in all, and the minute after the silence says %+v", sum, last)
	}
	r.wantShare(s01, model.Out, 5, 1, 1, 1)
}

// A line card goes silent and comes back, and the router sends all the time: what the card counts is missing, and flo says so.
// Domain 3 only sends templates, and nothing is missing without it.
func TestARouterWithTwoDomainsIsOneRouter(t *testing.T) {
	r := newRig(t)
	seq := map[uint32]uint32{}
	send := func(domain uint32, sets ...[]byte) {
		h := r.head(r01)
		h.Domain, h.Sequence = domain, seq[domain]
		seq[domain]++
		r.packet(r01, wire.V9(h, append([][]byte{template}, sets...)...))
	}
	flows := func(in uint32) []byte { return wire.Set(256, r.flows(10, s01, in)) }
	for m := range 20 {
		r.at(float64(m*60 + 10))
		if send(1, flows(1)); m < 2 || m > 8 {
			send(2, flows(2))
		}
		if m == 0 {
			send(3)
		}
	}
	r.at(20*60 + 2.5)
	for m, share := range map[int64]float32{1: 1, 2: 2.0 / 3, 8: 2.0 / 3, 9: 1, 19: 1} {
		r.wantShare(s01, model.Out, m, 1, 1, share)
	}
	if got := r.events(r01); !slices.Equal(got, []model.EventKind{model.EventSilent, model.EventBack}) {
		t.Errorf("events: %v", got)
	}
}

// Without the input interface, or without the bytes, a flow is stored and counts nowhere: the total must not look complete.
func TestRecordsThatCannotCount(t *testing.T) {
	for _, field := range []uint16{10, 1} {
		r := newRig(t)
		fields := slices.Clone(wire.FlowV9)
		at := slices.IndexFunc(fields, func(f wire.Field) bool { return f.ID == field })
		fields[at].ID = 252 // flo knows it, and does not count by it
		r.at(20)
		r.v9(r01, wire.Set(0, wire.Template(256, fields...)), wire.Set(256, r.flows(10, s01, 1)))
		r.at(62.5)
		if got := r.row(r01, 0); got.Records != 0 || got.Broken != 10 {
			t.Errorf("without field %d: %+v", field, got)
		}
		r.wantShare(s01, model.Out, 0, 1, 1, 0)
		_ = r.group.Close()
		if n := len(r.sink.Flows()); n != 10 {
			t.Errorf("without field %d: %d of 10 flows are stored", field, n)
		}
	}
}

// Two exporters of a router lead to flo, with another domain or only with another port. Each flow counts once, and nothing is
// missing when one of them ends.
func TestTwoExportersThatSendTheSame(t *testing.T) {
	for _, domain := range []uint32{0, 7} {
		r := newRig(t)
		for m := range 6 {
			r.at(float64(m*60 + 10))
			flows := wire.Set(256, r.flows(10, s01, 1))
			second := r.head(r01)
			second.Domain, second.Sequence, second.Uptime = domain, second.Sequence+5000, second.Uptime+400
			r.v9(r01, template, flows)
			if m < 2 {
				r.group.Receive(capture.Datagram{At: r.clock.Now(), From: netip.AddrPortFrom(addresses[r01], 6000), Data: wire.V9(second, template, flows)})
			}
		}
		r.at(6*60 + 2.5)
		_ = r.group.Close()
		if n := len(r.sink.Flows()); n != 60 {
			t.Errorf("domain %d: %d flows are stored, and the router metered 60", domain, n)
		}
		for m := range int64(6) {
			r.wantShare(s01, model.Out, m, 1, 1, 1)
		}
		if f := r.group.Faults(); len(f) != 1 || !strings.Contains(f[0], "two exporters") {
			t.Errorf("domain %d: the faults are %q", domain, f)
		}
		if got := r.events(r01); !slices.Equal(got, []model.EventKind{model.EventTwice}) {
			t.Errorf("domain %d: events %v", domain, got)
		}
	}
}
