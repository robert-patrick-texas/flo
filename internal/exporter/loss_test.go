package exporter

import (
	"net/netip"
	"slices"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/capture"
	"github.com/robert-patrick-texas/flo/internal/decode/wire"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// ipfix makes a packet with n records of S01, and ipfixTemplate one with their template.
func (r *rig) ipfix(n int, seq uint32) []byte {
	now := r.clock.Now().UnixMilli()
	f := wire.Flow{Src: netip.MustParseAddr("198.18.101.1"), Dst: netip.MustParseAddr("203.0.113.1"), NextHop: netip.MustParseAddr("192.0.2.99"), Start: now - 5000, End: now, In: 1}
	r.calls++
	f.DstPort = r.calls
	var body []byte
	for i := range n {
		f.SrcPort = uint16(i)
		body = f.Record(body, 0)
	}
	return wire.IPFIX(wire.Head{Time: uint32(now / 1000), Sequence: seq}, wire.Set(256, body))
}

func (r *rig) ipfixTemplate(seq uint32) []byte {
	return wire.IPFIX(wire.Head{Time: uint32(r.clock.Now().UnixMilli() / 1000), Sequence: seq}, wire.Set(2, wire.Template(256, wire.FlowIPFIX...)))
}

// Records that wait for a template, and records that are lost, stand in the same gap. Reading them tells them apart.
func TestIPFIXLossAmongRecordsThatWait(t *testing.T) {
	type packet struct {
		n   int // records. 0: the template
		seq uint32
	}
	for _, c := range []struct {
		name          string
		packets       []packet
		records, lost uint64
	}{
		{"one is lost", []packet{{20, 1000}, {20, 1040}, {20, 1060}, {0, 1080}, {20, 1080}}, 80, 20},
		{"many are lost", []packet{{20, 1000}, {20, 3000}, {0, 3020}, {20, 3020}}, 60, 1980},
		{"nothing is lost", []packet{{20, 1000}, {20, 1020}, {0, 1040}, {20, 1040}}, 60, 0},
		{"the template comes just after its data", []packet{{7, 1000}, {0, 1000}, {7, 1007}, {7, 1014}}, 21, 0},
		{"the template comes after two packets", []packet{{7, 1000}, {7, 1007}, {0, 1000}, {7, 1014}}, 21, 0},
		{"the data is out of order too", []packet{{7, 1000}, {7, 1014}, {7, 1007}, {0, 1021}, {7, 1021}}, 28, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			r.at(20)
			for _, p := range c.packets {
				if p.n == 0 {
					r.packet(r01, r.ipfixTemplate(p.seq))
				} else {
					r.packet(r01, r.ipfix(p.n, p.seq))
				}
			}
			r.at(62.5)
			if got := r.row(r01, 0); got.Records != c.records || got.LostRecords != c.lost || got.NoTemplate != 0 {
				t.Errorf("%+v, want %d records and %d lost", got, c.records, c.lost)
			}
			r.wantShare(s01, model.Out, 0, 1, 1, float32(float64(c.records)/float64(c.records+c.lost)))
		})
	}
}

// A template and its data in one packet, the data first.
func TestATemplateBehindItsData(t *testing.T) {
	r := newRig(t)
	r.at(20)
	now := r.clock.Now().UnixMilli()
	first := r.ipfix(5, 0)
	r.packet(r01, wire.IPFIX(wire.Head{Time: uint32(now / 1000), Sequence: 100}, first[16:], wire.Set(2, wire.Template(256, wire.FlowIPFIX...))))
	r.packet(r01, r.ipfix(5, 105))
	r.at(62.5)
	if got := r.row(r01, 0); got.Records != 10 || got.LostRecords+got.NoTemplate != 0 {
		t.Errorf("%+v", got)
	}
}

// What waits at a clean restart is dropped, and counts once.
func TestRecordsThatWaitAtARestart(t *testing.T) {
	r := newRig(t)
	r.at(20)
	r.packet(r01, r.ipfix(20, 1000))
	r.restart()
	r.at(30)
	r.packet(r01, r.ipfixTemplate(1020))
	r.packet(r01, r.ipfix(20, 1020))
	r.at(62.5)
	if got := r.row(r01, 0); got.Records != 20 || got.LostRecords != 0 || got.NoTemplate < 15 || got.NoTemplate > 25 {
		t.Errorf("%+v", got)
	}
}

// In NetFlow v9 nobody knows how many records a lost packet had until flo can read one.
func TestV9LossBeforeTheTemplate(t *testing.T) {
	r := newRig(t)
	r.at(20)
	for i := range 20 {
		if i%2 == 1 {
			r.seq[r01]++ // lost
			continue
		}
		r.v9(r01, wire.Set(256, r.flows(10, s01, 1)))
	}
	r.at(50)
	r.v9(r01, template)
	r.at(62.5)
	if got := r.row(r01, 0); got.Records != 100 || got.LostPackets != 10 || got.LostRecords != 100 || got.NoTemplate != 0 {
		t.Errorf("%+v", got)
	}
	r.wantShare(s01, model.Out, 0, 1, 1, 0.5)
}

// Packets that all arrive in the end leave nothing lost, whatever the rounding.
func TestLatePacketsLeaveNoLoss(t *testing.T) {
	r := newRig(t)
	r.at(5)
	r.v9(r01, template, wire.Set(256, r.flows(10, s01, 1)))
	for i := range 200 { // packets of 10 and 11 records
		r.v9(r01, wire.Set(256, r.flows(10+i%2, s01, 1)))
		if i%8 != 3 {
			continue
		}
		var behind [][]byte // three packets come after the fourth
		for j := range 3 {
			behind = append(behind, wire.V9(r.head(r01), wire.Set(256, r.flows(10+j%2, s01, 1))))
			r.seq[r01]++
		}
		r.v9(r01, wire.Set(256, r.flows(10, s01, 1)))
		for _, b := range behind {
			r.packet(r01, b)
		}
	}
	r.at(62.5)
	if got := r.row(r01, 0); got.Late != 75 || got.LostPackets != 0 || got.LostRecords != 0 {
		t.Errorf("%+v", got)
	}
}

// A router that boots begins its count again, also when the count was so high that 0 looks like the next lap.
func TestARestartFromAHighCount(t *testing.T) {
	r := newRig(t)
	r.at(20)
	r.packet(r01, r.ipfixTemplate(3_900_000_000))
	r.packet(r01, r.ipfix(10, 3_900_000_000))
	r.at(320)
	r.packet(r01, r.ipfixTemplate(0))
	r.packet(r01, r.ipfix(10, 0))
	r.at(362.5)
	for m := range int64(6) {
		if got := r.row(r01, m); got.LostRecords > 60 { // what it sends in a minute, and not the numbers up to 0
			t.Errorf("minute %d: %+v", m, got)
		}
	}
	if got := r.events(r01); len(got) != 3 || got[1] != model.EventRestart && got[2] != model.EventRestart {
		t.Errorf("events: %v", got)
	}
}

// Two processes of one router send with the same domain, each with its own count. Only their ports differ.
func TestTwoStreamsInOneDomain(t *testing.T) {
	for _, c := range []struct {
		name          string
		first, second uint32
		step          float64
	}{{"far apart", 100, 90_000, 1}, {"near", 0, 3, 1}, {"slow", 100, 90_000, 40}} {
		r := newRig(t)
		counts := [2]uint32{c.first, c.second}
		for i := range 40 {
			r.at(float64(i)*c.step + 1)
			h := r.head(r01)
			for j := range counts {
				h.Sequence = counts[j]
				counts[j]++
				r.group.Receive(capture.Datagram{At: r.clock.Now(), From: netip.AddrPortFrom(addresses[r01], uint16(5000+j)), Data: wire.V9(h, template, wire.Set(256, r.flows(10+j, s01, 1)))})
			}
		}
		r.at(40*c.step + 65)
		lost := uint64(0)
		for m := range int64(40 * c.step / 60) {
			lost += r.row(r01, m).LostPackets
		}
		if lost > 3 {
			t.Errorf("%s: %d packets are called lost", c.name, lost)
		}
	}
	// One stream that changes its port is still one: a gap in it is loss.
	r := newRig(t)
	r.at(10)
	for i := range 6 {
		h := r.head(r01)
		h.Sequence = uint32(i * 2)
		r.group.Receive(capture.Datagram{At: r.clock.Now(), From: netip.AddrPortFrom(addresses[r01], uint16(5000+i)), Data: wire.V9(h, template, wire.Set(256, r.flows(10, s01, 1)))})
	}
	r.at(62.5)
	if got := r.row(r01, 0); got.LostPackets != 5 {
		t.Errorf("%+v", got)
	}
}

// flo follows 64 domains. The packets of more are counted, and their numbers say nothing of the first one.
func TestMoreDomainsThanFloFollows(t *testing.T) {
	r := newRig(t)
	for round := range 5 {
		r.at(float64(10 + round))
		for d := range uint32(80) {
			h := r.head(r01)
			h.Domain, h.Sequence = d, d*1000+uint32(round)
			r.packet(r01, wire.V9(h, template, wire.Set(256, r.flows(10, s01, 1, func(f *wire.Flow) { f.Bytes += uint64(d) }))))
		}
	}
	r.at(62.5)
	var records, lost uint64
	for _, x := range r.sink.Health()[0].Routers {
		if x.Router == r01 {
			records, lost = records+x.Records, lost+x.LostPackets
		}
	}
	if f := r.group.Faults(); records != 4000 || lost != 0 || len(f) != 1 {
		t.Errorf("%d records, %d packets lost, faults %q", records, lost, f)
	}
}

// A router starts again, its template 256 now has a field more, and the packet with it is lost. The data waits for the template.
func TestTemplatesDoNotOutliveARestart(t *testing.T) {
	r := newRig(t)
	r.at(20)
	r.normal(r01, s01)
	r.at(40)
	longer := slices.Insert(slices.Clone(wire.FlowV9), 10, wire.Field{ID: 95, Length: 4})
	size := 0
	for _, f := range wire.FlowV9[:10] {
		size += int(f.Length)
	}
	body := func() (b []byte) {
		for range 10 {
			record := r.flows(1, s01, 1)
			b = append(append(append(b, record[:size]...), 3, 0, 0, 80), record[size:]...)
		}
		return b
	}
	send := func(seconds float64, seq uint32, sets ...[]byte) {
		r.at(seconds)
		h := r.head(r01)
		h.Uptime, h.Sequence = uint32(seconds*1000)-35_000, seq
		r.packet(r01, wire.V9(h, sets...))
	}
	send(40, 1, wire.Set(256, body()))
	r.group.Settle()
	if got := len(r.group.routers[r01].waits); got != 1 {
		t.Errorf("%d packets wait for the template", got)
	}
	send(50, 2, wire.Set(0, wire.Template(256, longer...)), wire.Set(256, body()))
	r.at(62.5)
	_ = r.group.Close()
	bytes := uint64(0)
	for _, f := range r.sink.Flows() {
		bytes += f.Bytes
	}
	if n := len(r.sink.Flows()); n != 30 || bytes != 30_000 {
		t.Errorf("%d flows with %d bytes are stored, want 30 with 30000", n, bytes)
	}
	if got := r.row(r01, 0); got.Records != 30 || got.NoTemplate != 0 {
		t.Errorf("%+v", got)
	}
}

// Packets from before a restart that come after the first new one are late, and no gap.
func TestLatePacketsFromBeforeARestart(t *testing.T) {
	r := newRig(t)
	send := func(seconds float64, uptime, seq uint32, exported float64) {
		r.at(seconds)
		h := r.head(r01)
		h.Uptime, h.Sequence, h.Time = uptime, seq, uint32(start/1000+int64(exported))
		r.packet(r01, wire.V9(h, template, wire.Set(256, r.flows(10, s01, 1))))
	}
	send(10, 900_000, 4998, 10)
	send(11, 901_000, 5000, 11)
	send(14, 1000, 0, 14)
	send(14, 900_500, 4999, 11)
	send(14, 902_000, 5001, 12)
	send(15, 2000, 1, 15)
	r.at(62.5)
	if got := r.row(r01, 0); got.Records != 60 || got.LostPackets != 0 || got.Late != 2 {
		t.Errorf("%+v", got)
	}
	if got := r.events(r01); !slices.Equal(got, []model.EventKind{model.EventRestart}) {
		t.Errorf("events: %v", got)
	}
}
