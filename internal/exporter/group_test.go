package exporter

import (
	"slices"
	"strings"
	"testing"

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
		return wire.V9(h, wire.Set(256, r.flows(10, s01, 1)))
	}
	r.packet(r01, packet(1))
	r.packet(r01, packet(1)) // a copy
	r.packet(r01, packet(5)) // 2, 3 and 4 are missing
	r.packet(r01, packet(3)) // late
	r.at(62.5)
	got := r.row(r01, 0)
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

// Loss of one record in a hundred million is not complete, although a number of 32 bits would round it to 1.
func TestAShareNearOneStaysBelowIt(t *testing.T) {
	s := share{}
	s.add([]model.RouterMinute{{Reporting: true, Records: 100_000_000, LostRecords: 1, Sampling: 1}})
	if c := s.row(coverageKey{}); c.Share >= 1 {
		t.Errorf("share %v", c.Share)
	}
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

func TestARouterWithTwoDomainsIsOneRouter(t *testing.T) {
	r := newRig(t)
	send := func(domain uint32, seq uint32) {
		h := r.head(r01)
		h.Domain, h.Sequence = domain, seq
		r.packet(r01, wire.V9(h, template, wire.Set(256, r.flows(10, s01, 1))))
	}
	r.at(10)
	send(1, 0)
	send(2, 7)
	for m := range 5 { // domain 2 goes silent, and the router does not
		r.at(float64(m*60 + 70))
		send(1, uint32(m+1))
	}
	send(1, 6) // one packet of domain 1 is missing in the minute that is open
	r.at(362.5)
	r.wantShare(s01, model.Out, 3, 1, 1, 1)
	if c, _ := r.share(s01, model.Out, 5); c.Expected != 1 || c.Share != 1 {
		t.Errorf("%+v", c)
	}
	if got := r.events(r01); len(got) != 0 {
		t.Errorf("events: %v", got)
	}
}
