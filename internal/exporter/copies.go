package exporter

import (
	"crypto/sha256"
	"encoding/binary"
	"hash/maphash"
	"net/netip"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// remembered is how many packets of a router flo knows again, and how many records. A copy comes within moments of the first one.
const remembered = 2048

// copies finds packets that came before. The hash is over the whole packet, so router, domain, sequence number, export
// time and content are all the same. The sequence number alone is not enough (docs/design/counting.md).
//
// It also finds records that a second exporter of the router sends: its packets have another domain or port, and numbers of
// their own.
type copies struct {
	seed    maphash.Seed
	packets recent[struct{}] // by a hash that lives through a clean stop of flod: the copy can come after it
	records recent[origin]
}

// origin is where a record came from, and when it began. In NetFlow v9 that time differs by up to a second between two packets.
type origin struct {
	domain uint32
	port   uint16
	start  int64
}

func newCopies() copies {
	return copies{maphash.MakeSeed(), recent[struct{}]{have: map[uint64]struct{}{}}, recent[origin]{have: map[uint64]origin{}}}
}

func (c *copies) seen(b []byte) bool {
	h := sha256.Sum256(b)
	_, had := c.packets.keep(binary.LittleEndian.Uint64(h[:]), struct{}{})
	return had
}

// record says whether another exporter of the router sent this record, and from which domain.
func (c *copies) record(r *model.Record, domain uint32, port uint16) (other uint32, twice bool) {
	if r.Start == 0 {
		return 0, false // without a time, two records can look the same
	}
	x := origin{domain, port, r.Start}
	h := maphash.Comparable(c.seed, struct {
		src, dst         netip.Addr
		srcPort, dstPort uint16
		protocol         uint8
		leaving          bool
		in, out          uint32
		bytes, packets   uint64
		lasted           int64
	}{r.Src, r.Dst, r.SrcPort, r.DstPort, r.Protocol, r.Leaving, r.InIf, r.OutIf, r.Bytes, r.Packets, r.End - r.Start})
	had, is := c.records.keep(h, x)
	if is && max(had.start-x.start, x.start-had.start) > 2000 { // the same again, later
		c.records.have[h] = x
		return 0, false
	}
	return had.domain, is && (had.domain != domain || had.port != port)
}

// recent holds what came last, by its hash.
type recent[V any] struct {
	have map[uint64]V
	ring []uint64
	next int
}

// hashes gives those of all values, the oldest first.
func (c *recent[V]) hashes() []uint64 { return slices.Concat(c.ring[c.next:], c.ring[:c.next]) }

// keep adds a value, or gives the one that is there.
func (c *recent[V]) keep(h uint64, v V) (had V, is bool) {
	if had, is = c.have[h]; is {
		return had, true
	}
	c.have[h] = v
	if len(c.ring) < remembered {
		c.ring = append(c.ring, h)
		return had, false
	}
	delete(c.have, c.ring[c.next])
	c.ring[c.next] = h
	c.next = (c.next + 1) % remembered
	return had, false
}
