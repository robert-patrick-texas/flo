package exporter

import (
	"hash/maphash"
	"net/netip"

	"github.com/robert-patrick-texas/flo/internal/decode"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Some routers, such as those of Juniper, name the start of the whole flow in each record of a long one, with the amounts since the record
// before. Such a record begins where the one before ended: else its bytes would stand in minutes that are over. This is the one place where
// flo corrects what a router says of a flow.
//
// Whether a router does so is a property of the router. flo learns it from a few flows, and the saved state keeps it. From then on a record
// without a known one before it is right to some seconds too: it covers the last active timeout before its end. So nothing depends on the table
// of flows: not after a restart of flod or of the router, not after a loss, and not when the table is full.
const (
	longFlow   = 30_000                 // ms: no active timeout in use is shorter
	sureRepeat = 4                      // times that a flow came a third time with one start. A usual router has a new start each time
	sample     = 1 << 12                // flows that flo looks at while it does not know that: 0.3 MB
	sampleKept = (longest + 300) * 1000 // ms: longer than any active timeout
	mostLong   = 1 << 20                // flows of a router that repeats the start: 100 MB. With 15,000 long records a second it has 900,000, in 65 MB
	sureTotal  = 40                     // records in a row: see growth
)

// flowKey is what makes a flow: a router with another start in it has another flow.
type flowKey struct {
	src, dst         netip.Addr
	srcPort, dstPort uint16
	protocol, dscp   uint8
	leaving          bool
	vrf, in, out     uint32
	start            uint64
}

func (r *Router) flow(rec *model.Record, start uint64) uint64 {
	return maphash.Comparable(r.copies.seed, flowKey{rec.Src, rec.Dst, rec.SrcPort, rec.DstPort, rec.Protocol, rec.DSCP, rec.Leaving, rec.VRF, rec.InIf, rec.OutIf, start})
}

// longRecord is the last record of a flow that can go on: which part of the flow it covers, in ms after the start.
type longRecord struct {
	from, to       uint32
	at             uint32 // when it came, in seconds
	ended          bool   // it was the last one
	bytes, packets uint64
}

// longFlows holds the last record of each long flow. When it is full, it takes no new flow: what it has stays good for its time.
type longFlows struct {
	flows map[uint64]longRecord
	most  int
	swept int64
}

func (l *longFlows) put(h uint64, x longRecord, at int64, most int, kept int64) {
	if at-l.swept >= minute || at < l.swept {
		l.swept = at
		for k, old := range l.flows {
			if at/1000-int64(old.at) > kept/1000 {
				delete(l.flows, k)
			}
		}
	}
	if _, had := l.flows[h]; had || len(l.flows) < most {
		x.at = uint32(at / 1000)
		l.flows[h] = x
	}
}

// repeats says that each record of a long flow has the start of the whole flow.
func (d *domain) repeats() bool { return d.Repeats >= sureRepeat }

// active is the active timeout of the router in ms, as far as flo knows it.
func (d *domain) active() int64 { return max(minute, d.Timeouts[0]) }

// goesOn sets where a record of a long flow begins. h is its flow. It gives the time that the record tells about the timeouts of the router, in
// ms: how long it lasted, or how long after the one before it came. Below 0: it tells nothing.
func (r *Router) goesOn(d *domain, c *counts, rec *model.Record, note *decode.Note, h uint64, at int64) int64 {
	lasted, active := rec.End-rec.Start, d.active()
	if rec.Start == 0 || lasted < longFlow {
		return lasted
	}
	h = maphash.Comparable(r.copies.seed, [2]uint64{h, uint64(d.ID)})
	was, again := r.long.flows[h]
	after, ends := lasted-int64(was.to), ended(rec, note)
	from, most, tells := int64(0), active+minute, int64(-1) // the first record comes with the next full minute after the timeout
	switch old := !again && lasted > most; {
	case !again && !d.repeats():
		c.Old = c.Old || old // if the router repeats the start after all, most of its bytes stand in the wrong minutes
		tells, most = lasted, lasted
	case !again:
		if old {
			d.miss(at)
		}
	case after <= 0 || was.ended || note.Ended == decode.ActiveTimeout && after < longFlow:
		// It is of another chip, with a part of the same flow, or it came late: the same time once more.
		from = int64(was.from)
	default:
		if tells, from, most = after, int64(was.to), lasted; d.repeats() {
			most = active * 3 / 2 // with more time between the two, one was lost
		}
		if was.from > 0 { // the second one alone says nothing: with two monitors, a flow has two records with one start
			d.hit()
			d.growth(rec.Bytes > was.bytes && rec.Packets > was.packets, after, at)
		}
	}
	if lasted-from > most || from >= lasted {
		if from = lasted - active; ends {
			from += active / 2 // it ended at some time after the last timeout
		}
		from = max(0, from)
	}
	if rec.Before = from; again && after > 0 || !again && !ends {
		size, kept := sample, int64(sampleKept)
		if d.repeats() {
			size, kept = r.long.most, 2*active
		}
		r.long.put(h, longRecord{from: uint32(from), to: uint32(lasted), ended: ends, bytes: rec.Bytes, packets: rec.Packets}, at, size, kept)
	}
	return tells
}

// ended says that a flow does not go on, as far as its record shows it: the router waited for the inactive timeout, or it says so.
func ended(rec *model.Record, note *decode.Note) bool {
	if note.Ended != 0 {
		return note.Ended != decode.ActiveTimeout
	}
	return rec.Exported-rec.End > 10_000
}

// hit notes a record with the start of the one before.
func (d *domain) hit() {
	if d.missed = 0; d.repeats() {
		return
	}
	if d.Repeats++; !d.repeats() {
		return
	}
	d.times, d.Timeouts, d.News = timeouts{}, [2]int64{}, true // until now its long flows looked like a long active timeout
	for m, c := range d.Minutes {
		for _, of := range []int64{m - 1, m} { // the bytes of an old flow belong to these two
			if x := d.Minutes[of]; c.Old && x != nil {
				x.Lack = max(x.Lack, lackStart)
			}
		}
	}
}

// miss notes a record that must have one before it, and has none. After a gap there are such records. When only they come for ten minutes, it is
// another router now, or somebody changed it.
func (d *domain) miss(at int64) {
	if d.missed++; d.missed == 1 {
		d.missedFrom = at
	}
	if d.missed >= 3 && at-d.missedFrom > max(10*minute, 3*d.active()) {
		d.Repeats = 0
	}
}

// growth looks for a router that sends the amounts of the whole flow in each record, against the standard: they only grow, and flo would count
// them again and again. In a record with right amounts they are larger than in the one before in half of the cases at most, and a fall sets the
// count back to 0. So 40 in a row come by chance once in 10^12 times. With ten such records a minute, that is once in 200,000 years for a router.
// The 40 also have to come over five timeouts: a router with thousands of such records a second would need a million in a row.
func (d *domain) growth(grew bool, after, at int64) {
	if !grew {
		d.Grown, d.Totals = 0, false
		return
	}
	if d.Grown++; d.Grown == 1 {
		d.GrownFrom = at - 2*after // the record before had too much, too
	}
	if d.Totals || d.Grown < sureTotal || at-d.GrownFrom < 5*d.active() {
		return
	}
	d.Totals = true
	for m, c := range d.Minutes { // it did so before, too
		if m >= d.GrownFrom/minute {
			c.Lack = max(c.Lack, lackTotals)
		}
	}
}
