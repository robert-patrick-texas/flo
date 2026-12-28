package exporter

import (
	"math/rand/v2"
	"net/netip"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/capture"
	"github.com/robert-patrick-texas/flo/internal/decode/wire"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// report sends records with absolute times in one packet.
func (r *rig) report(flows ...wire.Flow) {
	var body []byte
	for _, f := range flows {
		body = f.Record(body, 0)
	}
	r.group.Receive(capture.Datagram{At: r.clock.Now(), From: netip.AddrPortFrom(addresses[r01], 5000), Data: wire.IPFIX(wire.Head{Time: uint32(r.clock.Now().Unix()), Sequence: r.seq[r01]},
		wire.Set(2, wire.Template(256, wire.FlowIPFIX...)), wire.Set(256, body))})
	r.seq[r01] += uint32(len(flows))
}

// long is a record of a long flow, with times in seconds from the start of the test.
func long(key uint16, from, to float64, bytes uint64) wire.Flow {
	return wire.Flow{Src: netip.AddrFrom4([4]byte{10, 0, s01, 1}), Dst: netip.MustParseAddr("203.0.113.1"), NextHop: netip.MustParseAddr("192.0.2.99"), Protocol: 17, In: 1, Out: 2, SrcPort: key, DstPort: 443,
		Bytes: bytes, Packets: bytes / 1000, Start: start + int64(from*1000), End: start + int64(to*1000)}
}

// A router that adds up the bytes of a flow from record to record. It is found when its flows are old, and when some of them begin again now and
// then, and it stays found: no minute from the third record of a flow on says that it is complete.
func TestRunningTotals(t *testing.T) {
	const flows, minutes = 40, 60
	for _, c := range []struct {
		name  string
		age   int // minutes that the flows ran before flo heard of the router
		pause int // one record in so many begins a new flow with the same ends. 0: none
	}{{"new flows", 0, 0}, {"flows of 15 minutes", 15, 0}, {"flows of an hour", 60, 0}, {"some begin again", 40, 40}, {"many begin again", 40, 10}} {
		r, rnd := newRig(t), rand.New(rand.NewPCG(3, 4))
		var begun, sum [flows]uint64
		for m := range minutes {
			r.at(float64(60*m) + 60.4)
			var list []wire.Flow
			for k := range flows {
				if m == 0 {
					sum[k] = uint64(c.age) * 1_000_000
				} else if c.pause > 0 && rnd.IntN(c.pause) == 0 {
					begun[k], sum[k] = uint64(60*m+20), 0
				}
				sum[k] += 900_000 + rnd.Uint64N(200_000)
				from := float64(begun[k])
				if begun[k] == 0 {
					from = -60 * float64(c.age)
				}
				list = append(list, long(uint16(k), from, float64(60*m+60), sum[k]))
			}
			r.report(list...)
		}
		r.at(60*minutes + 62.5)
		for m := int64(2); m < minutes; m++ {
			r.lacks(c.name, "has the bytes of all of it", m, 0)
		}
	}
}

// Two monitors with timeouts of 60 and of 30 seconds make two records with one start, the second one with more. No router adds up its bytes there,
// so nobody is told to change that. The traffic counts twice: docs/operations/routers.md says so.
func TestTwoMonitorsWithOtherTimeouts(t *testing.T) {
	r := newRig(t)
	for half := 1; half <= 60; half++ {
		at := float64(30 * half)
		r.at(at + 0.4)
		for k := range uint16(10) {
			if r.report(long(k, at-30, at, 300_000)); half%2 == 0 {
				r.report(long(k, at-60, at, 600_000))
			}
		}
	}
	r.at(30*60 + 62.5)
	if got := r.events(r01); len(got) > 0 {
		t.Errorf("events %v: %q", got, r.details(r01))
	}
}

// Two flows differ only in what flo does not read, such as the ECN bits, or one flow has two parts, from two chips of the router. They have a
// start each, or the same one. All of it counts in its minute, and it is no fault.
func TestTwoFlowsWithTheSameEnds(t *testing.T) {
	const minutes = 20
	for _, apart := range []float64{0, 0.777} {
		s := newSteady(t, true)
		for k := range uint32(20) {
			for part := range int64(2) {
				begin := start - 600_000 + int64(k)*1000
				p := part2(k, begin+part*int64(apart*1000), 5+part)
				s.wait(&p, p.from)
			}
		}
		for sec := range int64(minutes * 60) {
			s.second(start + sec*1000 + 1000)
		}
		s.right("two flows", minutes, func(m int64) (from, to float32) {
			if m < 3 {
				return 0, 1
			}
			return 1, 1
		})
		if got := s.events(r01); len(got) > 0 {
			t.Errorf("events %v", got)
		}
	}
}

func part2(key uint32, begin, rate int64) part {
	return part{key: key, begin: begin, from: start, end: start + 3_600_000, rate: rate}
}

// flo hears of a router whose flows run for an hour already. Their first records are of one minute each, and flo cannot know it. When it does, it
// says so of the minutes before.
func TestTheFirstMinutesOfARouterThatRepeatsTheStart(t *testing.T) {
	for _, second := range []int{0, 30} { // when the first packet comes
		r := newRig(t)
		for m := range 10 {
			for part := range 2 {
				at := float64(60*m + 30*part)
				if r.at(at + 0.4); m == 0 && 30*part < second {
					continue
				}
				for k := range uint16(5) {
					r.report(long(k+uint16(10*part), -3300, at, 1_000_000))
				}
			}
		}
		r.at(10*60 + 2.5)
		_ = r.group.Close()
		got := r.perMinute()
		for m := range int64(9) {
			c, _ := r.share(s01, model.Out, m)
			if right := got[m] > 9_990_000 && got[m] < 10_010_000; c.Share == 1 && !right || m > 1 && c.Share != 1 {
				t.Errorf("minute %d has %.0f of 10000000 bytes, and the share is %v", m, got[m], c.Share)
			}
		}
		if said := r.events(r01); len(said) > 0 {
			t.Errorf("events %v", said)
		}
	}
}

// The table takes no new flow when it is full, and what is in it stays for its time.
func TestAFullTableOfLongFlows(t *testing.T) {
	l := longFlows{flows: map[uint64]longRecord{}}
	for i := range uint64(20) {
		l.put(i, longRecord{to: 1}, start, 10, 2*minute)
	}
	l.put(3, longRecord{to: 2}, start+minute, 10, 2*minute)
	if _, had := l.flows[15]; len(l.flows) != 10 || had || l.flows[3].to != 2 || l.flows[4].to != 1 {
		t.Errorf("%d flows: %v", len(l.flows), l.flows)
	}
	if l.put(30, longRecord{}, start+3*minute, 10, 2*minute); len(l.flows) != 2 {
		t.Errorf("%d flows after three minutes, and two of them are newer", len(l.flows))
	}
}

// Another router comes behind the address, with an active timeout of half an hour and a start for each record. flo sees within some minutes that
// this one does not repeat the start, and names the timeout.
func TestARouterThatStopsToRepeatTheStart(t *testing.T) {
	r := newRig(t)
	for m := range 180 {
		r.at(float64(60*m) + 0.4)
		at := float64(60 * m)
		for k := range uint16(3) {
			if m < 20 {
				r.report(long(k, -600, at, 1_000_000))
			} else if m%30 == 0 || m%30 == 11 {
				r.report(long(k+uint16(m%30), at-1800, at, 30_000_000))
			}
		}
		r.report(long(uint16(100+m), at-10, at-1, 1000))
	}
	r.at(180*60 + 2.5)
	if said := r.details(r01); len(said) != 1 {
		t.Errorf("the page of the router says %q", said)
	}
	late := 0
	for _, f := range r.sink.Flows() {
		if f.Received > start+100*minute && f.End-f.Start > minute && f.Before > 0 {
			late++
		}
	}
	if late > 0 {
		t.Errorf("%d records of half an hour stand in their last minute", late)
	}
}
