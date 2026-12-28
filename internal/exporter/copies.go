package exporter

import (
	"hash/maphash"
	"net/netip"

	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	packetsKept = 5 * minute // as long as a packet can come late
	mostPackets = 1024
	recordsKept = 15_000  // ms, and up to twice as long. A router can empty its cache to one exporter first, and then to the other
	mostRecords = 1 << 17 // 8,000 a second for so long: the busiest router takes some 15 MB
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

// origin is where a record came from, and when the flow and the router began, in the low 32 bits of the ms: it has to be small, for there
// are many. In NetFlow v9 each packet gives the two times up to a second later or earlier, and the time between them is exact.
type origin struct {
	start, boot, domain uint32
	port                uint16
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

// record says whether the router sent this record before, and from which domain. boot is when the router started, 0: not known. In one
// cache a flow is there once: so a record with exactly the same times, amounts and ends is the same traffic.
func (c *copies) record(r *model.Record, domain uint32, port uint16, boot, at int64) (other uint32, twice bool) {
	if r.Start == 0 {
		return 0, false // without a time, two records can look the same
	}
	x := origin{uint32(r.Start), uint32(boot), domain, port}
	h := maphash.Comparable(c.seed, struct {
		src, dst         netip.Addr
		srcPort, dstPort uint16
		protocol, dscp   uint8
		vrf              uint32
		leaving          bool
		in, out          uint32
		bytes, packets   uint64
		lasted           int64
	}{r.Src, r.Dst, r.SrcPort, r.DstPort, r.Protocol, r.DSCP, r.VRF, r.Leaving, r.InIf, r.OutIf, r.Bytes, r.Packets, r.End - r.Start})
	if had, is := c.records.get(h); is {
		apart := int32(x.start - had.start)
		if had.domain == domain && had.port == port {
			twice = apart == 0 || x.start-x.boot == had.start-had.boot
		} else {
			twice = max(apart, -apart) <= 2000
		}
		if twice {
			return had.domain, true
		} // else the same again, later
	}
	c.records.put(h, x, at)
	return 0, false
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
