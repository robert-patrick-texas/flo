package exporter

import (
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/decode/wire"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// stored says how many flows are with the spool, and fails when one has other bytes than the routers send.
func (r *rig) stored() int {
	r.Helper()
	r.group.Settle()
	for _, f := range r.sink.Flows() {
		if f.Bytes != 1000 {
			r.Fatalf("a flow of 1000 bytes is stored with %d", f.Bytes)
		}
	}
	return len(r.sink.Flows())
}

// Someone adds a field to the flow record of a router while flod is down. The router sends its templates once a minute.
func TestATemplateThatChangedWhileFlodWasDown(t *testing.T) {
	r := newRig(t)
	r.normal(r01, s01)
	r.restart()
	list := append([]wire.Field{{ID: 60, Length: 1}}, wire.FlowV9...)
	send := func(more ...[]byte) {
		var body []byte
		for one := range slices.Chunk(r.flows(10, s01, 1), len(r.flows(1, s01, 1))) {
			body = append(append(body, 4), one...)
		}
		r.v9(r01, append(more, wire.Set(256, body))...)
	}
	for i := range 6 {
		r.at(float64(5 + i*5))
		send()
	}
	r.at(35)
	send(wire.Set(0, wire.Template(256, list...)))
	r.at(62.5)
	_ = r.group.Close()
	if n := r.stored(); n != 80 {
		t.Errorf("%d flows of 80 are stored", n)
	}
	if got := r.row(r01, 0); got.Records != 80 || got.NoTemplate+got.Broken+got.LostRecords != 0 {
		t.Errorf("%+v", got)
	}
}

// A router restarts with a changed template, and a packet from before comes after the first one since.
func TestALatePacketFromBeforeARestart(t *testing.T) {
	r := newRig(t)
	r.seq[r01] = 5000
	r.normal(r01, s01)
	r.at(10)
	late := wire.V9(r.head(r01), wire.Set(256, r.flows(10, s01, 1)))
	r.at(20)
	h := r.head(r01)
	h.Sequence, h.Uptime = 0, 1000
	list := append([]wire.Field{{ID: 60, Length: 1}}, wire.FlowV9...)
	r.packet(r01, wire.V9(h, wire.Set(0, wire.Template(256, list...))))
	r.packet(r01, late)
	r.at(62.5)
	_ = r.group.Close()
	if n := r.stored(); n != 20 {
		t.Errorf("%d flows of 20 are stored", n)
	}
	if got := r.row(r01, 0); got.Records != 20 || got.Late != 1 || got.NoTemplate+got.Broken+got.LostRecords != 0 {
		t.Errorf("%+v", got)
	}
}

// flod stops well and starts again. It still knows the packets that it had, and those that it missed.
func TestCopiesAndLatePacketsAfterARestartOfFlod(t *testing.T) {
	r := newRig(t)
	r.normal(r01, s01)
	r.at(10)
	late := wire.V9(r.head(r01), wire.Set(256, r.flows(10, s01, 1)))
	r.seq[r01]++
	r.at(11)
	had := wire.V9(r.head(r01), wire.Set(256, r.flows(10, s01, 1)))
	r.packet(r01, had)
	r.seq[r01]++
	r.restart()
	r.packet(r01, had)
	r.packet(r01, late)
	r.at(62.5)
	_ = r.group.Close()
	if n := r.stored(); n != 30 {
		t.Errorf("%d flows are stored, and 30 were sent", n)
	}
	if got := r.row(r01, 0); got.Records != 30 || got.Copies != 1 || got.Late != 1 || got.LostPackets+got.LostRecords != 0 {
		t.Errorf("%+v", got)
	}
}

// What a router sent before a restart and after it lies before and after the date that its new interface numbers get, also when its
// clock is wrong by less than flo corrects, or is another one since.
func TestWhenARouterSentARecord(t *testing.T) {
	for _, behind := range [][2]int64{{0, 0}, {45_300, 45_300}, {-45_700, -45_700}, {90_100, 90_100}, {45_300, 0}, {0, -30_000}} {
		r := newRig(t)
		send := func(i int, uptime uint32, behind int64) {
			h := r.head(r01)
			h.Time, h.Uptime = uint32((r.clock.Now().UnixMilli()-behind)/1000), uptime
			r.packet(r01, wire.V9(h, template, wire.Set(256, r.flows(1, s01, 1, func(f *wire.Flow) { f.Out = uint32(i) }))))
			r.seq[r01]++
		}
		for i := range 60 {
			if r.at(100 + float64(i)*0.373); i == 30 {
				r.seq[r01] = 0
			}
			if i < 30 {
				send(1, uint32(900_000+i*373), behind[0])
			} else {
				send(2, uint32(i*373), behind[1])
			}
		}
		r.at(300)
		var at int64
		for _, h := range r.sink.Health() {
			for _, e := range h.Events {
				if e.Kind == model.EventRestart {
					at = e.Time * 1000
				}
			}
		}
		_ = r.group.Close()
		if n := r.stored(); n != 60 {
			t.Fatalf("%v ms behind: %d flows are stored", behind, n)
		}
		for _, f := range r.sink.Flows() {
			if sent := f.Sent(); at == 0 || (f.OutIf == 2) != (sent >= at) || sent > f.Received+1000 || sent < f.Received-1000 {
				t.Fatalf("%v ms behind: a record from side %d of the restart at %d was sent at %d and came at %d", behind, f.OutIf, at, sent, f.Received)
			}
		}
	}
}

// The way back stands in the records too, and flo does not read it. So half of what the router reports is missing, and its page says why.
func TestARouterThatPutsBothWaysInOneRecord(t *testing.T) {
	r := newRig(t)
	list := append(slices.Clone(wire.FlowV9), wire.Field{ID: 1, Length: 4, Vendor: 29305})
	h := r.head(r01)
	now := int64(h.Time) * 1000
	f := wire.Flow{Src: addresses[r01], Dst: addresses[r02], NextHop: addresses[r03], In: 1, Out: 2, Bytes: 1000, Packets: 2, Start: now - 9000, End: now}
	for i := range uint32(3) {
		h.Sequence = i
		r.packet(r01, wire.IPFIX(h, wire.Set(2, wire.Template(256, list...)), wire.Set(256, append(f.Record(nil, start-100_000), 0, 0, 0, 9))))
		r.at(float64(10 * i))
	}
	r.at(62.5)
	if got := r.row(r01, 0); got.Records != 3 || got.Broken != 3 {
		t.Errorf("%+v", got)
	}
	r.wantShare(s01, model.Out, 0, 1, 1, 0.5)
	said := 0
	for _, h := range r.sink.Health() {
		for _, e := range h.Events {
			if strings.Contains(e.Detail, "both ways") {
				said++
			}
		}
	}
	if said != 1 {
		t.Errorf("the reason is given %d times", said)
	}
}
