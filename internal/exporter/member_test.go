package exporter

import (
	"net/netip"
	"os"
	"slices"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/decode/wire"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// settings is the network with a change.
func settings(version uint32, change func(*model.Settings)) *model.Settings {
	s := network()
	s.Version = version
	change(s)
	return s
}

func retire(router uint32) func(*model.Settings) {
	return func(s *model.Settings) {
		for i := range s.Routers {
			s.Routers[i].Retired = s.Routers[i].Retired || s.Routers[i].ID == router
		}
	}
}

// swapped is the template with packets where the bytes were. swap makes a flow of 1000 bytes in 2 packets for it.
func swapped() []byte {
	fields := slices.Clone(wire.FlowV9)
	for i := range fields {
		if id := fields[i].ID; id == 1 || id == 2 {
			fields[i].ID = 3 - id
		}
	}
	return wire.Set(0, wire.Template(256, fields...))
}

func swap(f *wire.Flow) { f.Bytes, f.Packets = 2, 1000 }

// A minute that is over keeps the routers that it had.
func TestARetiredRouterKeepsItsMinutes(t *testing.T) {
	for _, restarted := range []bool{false, true} {
		r := newRig(t)
		both := func(s *model.Settings) { s.Routers[1].Site = s01 } // r02 stands at S01 too
		r.group.Use(settings(2, both))
		for m := range 10 {
			r.at(float64(m*60 + 10))
			r.normal(r01, s01)
			if m < 3 {
				r.normal(r02, s01)
			}
		}
		r.at(602.5)
		r.wantShare(s01, model.Out, 7, 2, 1, 0.5)
		r.at(630)
		r.normal(r01, s01)
		r.group.Settle()
		gone := settings(3, func(s *model.Settings) { both(s); retire(r01)(s); retire(r02)(s) })
		r.group.Use(gone)
		if restarted {
			if err := r.group.Close(); err != nil {
				t.Fatal(err)
			}
			r.open() // with the settings before, as when nobody published the new ones yet
			r.group.Use(gone)
		}
		r.at(662.5)
		r.wantShare(s01, model.Out, 5, 2, 1, 0.5)
		r.wantShare(s01, model.Out, 9, 2, 1, 0.5)
		if got := r.row(r01, 10); got.Records != 10 { // the flows of its last minute are stored, so its row must be there
			t.Errorf("after a restart %v: %+v", restarted, got)
		}
		for m := 11; m < 30; m++ {
			r.at(float64(m*60) + 2.5)
		}
		if c, ok := r.share(s01, model.Out, 11); ok {
			t.Errorf("a retired router is expected: %+v", c)
		}
		if n := len(r.group.sorted()); n != 2 {
			t.Errorf("%d routers have a worker, want 2", n)
		}
	}
}

// Most flows of the minute in which a router is accepted were dropped, so that minute is not complete.
func TestTheMinuteOfTheAcceptance(t *testing.T) {
	r := newRig(t)
	r.group.Use(settings(2, retire(r01)))
	for i := range 11 {
		r.at(float64(i * 5))
		r.normal(r01, s01)
	}
	r.group.Use(settings(3, func(*model.Settings) {}))
	r.at(55)
	r.normal(r01, s01)
	r.at(70)
	r.normal(r01, s01)
	r.at(122.5)
	if got := r.row(r01, 0); got.Records != 10 {
		t.Errorf("%+v", got)
	}
	r.wantShare(s01, model.Out, 0, 0, 0, 0)
	r.wantShare(s01, model.Out, 1, 1, 1, 1)
}

// The first settings can come in the middle of a minute too: the flows before them were dropped.
func TestTheFirstMinuteOfANewFlod(t *testing.T) {
	r := newRig(t)
	r.at(30)
	r.dir = t.TempDir()
	r.open()
	r.normal(r01, s01)
	r.at(62.5)
	r.wantShare(s01, model.Out, 0, 0, 0, 0)
}

// A router that is taken out and accepted again, or that gets a new address, is another box: its old templates and
// counters say nothing. What it said while it waited in the list counts.
func TestAnotherBox(t *testing.T) {
	box := netip.MustParseAddr("192.0.2.77")
	for _, c := range []struct {
		name  string
		pause float64 // seconds between the two settings
		from  netip.Addr
		move  bool
	}{{"accepted again at once", 5, addresses[r01], false}, {"accepted again after an hour", 3600, addresses[r01], false}, {"a new address", 5, box, true}} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			r.normal(r01, s01)
			r.at(5)
			if err := r.group.Save(); err != nil {
				t.Fatal(err)
			}
			if !c.move {
				r.group.Use(settings(2, retire(r01)))
			}
			h := r.head(r01)
			h.Sequence, h.Uptime = 5_000_000, h.Uptime+5_000_000
			r.from(c.from, wire.V9(h, swapped()))
			for s := 60.0; s <= c.pause; s += 60 {
				r.at(5 + s)
				h.Sequence++
				r.from(c.from, wire.V9(h, wire.Set(256, r.flows(1, s01, 1, swap))))
			}
			r.at(5 + c.pause)
			r.group.Use(settings(3, func(s *model.Settings) { s.Routers[0].Address = c.from }))
			h.Sequence++
			r.from(c.from, wire.V9(h, wire.Set(256, r.flows(1, s01, 1, swap))))
			r.at(70 + c.pause)
			got := r.row(r01, int64(5+c.pause)/60)
			_ = r.group.Close()
			flows := r.sink.Flows()
			if f := flows[len(flows)-1]; len(flows) != 11 || f.Bytes != 1000 || f.Packets != 2 {
				t.Errorf("%d flows, the last with %d bytes in %d packets", len(flows), f.Bytes, f.Packets)
			}
			if got.LostPackets+got.LostRecords+got.NoTemplate != 0 {
				t.Errorf("%+v", got)
			}
		})
	}
}

// The templates from the waiting list are saved, although the router sends no new ones.
func TestAcceptedAndThenRestarted(t *testing.T) {
	r := newRig(t)
	r.group.Use(settings(2, retire(r01)))
	r.v9(r01, template)
	r.at(1200)
	r.at(1500) // long gone: accepting it makes a new router
	r.v9(r01, template)
	r.group.Use(settings(3, func(*model.Settings) {}))
	r.v9(r01, template, wire.Set(256, r.flows(10, s01, 1)))
	if err := r.group.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(r.group.routerFile(r01)); err != nil {
		t.Error(err)
	}
	r.open()
	r.at(1505)
	r.v9(r01, wire.Set(256, r.flows(10, s01, 1)))
	r.at(1562.5)
	if got := r.row(r01, 25); got.Records != 20 || got.NoTemplate != 0 {
		t.Errorf("%+v", got)
	}
}

// A router is accepted again and says nothing yet. The next flod must not find the templates of the box before.
func TestAcceptedAgainAndSilent(t *testing.T) {
	r := newRig(t)
	r.normal(r01, s01)
	r.at(5)
	if err := r.group.Save(); err != nil {
		t.Fatal(err)
	}
	r.group.Use(settings(2, retire(r01)))
	r.at(1200)
	r.at(1500)
	r.group.Use(settings(3, func(*model.Settings) {}))
	r.restart()
	r.at(1505)
	r.v9(r01, wire.Set(256, r.flows(10, s01, 1, swap)))
	r.at(1562.5)
	if got := r.row(r01, 25); got.Records != 0 || got.NoTemplate == 0 {
		t.Errorf("read with old templates: %+v", got)
	}
}

// Once it is known that nothing counted the traffic of a minute, that stays so.
func TestAnUnmeteredMinuteStaysUnmetered(t *testing.T) {
	leaving := func(f *wire.Flow) { f.Direction = 1 }
	for _, restarted := range []bool{false, true} {
		r := newRig(t)
		for m := range 31 {
			r.at(float64(m*60 + 10))
			r.v9(r01, template, wire.Set(256, r.flows(10, s01, 1, leaving)))
			if restarted && m == 16 {
				r.restart()
			}
		}
		r.at(31*60 + 2.5)
		if restarted {
			r.restart()
		}
		r.normal(r01, s01) // somebody sets the router right
		r.at(32*60 + 2.5)
		for m := range int64(31) {
			if c, _ := r.share(s01, model.Out, m); !r.row(r01, m).Unmetered || c.Share != 0 {
				t.Errorf("after a restart %v, minute %d: unmetered %v, share %v", restarted, m, r.row(r01, m).Unmetered, c.Share)
			}
		}
		r.wantShare(s01, model.Out, 31, 1, 1, 1)
	}
}
