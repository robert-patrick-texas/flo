package exporter

import (
	"hash/maphash"

	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	packetsKept = 5 * minute // as long as a packet can come late
	mostPackets = 1024
	recordsKept = 15_000  // ms, and up to twice as long. A router can empty its cache to one exporter first, and then to the other
	mostRecords = 1 << 19 // 30,000 a second for so long, in 35 MB
	aSecond     = 1000    // ms
	manySingles = 100     // records of a second or more that came once: so the router does not send twice
	sureTwice   = 10      // and so many that came twice
)

// copies finds packets that came before. The hash is over the whole packet, so router, domain, sequence number, export
// time and content are all the same. The sequence number alone is not enough (docs/design/counting.md).
//
// It also finds records that the router sends twice: from a second exporter, whose packets have another domain or port, or from a second
// monitor, by the same exporter. Both have numbers of their own.
type copies struct {
	seed    maphash.Seed
	packets recent[struct{}]
	records recent[origin]
}

// origin is where a record came from.
type origin struct {
	domain uint32
	port   uint16
}

func newCopies() copies {
	return copies{maphash.MakeSeed(), newRecent[struct{}](packetsKept, mostPackets), newRecent[origin](recordsKept, mostRecords)}
}

func (c *copies) seen(b []byte, at int64) bool {
	h := maphash.Bytes(c.seed, b)
	_, had := c.packets.get(h)
	if !had {
		c.packets.put(h, struct{}{}, at)
	}
	return had
}

// twice says whether the router sent this record before, and reports it. flow is the hash of its flow and start: with the same amounts and the
// same length it is the same traffic.
//
// But a router with several chips counts a flow on each of them. Two packets that arrive in the same ms can so make two records that look the
// same, and both count. That is common for a flow of a moment, and hardly happens to one of a second or more. So a double of a short flow is
// one only while those of the longer flows come twice too, or until flo has seen some of them.
func (r *Router) twice(d *domain, c *counts, rec *model.Record, flow uint64, port uint16, at int64) bool {
	if rec.Start == 0 {
		return false // without a time, two records can look the same
	}
	lasted := rec.End - rec.Start
	h := maphash.Comparable(r.copies.seed, [4]uint64{flow, rec.Bytes, rec.Packets, uint64(lasted)})
	had, is := r.copies.records.get(h)
	switch {
	case !is:
		r.copies.records.put(h, origin{d.ID, port}, at)
		if lasted >= aSecond {
			if d.Singles++; d.Singles >= manySingles {
				d.Doubles = 0
			}
		}
		return false
	case lasted >= aSecond:
		d.Singles, d.Doubles = 0, d.Doubles+1
	case d.Singles >= manySingles:
		return false
	}
	c.Twice++
	if other := r.domains[had.domain]; other != nil && other != d {
		c.Shared, other.at(at).Shared = c.Shared+1, other.at(at).Shared+1
	}
	if d.Doubles >= sureTwice {
		r.once(d, at, sentTwice)
		r.group.fault(faultTwice, "the router "+r.group.nameOf(r.id)+" sends the same flows twice, from two exporters or two monitors: flo counts each flow once. Remove one of the two from its settings")
	}
	return true
}

// echoes says that nearly all that a domain sent last came from another one too: nothing is missing without it.
func (d *domain) echoes() bool {
	all, shared := uint64(0), uint64(0)
	for m := d.Last/minute - silent + 1; m <= d.Last/minute; m++ {
		if c := d.Minutes[m]; c != nil {
			all, shared = all+c.Records+c.Broken+c.Twice, shared+c.Shared
		}
	}
	return shared > 0 && 20*shared >= 19*all
}

// recent holds what came last, by its hash: for some time, and up to twice as long.
type recent[V any] struct {
	now, before map[uint64]V
	since, life int64 // ms
	most        int   // in each half
}

func newRecent[V any](life int64, most int) recent[V] {
	return recent[V]{now: map[uint64]V{}, before: map[uint64]V{}, life: life, most: most}
}

func (c *recent[V]) get(h uint64) (v V, is bool) {
	if v, is = c.now[h]; !is {
		v, is = c.before[h]
	}
	return v, is
}

func (c *recent[V]) put(h uint64, v V, at int64) {
	if at-c.since > c.life || len(c.now) >= c.most {
		c.now, c.before, c.since = c.before, c.now, at
		clear(c.now)
	}
	c.now[h] = v
}
