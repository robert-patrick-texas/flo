package exporter

import (
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/capture"
	"github.com/robert-patrick-texas/flo/internal/decode/wire"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// restart ends flod and starts it again.
func (r *rig) restart() {
	r.Helper()
	if err := r.group.Close(); err != nil {
		r.Fatal(err)
	}
	r.open()
}

// A restart in the middle of a minute: templates, names, counts, sampling and the sequence go on.
func TestARestartLosesNothing(t *testing.T) {
	r := newRig(t)
	r.at(20)
	r.everybody()
	r.v9(r01, wire.Set(1, wire.OptionsV9(260, []wire.Field{{ID: 1, Length: 4}}, []wire.Field{{ID: 48, Length: 1}, {ID: 34, Length: 4}})), wire.Set(260, append(wire.U32(nil, 1), 1, 0, 0, 0, 10)))
	r.restart()
	r.at(40)
	r.v9(r01, wire.Set(256, r.flows(10, s01, 1))) // without its template
	r.seq[r01] += 2
	r.v9(r01, wire.Set(256, r.flows(10, s01, 1)))
	r.at(62.5)
	if got := r.row(r01, 0); got.Records != 30 || got.Packets != 4 || got.NoTemplate != 0 || got.LostPackets != 2 || got.Sampling != 10 {
		t.Errorf("%+v", got)
	}
	r.wantShare(s02, model.Out, 0, 1, 1, 1)
	if got := r.events(r01); !slices.Equal(got, []model.EventKind{model.EventSampled}) {
		t.Errorf("events: %v", got)
	}
}

// The minute that was open when flod stopped goes out when the next one starts, also much later. The time between has no
// rows: flod did not run.
func TestALongStop(t *testing.T) {
	r := newRig(t)
	r.at(20)
	r.everybody()
	_ = r.group.Close()
	r.clock.Set(time.UnixMilli(start + 30*60_000 + 5000))
	r.open()
	r.everybody()
	r.at(31*60 + 2.5)
	for m, records := range map[int64]uint64{0: 10, 30: 10} {
		if got := r.row(r01, m); got.Records != records {
			t.Errorf("minute %d: %+v", m, got)
		}
		r.wantShare(s01, model.Out, m, 1, 1, 1)
	}
	for m := int64(1); m < 30; m++ {
		if _, ok := r.share(s01, model.Out, m); ok {
			t.Errorf("minute %d has a row, and flod did not run", m)
		}
	}
	if got := r.events(r01); len(got) != 0 {
		t.Errorf("events: %v", got)
	}
}

// The kernel held packets of the minutes in which flod was down. They count in their own minutes.
func TestPacketsThatTheKernelHeld(t *testing.T) {
	r := newRig(t)
	r.at(50)
	r.everybody()
	_ = r.group.Close()
	held := []struct {
		at     float64
		router uint32
		site   uint32
	}{{70, r01, s01}, {71, r02, s02}, {130, r01, s01}}
	var packets []capture.Datagram
	for _, h := range held {
		r.clock.Set(time.UnixMilli(start + int64(h.at*1000)))
		packets = append(packets, capture.Datagram{At: r.clock.Now(), From: netip.AddrPortFrom(addresses[h.router], 1), Data: wire.V9(r.head(h.router), wire.Set(256, r.flows(10, h.site, 1)))})
		r.seq[h.router]++
	}
	r.clock.Set(time.UnixMilli(start + 185_000))
	r.open()
	for _, p := range packets {
		r.group.Receive(p)
	}
	r.at(242.5)
	for _, w := range []struct {
		router  uint32
		m       int64
		records uint64
	}{{r01, 0, 10}, {r01, 1, 10}, {r01, 2, 10}, {r02, 1, 10}, {r02, 2, 0}} {
		if got := r.row(w.router, w.m); got.Records != w.records || got.LostPackets != 0 || !got.Reporting {
			t.Errorf("router %d, minute %d: %+v", w.router, w.m, got)
		}
	}
}

func TestDamagedFilesStopNothing(t *testing.T) {
	r := newRig(t)
	r.at(20)
	r.everybody()
	_ = r.group.Close()
	for _, f := range []string{countersFile, filepath.Join(routersDir, fmt.Sprint(r01)+".json")} {
		if err := os.WriteFile(filepath.Join(r.dir, f), []byte(`{"minute": "x`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r.open()
	r.everybody()
	r.at(62.5)
	if got := r.row(r01, 0); got.Records != 10 {
		t.Errorf("%+v", got)
	}
}

func TestSendersThatNobodyAccepted(t *testing.T) {
	r := newRig(t)
	r.at(10)
	stranger := netip.MustParseAddr("198.51.100.7")
	r.from(stranger, wire.V9(r.head(r01), template))
	r.from(stranger, wire.V9(r.head(r01), wire.Set(256, r.flows(10, s01, 1))))
	for i := range 20 { // more than the limit of 10
		r.from(netip.AddrFrom4([4]byte{198, 18, 0, byte(i)}), wire.IPFIX(wire.Head{Domain: 4}, wire.Set(2, wire.Template(256, wire.FlowIPFIX...))))
	}
	r.from(stranger, []byte("nothing that flo reads"))
	r.at(62.5)
	h := r.sink.Health()[0]
	want := model.Sender{Time: start / 1000, Address: stranger, Format: "netflow-v9", Packets: 2}
	if len(h.Senders) != 10 || h.Senders[9] != want || h.Senders[0].Format != "ipfix" || h.Senders[0].Domain != 4 || h.Collector.Unknown != 23 {
		t.Errorf("unknown %d, senders %+v", h.Collector.Unknown, h.Senders)
	}
	if len(r.sink.Flows()) != 0 {
		t.Error("flows of a sender that nobody accepted are stored")
	}

	// An admin accepts it: its flows can be read at once, with the template from before.
	s := network()
	s.Version = 2
	s.Routers = append(s.Routers, model.Router{ID: 500, Name: "new", Address: stranger, Site: s99})
	r.group.Use(s)
	r.from(stranger, wire.V9(wire.Head{Time: uint32(r.clock.Now().Unix()), Uptime: 100_000, Sequence: 2}, wire.Set(256, r.flows(10, s99, 1))))
	r.at(122.5)
	if got := r.row(500, 1); got.Records != 10 || got.NoTemplate != 0 {
		t.Errorf("after it was accepted: %+v", got)
	}
}

func TestAnIgnoredAndARetiredSender(t *testing.T) {
	r := newRig(t)
	s := network()
	s.Version = 2
	s.Ignored = []netip.Addr{netip.MustParseAddr("198.51.100.7")}
	s.Routers[0].Retired = true
	r.group.Use(s)
	r.at(10)
	r.from(s.Ignored[0], wire.V9(r.head(r01), template))
	r.from(netip.AddrFrom16(addresses[r01].As16()), wire.V9(r.head(r01), template)) // as a socket for IPv6 gives it
	r.at(62.5)
	h := r.sink.Health()[0]
	if len(h.Senders) != 1 || h.Senders[0].Address != addresses[r01] || h.Collector.Unknown != 2 {
		t.Errorf("unknown %d, senders %+v", h.Collector.Unknown, h.Senders)
	}
	if _, ok := r.share(s01, model.Out, 0); ok {
		t.Error("a retired router is still expected")
	}
}

// slowEnricher holds the worker of a router until it is let go.
type slowEnricher struct {
	enricher
	wait chan struct{}
}

func (e slowEnricher) Enrich(r *model.Record, f *model.Flow) {
	<-e.wait
	e.enricher.Enrich(r, f)
}

// A router that sends faster than its worker reads loses packets of its own, and the sequence shows how many.
func TestAFullQueue(t *testing.T) {
	r := newRig(t)
	wait := make(chan struct{})
	const room = 100
	r.group.Enricher, r.group.routers[r01].in.limit = slowEnricher{wait: wait}, room*usualSize
	r.at(10)
	for range room + 100 {
		r.v9(r01, template, wire.Set(256, r.flows(1, s01, 1)))
	}
	r.normal(r02, s02) // another router is not held up
	close(wait)
	r.v9(r01, wire.Set(256, r.flows(1, s01, 1)))
	r.group.Settle()
	r.v9(r01, wire.Set(256, r.flows(1, s01, 1)))
	r.at(62.5)
	got := r.row(r01, 0)
	if got.LostPackets < 95 || got.LostPackets > 101 || got.Packets+got.LostPackets != room+102 || r.row(r02, 0).Records != 10 {
		t.Errorf("%+v", got)
	}
	if f := r.group.Faults(); len(f) != 1 {
		t.Errorf("faults: %v", f)
	}
}

func TestTheBudgetForWaitingPackets(t *testing.T) {
	b := newBudget(1000)
	first := b.take(make([]byte, 900), 1, 0)
	second := make(chan *queued)
	go func() { second <- b.take(make([]byte, 200), 2, 0) }()
	select {
	case <-second:
		t.Fatal("more than the limit is on its way")
	case <-time.After(20 * time.Millisecond):
	}
	b.give(first)
	if q := <-second; len(q.data) != 200 {
		t.Errorf("%d bytes", len(q.data))
	}
}

// lateEnricher is slower than the clock of the traffic.
type lateEnricher struct{ enricher }

func (e lateEnricher) Enrich(r *model.Record, f *model.Flow) {
	time.Sleep(10 * time.Microsecond)
	e.enricher.Enrich(r, f)
}

// With the clock of the traffic, a day can be sent in moments, and each minute has its own numbers.
func TestTheClockOfTheTraffic(t *testing.T) {
	r := newRig(t)
	clock := new(model.TrafficClock)
	g := New(Config{Clock: clock, Log: slog.New(slog.DiscardHandler), Enricher: lateEnricher{}, Flows: r.sink, Health: r.sink, Limits: Limits{TemplateWait: time.Minute, Senders: 10}})
	g.Use(network())
	const minutes = 300
	for m := range int64(minutes) {
		r.clock.Set(time.UnixMilli(start + m*60_000 + 30_000))
		for router, site := range map[uint32]uint32{r01: s01, r02: s02, r03: s03, hub: dc1} {
			g.Receive(capture.Datagram{At: time.Now(), From: netip.AddrPortFrom(addresses[router], 1), Data: wire.V9(r.head(router), template, wire.Set(256, r.flows(10, site, 1)))})
			r.seq[router]++
		}
	}
	r.clock.Add(4 * time.Minute)
	g.Receive(capture.Datagram{At: time.Now(), From: netip.AddrPortFrom(addresses[r01], 1), Data: wire.V9(r.head(r01), template)})
	if err := g.Close(); err != nil {
		t.Fatal(err)
	}
	for m := range int64(minutes) {
		if got := r.row(r01, m); got.Records != 10 || !got.Reporting || got.ClockMs != 0 {
			t.Fatalf("minute %d: %+v", m, got)
		}
		r.wantShare(s01, model.Out, m, 1, 1, 1)
		r.wantShare(s01, model.In, m, 1, 1, 1)
	}
	if n := len(r.sink.Flows()); n != 4*10*minutes {
		t.Errorf("%d flows", n)
	}
}

// The clock of the traffic stands still until the first packet. A restart in the middle of a minute goes on with that minute
// all the same: a router that sent before it, and not after it, was there.
func TestARestartWithTheClockOfTheTraffic(t *testing.T) {
	r := newRig(t)
	open := func() *Group {
		g := New(Config{Directory: r.dir, Clock: new(model.TrafficClock), Log: slog.New(slog.DiscardHandler), Enricher: enricher{}, Flows: r.sink, Health: r.sink, Limits: Limits{TemplateWait: time.Minute, Senders: 10}})
		g.Use(network())
		return g
	}
	send := func(g *Group, second int64, router, site uint32) {
		r.clock.Set(time.UnixMilli(start + second*1000))
		g.Receive(capture.Datagram{At: time.Now(), From: netip.AddrPortFrom(addresses[router], 1), Data: wire.V9(r.head(router), template, wire.Set(256, r.flows(10, site, 1)))})
		r.seq[router]++
	}
	g := open()
	send(g, 10, r01, s01)
	send(g, 20, r02, s02)
	if err := g.Close(); err != nil {
		t.Fatal(err)
	}
	g = open()
	for m := range int64(5) {
		send(g, m*60+40, r02, s02)
	}
	if err := g.Close(); err != nil {
		t.Fatal(err)
	}
	r.wantShare(s01, model.Out, 0, 1, 1, 1)
	if got := r.row(r02, 0); got.Records != 20 || got.LostPackets != 0 {
		t.Errorf("%+v", got)
	}
}

// A flod that is killed right after it saved its state: what the state counts as read is stored.
func TestTheStateNeverCountsWhatIsNotStored(t *testing.T) {
	r := newRig(t)
	r.at(10)
	r.everybody()
	if err := r.group.Save(); err != nil {
		t.Fatal(err)
	}
	if n := len(r.sink.Flows()); n != 40 {
		t.Errorf("the state is on disk, and only %d of 40 flows are stored", n)
	}
	r.open() // the one before was killed: it closes nothing
	r.at(62.5)
	if got := r.row(r01, 0); got.Records != 10 {
		t.Errorf("%+v", got)
	}
}

// When the clock of the server goes back, the minutes that went out stay as they are.
func TestTheClockOfTheServerGoesBack(t *testing.T) {
	r := newRig(t)
	const minutes = 30 // more than flo can still correct
	for m := range minutes {
		r.at(float64(m*60 + 10))
		r.everybody()
	}
	r.at(minutes*60 + 2.5)
	r.group.opened = r.group.opened.Add(-time.Hour) // flod has run for a while
	r.clock.Set(time.UnixMilli(start - 60_000))
	r.normal(r01, s01)
	r.group.Settle()
	r.step(time.UnixMilli(start + minutes*minute + 62_500))
	for m := range int64(minutes) {
		if got := r.row(r01, m); got.Records != 10 || !got.Reporting {
			t.Fatalf("minute %d: %+v", m, got)
		}
		r.wantShare(s01, model.In, m, 1, 1, 1)
	}
	if _, ok := r.share(s01, model.In, -1); ok {
		t.Error("a row for a minute before the start")
	}
}
