package exporter

import "hash/maphash"

// remembered is how many packets of a router flo knows again. A copy comes within moments of the first one.
const remembered = 2048

// copies finds packets that came before. The hash is over the whole packet, so router, domain, sequence number, export
// time and content are all the same. The sequence number alone is not enough (docs/design/counting.md).
type copies struct {
	seed maphash.Seed
	have map[uint64]struct{}
	ring []uint64
	next int
}

func newCopies() copies {
	return copies{seed: maphash.MakeSeed(), have: map[uint64]struct{}{}}
}

func (c *copies) seen(b []byte) bool {
	h := maphash.Bytes(c.seed, b)
	if _, had := c.have[h]; had {
		return true
	}
	c.have[h] = struct{}{}
	if len(c.ring) < remembered {
		c.ring = append(c.ring, h)
		return false
	}
	delete(c.have, c.ring[c.next])
	c.ring[c.next] = h
	c.next = (c.next + 1) % remembered
	return false
}
