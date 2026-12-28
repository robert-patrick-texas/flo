package exporter

import (
	"context"
	"math"
	"math/rand/v2"
	"net/netip"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/capture"
	"github.com/robert-patrick-texas/flo/internal/decode/wire"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// steady is a router with flows whose bytes arrive evenly. So the right minute of each byte is known, and the test holds flo against it. It
// follows docs/operations/routers.md: an active timeout of 60 seconds and an inactive one of 15.
//
// A Juniper router repeats the start of the flow in each record, and sends one with the next full minute after the timeout.
type steady struct {
	*rig
	juniper, uptime bool  // uptime: NetFlow v9 with times after the start of the router. Else they are absolute
	skew, boot      int64 // ms: how far its clock is ahead, and when it started
	seq             uint32
	due             map[int64][]*part // by second
	body            []byte
	n, records      int
	lost            bool // its packets do not arrive now
	told            bool // it sent its template
	rnd             *rand.Rand
	truth           amounts
	got             *amountSink
	slack           float64 // seconds of traffic that can stand in the minute beside the right one
}

// part is a flow, or what one chip has of it.
type part struct {
	key              uint32
	begin, end, from int64
	rate             int64 // bytes in a ms
	tos              uint8
}

// amounts are bytes by minute.
type amounts map[int64]float64

// spread gives each minute its part of what passed between two times.
func (a amounts) spread(from, to int64, bytes float64) {
	for m := from / minute; m <= to/minute; m++ {
		a[m-start/minute] += bytes * float64(min(to, (m+1)*minute)-max(from, m*minute)) / float64(max(1, to-from))
	}
}

// amountSink keeps the bytes of each minute alone: millions of flows take too much memory.
type amountSink struct{ amounts }

func (s *amountSink) Put(_ context.Context, flows []model.Flow) error {
	for i := range flows {
		from, to := flows[i].Span()
		s.spread(from, to, float64(flows[i].Bytes))
	}
	return nil
}

func newSteady(t *testing.T, juniper bool) *steady {
	s := &steady{rig: newRig(t), juniper: juniper, boot: start - 100_000_000, seq: 5000, due: map[int64][]*part{}, rnd: rand.New(rand.NewPCG(1, 7)), truth: amounts{}, got: &amountSink{amounts{}}, slack: 1}
	s.group.Flows = s.got
	return s
}

func (s *steady) restartFlod() {
	s.restart()
	s.group.Flows = s.got
}

// wait puts a part in the second in which the router sends its next record.
func (s *steady) wait(p *part, sent int64) {
	at := sent + minute
	if s.juniper {
		at = (at + minute - 1) / minute * minute
	}
	at = min(at, p.end+15_000)
	s.due[(at+999)/1000] = append(s.due[(at+999)/1000], p)
}

func (s *steady) begin(p part, at int64) {
	p.begin, p.from = at, at
	s.wait(&p, at)
}

// older puts long flows in the table of the router that run already, for ten minutes at most.
func (s *steady) older(many int) {
	for range many {
		p := part{key: s.rnd.Uint32(), rate: 1 + s.rnd.Int64N(20), begin: start - s.rnd.Int64N(600_000), end: start + s.rnd.Int64N(600_000)}
		if p.from = start - (start-p.begin)%minute; s.juniper {
			p.from = start
		}
		if start-p.begin < minute {
			p.from = p.begin
		}
		s.wait(&p, p.from)
	}
}

// random begins some flows in a second: each fourth one is long.
func (s *steady) random(at int64, many float64) {
	n := int(many)
	if s.rnd.Float64() < many-float64(n) {
		n++
	}
	for range n {
		p := part{key: s.rnd.Uint32(), rate: 1 + s.rnd.Int64N(20)}
		begin := at + s.rnd.Int64N(1000)
		if p.end = begin + max(0, s.rnd.Int64N(10_000)-1000); s.rnd.IntN(4) == 0 {
			p.end = begin + 30_000 + s.rnd.Int64N(600_000)
		}
		if s.begin(p, begin); s.juniper && s.rnd.IntN(4) == 0 { // the rest of its packets went to another chip
			if p.end > begin+aSecond { // two packets of one moment can look the same, and hardly a longer flow
				begin, p.end, p.rate = begin+s.rnd.Int64N(2)*s.rnd.Int64N(20), p.end+s.rnd.Int64N(20_000), p.rate+1+s.rnd.Int64N(20)
			}
			s.begin(p, begin)
		}
	}
}

// second sends what is due.
func (s *steady) second(at int64) {
	s.at(float64(at-start) / 1000)
	for _, p := range s.due[at/1000] {
		s.record(p, at)
	}
	delete(s.due, at/1000)
	s.flush(at%minute == 0)
}

func (s *steady) record(p *part, at int64) {
	to, reason := min(at, p.end), uint8(1)
	if to < p.end {
		reason = 2
	}
	f := wire.Flow{Src: netip.AddrFrom4([4]byte{10, 0, byte(s01), byte(p.key >> 24)}), Dst: netip.AddrFrom4([4]byte{203, 0, 113, byte(p.key >> 16)}), NextHop: netip.MustParseAddr("192.0.2.99"), Protocol: 17, TOS: p.tos,
		SrcPort: uint16(p.key), DstPort: 443, In: 1, Out: 2, Bytes: uint64((to-p.from)*p.rate + 60), Packets: uint64(to-p.from)/100 + 1, Start: p.from + s.skew, End: to + s.skew}
	boot := int64(0)
	if s.juniper {
		f.Start = p.begin + s.skew
	} else if s.uptime {
		boot = s.boot + s.skew
	}
	if s.body = f.Record(s.body, boot); s.juniper {
		s.body = append(s.body, reason)
	}
	if !s.lost {
		s.truth.spread(p.from, to, float64(f.Bytes))
	}
	if s.n++; s.n == 20 {
		s.flush(false)
	}
	if to < p.end {
		p.from = to
		s.wait(p, at)
	}
}

func (s *steady) template() (list []wire.Field, set uint16) {
	switch {
	case s.juniper:
		return append(wire.FlowIPFIX[:len(wire.FlowIPFIX):len(wire.FlowIPFIX)], wire.Field{ID: 136, Length: 1}), 2
	case s.uptime:
		return wire.FlowV9, 0
	}
	return wire.FlowIPFIX, 0 // the same fields, in NetFlow v9
}

func (s *steady) flush(template bool) {
	var sets [][]byte
	if list, set := s.template(); template || !s.told {
		sets = append(sets, wire.Set(set, wire.Template(256, list...)))
	}
	if s.n > 0 {
		sets = append(sets, wire.Set(256, s.body))
	}
	if len(sets) == 0 {
		return
	}
	now := s.clock.Now().UnixMilli()
	h, b := wire.Head{Uptime: uint32(now - s.boot), Time: uint32((now + s.skew) / 1000), Sequence: s.seq}, []byte(nil)
	if s.juniper {
		b, s.seq = wire.IPFIX(h, sets...), s.seq+uint32(s.n)
	} else {
		b, s.seq = wire.V9(h, sets...), s.seq+1
	}
	if !s.lost {
		s.group.Receive(capture.Datagram{At: s.clock.Now(), From: netip.AddrPortFrom(addresses[r01], 5000), Data: b})
	}
	s.records, s.told = s.records+s.n, true
	s.body, s.n = s.body[:0], 0
}

// again starts the router again: what its table held is gone, and each flow that goes on is a new one.
func (s *steady) again(at int64) {
	old := s.due
	s.due, s.seq, s.boot, s.told, s.body, s.n = map[int64][]*part{}, 0, at, false, nil, 0
	for _, list := range old {
		for _, p := range list {
			if p.end > at {
				s.begin(*p, at)
			}
		}
	}
}

// right wants each byte in its minute, but for the slack. And it wants the coverage that a minute must have.
func (s *steady) right(name string, minutes int64, share func(m int64) (from, to float32)) {
	s.Helper()
	s.at(float64(minutes)*60 + 2.5)
	_ = s.group.Close()
	all := 0.0
	for _, b := range s.truth {
		all += b
	}
	second := all / float64(minutes*60)
	for m := range minutes - 1 {
		c, _ := s.share(s01, model.Out, m)
		from, to := share(m)
		if c.Share < from || c.Share > to {
			s.Errorf("%s: the share of minute %d is %v, want %v to %v", name, m, c.Share, from, to)
		}
		if off := s.got.amounts[m] - s.truth[m]; from > 0 && math.Abs(off) > s.slack*second {
			s.Errorf("%s: minute %d has %.0f bytes, and %.0f are right: %.1f seconds of traffic are in the wrong minute", name, m, s.got.amounts[m], s.truth[m], off/second)
		}
	}
}
