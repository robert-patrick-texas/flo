package exporter

import (
	"bytes"
	"context"
	"log/slog"
	"math"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/decode/wire"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
)

// Data that comes before its template waits, and its minute does not look whole until it can be read.
func TestDataBeforeItsTemplate(t *testing.T) {
	r := newRig(t)
	r.at(50)
	r.normal(hub, dc1)
	r.v9(r01, wire.Set(256, r.flows(10, s01, 1)))
	r.at(62.5)
	if got := r.row(r01, 0); got.NoTemplate == 0 || got.Records != 0 {
		t.Errorf("while it waits: %+v", got)
	}
	if c, _ := r.share(s01, model.Out, 0); c.Share != 0 {
		t.Errorf("while it waits: %+v", c)
	}
	r.at(100)
	r.v9(r01, template)
	r.at(122.5)
	if got := r.row(r01, 0); got.NoTemplate != 0 || got.Records != 10 {
		t.Errorf("read later: %+v", got)
	}
	r.wantShare(s01, model.Out, 0, 1, 1, 1)
}

func TestDataWhoseTemplateNeverComes(t *testing.T) {
	r := newRig(t)
	r.at(10)
	body := r.flows(10, s01, 1)
	r.v9(r01, wire.Set(256, body))
	r.at(182.5) // more than 90 seconds later
	r.v9(r01, template)
	r.at(242.5)
	if got := r.row(r01, 0); got.Records != 0 || got.NoTemplate != uint64(math.Round(float64(len(body))/60)) {
		t.Errorf("%+v", got)
	}
	// What waits has a limit.
	for range 200 {
		r.v9(r02, wire.Set(300, make([]byte, 40_000)))
	}
	r.at(302.5)
	w := r.group.routers[r02]
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.waitBytes > maxWaiting || len(w.waits) == 0 || r.row(r02, 4).NoTemplate < 200*600 {
		t.Errorf("%d bytes wait in %d packets, and %d records count as dropped", w.waitBytes, len(w.waits), r.row(r02, 4).NoTemplate)
	}
}

// In IPFIX the next packet says how many records wait. Nothing of it counts as lost too.
func TestIPFIXKnowsHowManyRecordsWait(t *testing.T) {
	r := newRig(t)
	r.at(20)
	now := r.clock.Now().UnixMilli()
	f := wire.Flow{Src: netip.MustParseAddr("198.18.101.1"), Dst: netip.MustParseAddr("203.0.113.1"), NextHop: netip.MustParseAddr("192.0.2.99"), Start: now - 5000, End: now, In: 1}
	var body []byte
	for i := range uint16(7) {
		f.SrcPort = i
		body = f.Record(body, 0)
	}
	head := wire.Head{Time: uint32(now / 1000), Sequence: 1000}
	r.packet(r01, wire.IPFIX(head, wire.Set(256, body)))
	head.Sequence = 1007
	r.packet(r01, wire.IPFIX(head, wire.Set(300, make([]byte, 90))))
	r.at(62.5)
	if got := r.row(r01, 0); got.LostRecords != 0 || got.NoTemplate != 7+2 {
		t.Errorf("%+v", got)
	}
	r.packet(r01, wire.IPFIX(head, wire.Set(2, wire.Template(256, wire.FlowIPFIX...))))
	r.at(122.5)
	if got := r.row(r01, 0); got.LostRecords != 0 || got.NoTemplate != 2 || got.Records != 7 {
		t.Errorf("with the template: %+v", got)
	}
}

func TestInterfacesWithoutARole(t *testing.T) {
	r := newRig(t)
	r.at(10)
	r.v9(r01, template, wire.Set(256, r.flows(6, s01, 1)), wire.Set(256, r.flows(2, s01, 3)), wire.Set(256, r.flows(1, s01, 77)), wire.Set(256, r.flows(1, s01, 0)))
	r.at(62.5)
	if got := r.row(r01, 0); got.NotSet != 3 || got.Records != 10 {
		t.Errorf("%+v", got)
	}
	if c, _ := r.share(s01, model.Out, 0); c.Share != 0.7 {
		t.Errorf("%+v", c)
	}
	// Interface 77 is unknown, interface 3 has no role yet, and 0 is the router itself.
	if got := r.events(r01); !slices.Equal(got, []model.EventKind{model.EventNewIndex}) {
		t.Errorf("events: %v", got)
	}
}

func TestLeavingTraffic(t *testing.T) {
	leaving := func(f *wire.Flow) { f.Direction = 1 }
	r := newRig(t)
	for m := range 13 {
		r.at(float64(m*60 + 10))
		r.v9(r01, template, wire.Set(256, r.flows(5, s01, 1, leaving)))                                    // it meters only what leaves
		r.v9(r02, template, wire.Set(256, r.flows(5, s02, 1, leaving)), wire.Set(256, r.flows(5, s02, 1))) // both ways
		r.v9(r03, template, wire.Set(256, r.flows(5, s03, 2, leaving)), wire.Set(256, r.flows(5, s03, 1))) // only what came from the WAN leaves
	}
	r.at(13*60 + 2.5)
	if got := r.row(r01, 12); !got.Unmetered || got.Extra != 5 || got.Records != 5 {
		t.Errorf("only leaving: %+v", got)
	}
	r.wantShare(s01, model.Out, 12, 1, 1, 0)
	r.wantShare(s01, model.Out, 5, 1, 1, 0) // corrected, once it was sure
	for router, site := range map[uint32]uint32{r02: s02, r03: s03} {
		if got := r.row(router, 12); got.Unmetered || got.Extra != 5 || got.Records != 10 {
			t.Errorf("router %d: %+v", router, got)
		}
		r.wantShare(site, model.Out, 12, 1, 1, 1)
	}
	if got := r.events(r01); !slices.Equal(got, []model.EventKind{model.EventEgress}) {
		t.Errorf("events: %v", got)
	}
}

func TestSampling(t *testing.T) {
	r := newRig(t)
	r.at(10)
	r.normal(r01, s01)
	r.at(70)
	r.v9(r01, wire.Set(1, wire.OptionsV9(260, []wire.Field{{ID: 1, Length: 4}}, []wire.Field{{ID: 48, Length: 1}, {ID: 34, Length: 4}})), wire.Set(260, append(wire.U32(nil, 1), 1, 0, 0, 0, 100)))
	r.at(122.5)
	for m := range int64(2) {
		if got := r.row(r01, m); got.Sampling != 100 {
			t.Errorf("minute %d: %+v", m, got)
		}
		r.wantShare(s01, model.Out, m, 1, 1, 0.01)
	}
	if got := r.events(r01); !slices.Equal(got, []model.EventKind{model.EventSampled}) {
		t.Errorf("events: %v", got)
	}
}

func TestClocks(t *testing.T) {
	r := newRig(t)
	send := func(router uint32, behind int64) {
		now := r.clock.Now().UnixMilli() - behind*1000
		f := wire.Flow{Src: netip.MustParseAddr("198.18.101.1"), Dst: netip.MustParseAddr("203.0.113.1"), NextHop: netip.MustParseAddr("192.0.2.99"), Start: now - 5000, End: now - 1000, In: 1, SrcPort: uint16(r.seq[router])}
		r.packet(router, wire.IPFIX(wire.Head{Time: uint32(now / 1000), Sequence: r.seq[router]}, wire.Set(2, wire.Template(256, wire.FlowIPFIX...)), wire.Set(256, f.Record(nil, 0))))
		r.seq[router]++
	}
	r.at(10)
	send(r01, 7200) // behind
	send(r02, -900) // ahead
	send(r03, 4)    // near enough
	for range 5 {   // one late packet does not move the clock
		send(hub, 0)
	}
	send(hub, 300)
	r.at(41) // a person hears of a clock that stays wrong
	send(r01, 7200)
	send(r02, -900)
	r.at(62.5)
	for router, ms := range map[uint32]int64{r01: 7_200_000, r02: -900_000, r03: 4000, hub: 0} {
		if got := r.row(router, 0); got.ClockMs != ms || got.BadTime != 0 {
			t.Errorf("router %d: %+v, want %d ms", router, got, ms)
		}
	}
	_ = r.group.Close()
	for _, f := range r.sink.Flows() {
		shift := map[uint32]int64{r01: 7_200_000, r02: -900_000}[f.Router]
		if f.ClockShift != shift {
			t.Errorf("a flow of router %d is moved by %d ms, want %d", f.Router, f.ClockShift, shift)
		}
	}
	for router, want := range map[uint32][]model.EventKind{r01: {model.EventClock}, r02: {model.EventClock}, r03: nil, hub: nil} {
		if got := r.events(router); !slices.Equal(got, want) {
			t.Errorf("router %d: events %v, want %v", router, got, want)
		}
	}
}

// TestAServerThatStoodStill: the packets that waited come at once, and all of them look late. No router has a wrong clock.
func TestAServerThatStoodStill(t *testing.T) {
	r := newRig(t)
	for second := range 100 {
		if r.at(float64(second)); second > 40 && second < 52 {
			continue // it stands still
		}
		h, late := r.head(r01), 0
		if second == 52 {
			late = 11
		}
		for ; late >= 0; late-- {
			h.Time, h.Uptime, h.Sequence = uint32(r.clock.Now().Unix())-uint32(late), uint32(100_000+1000*(second-late)), r.seq[r01]
			r.packet(r01, wire.V9(h, template, wire.Set(256, r.flows(2, s01, 1))))
			r.seq[r01]++
		}
	}
	r.at(182.5)
	_ = r.group.Close()
	for _, h := range r.sink.Health() {
		for _, e := range h.Events {
			if t.Logf("a person reads: %s", e.Detail); strings.Contains(e.Detail, "set NTP") {
				t.Error("and the clock is right")
			}
		}
	}
}

func TestAFullSpool(t *testing.T) {
	r := newRig(t)
	var log bytes.Buffer
	r.group.Log = slog.New(slog.NewTextHandler(&log, nil))
	r.sink.Limit = 5
	r.at(10)
	r.normal(r01, s01)
	if err := r.group.Save(); err != nil { // the batch goes to the spool now
		t.Fatal(err)
	}
	// The spool itself says it to a person, and stops when it takes flows again.
	if f := r.group.Faults(); len(f) != 0 || !strings.Contains(log.String(), "flows are given up: "+model.ErrSpoolFull.Error()) {
		t.Errorf("the faults are %q, and the log has %q", f, log.String())
	}
	r.at(62.5)
	if got := r.row(r01, 0); got.NotStored != 10 || got.Records != 10 {
		t.Errorf("%+v", got)
	}
	r.wantShare(s01, model.Out, 0, 1, 1, 0)
	if c := r.sink.Health()[0].Collector; c.NotStored != 10 {
		t.Errorf("the collector: %+v", c)
	}
}

func TestAPacketThatIsNoFlowPacket(t *testing.T) {
	r := newRig(t)
	r.at(10)
	r.normal(r01, s01)
	r.packet(r01, []byte("\x00\x05 NetFlow of an older version, which flo does not read"))
	r.at(62.5)
	if got := r.row(r01, 0); got.Broken != 1 || got.Records != 10 {
		t.Errorf("%+v", got)
	}
}

func TestWhatARouterSaysOfItself(t *testing.T) {
	r := newRig(t)
	names := []wire.Field{{ID: 82, Length: 8}, {ID: 83, Length: 8}}
	table := wire.Set(1, wire.OptionsV9(260, []wire.Field{{ID: 2, Length: 4}}, names))
	row := wire.Set(260, bytes.Join([][]byte{wire.U32(nil, 5), wire.Text("Te0/0/0", 8), wire.Text("WAN", 8)}, nil))
	special := append(wire.FlowV9[:len(wire.FlowV9):len(wire.FlowV9)], wire.Field{ID: 40000, Length: 2})
	for m := range 7 {
		r.at(float64(m*60 + 30))
		body := r.flows(1, s01, 1, func(f *wire.Flow) { f.Start, f.End = f.End-60_000, f.End+1000-15_000 })
		r.v9(r01, template, table, row, wire.Set(256, append(body, r.flows(9, s01, 1, func(f *wire.Flow) { f.End -= 14_000; f.Start = f.End - 60_000 })...)), wire.Set(0, wire.Template(257, special...)))
	}
	r.at(7*60 + 2.5)
	var states []model.RouterState
	var interfaces []model.RouterInterface
	for _, h := range r.sink.Health() {
		states, interfaces = append(states, h.States...), append(interfaces, h.Interfaces...)
	}
	if len(states) < 2 || len(states) > 4 {
		t.Fatalf("%d states in 7 minutes", len(states))
	}
	s := states[len(states)-1]
	if s.ActiveMs != 60_000 || s.IdleMs != 15_000 || s.TemplateS != 60 || s.Format != "netflow-v9" || len(s.Templates) != 3 || s.Egress ||
		!slices.Equal(s.Options, []string{"interfaces"}) || len(s.Unknown) != 1 || s.Unknown[0].Number != 40000 || len(s.Missing) != 0 {
		t.Errorf("%+v", s)
	}
	if len(interfaces) != 1 || interfaces[0].Name != "Te0/0/0" || interfaces[0].Index != 5 || interfaces[0].Description != "WAN" {
		t.Errorf("%+v", interfaces)
	}
	r.v9(r01, wire.Set(0, wire.Template(256, wire.FlowV9[:len(wire.FlowV9)-1]...)))
	r.at(8*60 + 2.5)
	last := r.sink.Health()[len(r.sink.Health())-1]
	if len(last.Events) != 1 || last.Events[0].Kind != model.EventTemplate || last.Events[0].Detail != "Template 256 changed. Gone: LAST_SWITCHED." || len(last.States) != 1 {
		t.Errorf("events %+v, %d states", last.Events, len(last.States))
	}
}

// A router may say in one domain that it samples, and send its flows in another one.
func TestSamplingInAnotherDomain(t *testing.T) {
	r := newRig(t)
	r.at(10)
	r.normal(r01, s01)
	h := r.head(r01)
	h.Domain = 9
	r.packet(r01, wire.V9(h, wire.Set(1, wire.OptionsV9(260, []wire.Field{{ID: 1, Length: 4}}, []wire.Field{{ID: 34, Length: 4}})), wire.Set(260, wire.U32(nil, 1, 100))))
	r.at(62.5)
	if c, _ := r.share(s01, model.Out, 0); c.Share != 0.01 {
		t.Errorf("%+v", c)
	}
}

// Each saved change makes new settings. An unknown interface is news once, and not each time.
func TestAnUnknownInterfaceIsReportedOnce(t *testing.T) {
	r := newRig(t)
	for version := range uint32(4) {
		s := network()
		s.Version = version + 1
		if version == 2 { // somebody sets it, and takes it away again
			s.Interfaces = append(s.Interfaces, model.Interface{ID: 9999, Router: r01, Role: model.RoleHosts, Indexes: []model.IndexPeriod{{Index: 77}}})
		}
		r.group.Settle() // the packet before belongs to the settings before
		r.group.Use(s)
		r.at(float64(version)*60 + 10)
		r.v9(r01, template, wire.Set(256, r.flows(2, s01, 77)))
	}
	r.at(242.5)
	if got := r.events(r01); !slices.Equal(got, []model.EventKind{model.EventNewIndex, model.EventNewIndex}) {
		t.Errorf("events: %v", got)
	}
}

// An interface that sends a record of an arrival now and then is metered. Only 10 minutes without one say that it is not.
func TestAnInterfaceWithFewArrivalsIsMetered(t *testing.T) {
	r := newRig(t)
	for m := range 20 {
		r.at(float64(m*60 + 10))
		sets := [][]byte{template, wire.Set(256, r.flows(5, s01, 1, func(f *wire.Flow) { f.Direction = 1 }))}
		if m%8 == 0 {
			sets = append(sets, wire.Set(256, r.flows(1, s01, 1)))
		}
		r.v9(r01, sets...)
	}
	r.at(20*60 + 2.5)
	for m := range int64(20) {
		if r.row(r01, m).Unmetered {
			t.Errorf("minute %d: not metered", m)
		}
	}
}

// pickySink takes only so many flows at once, and refuses the third part that it gets.
type pickySink struct {
	fake.Sink
	puts, most int
}

func (s *pickySink) Put(ctx context.Context, flows []model.Flow) error {
	s.puts++
	s.most = max(s.most, len(flows))
	if s.puts == 3 {
		return model.ErrSpoolFull
	}
	return s.Sink.Put(ctx, flows)
}

// Data that waited for its template comes at once, and goes on in parts. What is refused counts in its own minute.
func TestManyFlowsAtOnce(t *testing.T) {
	r := newRig(t)
	sink := new(pickySink)
	r.group.Flows = sink
	const perPacket, packets = 700, 20
	for i := range packets {
		r.at(float64(50 + i))
		r.v9(r01, wire.Set(256, r.flows(perPacket, s01, 1)))
	}
	r.v9(r01, template)
	r.group.Settle()
	r.at(122.5)
	first, second := r.row(r01, 0), r.row(r01, 1)
	if first.Records+second.Records != perPacket*packets || first.NotStored != 0 || second.NotStored != perPacket*packets-2*mostFlows {
		t.Errorf("%+v\n%+v", first, second)
	}
	r.group.Settle()
	_ = r.group.Close()
	if sink.puts != 3 || sink.most != mostFlows || len(sink.Flows()) != 2*mostFlows {
		t.Errorf("%d parts, %d flows at most, %d stored", sink.puts, sink.most, len(sink.Flows()))
	}
}
