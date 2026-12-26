package enrich

import (
	"encoding/binary"
	"hash/maphash"
	"sync"
	"time"

	"github.com/robert-patrick-texas/flo/internal/category"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Limits of the memory of recent conversations.
const (
	remembered = 1 << 22                       // conversations, each seen by one router: 128 MB
	forget     = int64(10 * time.Minute / 1e6) // in ms: after such a silence, the same ports are a new conversation
	perBucket  = 8
	locks      = 256
)

const (
	icmp   = 1
	tcp    = 6
	icmpV6 = 58

	flagSYN = 0x02
	flagACK = 0x10
)

// conversations remembers when each direction of a conversation began, as one router saw it. So the two times are of
// one clock. It has a fixed size: a new conversation takes the place of the one that was silent the longest among the few
// that share its bucket. Every worker uses it at once.
type conversations struct {
	seed    maphash.Seed
	buckets [][perBucket]conversation
	locks   [locks]struct {
		sync.Mutex
		_ [56]byte // each one on a cache line of its own
	}
}

// conversation has no pointer, so the garbage collector never reads the table.
type conversation struct {
	key   uint64   // a hash. 0: free
	began [2]int64 // of the direction from the lower end, and of the other one. 0: not seen
	last  int64
}

func newConversations(size int) *conversations {
	return &conversations{seed: maphash.MakeSeed(), buckets: make([][perBucket]conversation, max(1, size/perBucket))}
}

// initiator says which end of a record started the conversation (docs/design/components.md, "How flo decides who started
// it"): the direction that began first, as this router saw it. When it has seen only one, or both in the same
// millisecond, the ports say it. It is an estimate.
func (c *conversations) initiator(r *model.Record, dst model.Scope) model.Initiator {
	if dst == model.ScopeNone {
		return model.BySource // nobody answers from a multicast address
	}
	if !category.HasPorts(r.Protocol) && r.Protocol != icmp && r.Protocol != icmpV6 {
		return model.ByUnknown
	}
	mine, other := c.see(r)
	switch {
	case r.Protocol == tcp && r.TCPFlags&(flagSYN|flagACK) == flagSYN:
		return model.BySource // it asked, and never went on
	case mine != 0 && other != 0 && mine != other:
		if mine < other {
			return model.BySource
		}
		return model.ByDestination
	case r.Protocol == icmp || r.Protocol == icmpV6:
		return byMessage(r)
	}
	return byPorts(r.SrcPort, r.DstPort)
}

// see notes the start of a record and gives the starts of both directions, the own one first. 0: not known.
//
// A router sends a record of a long conversation each minute, and only the first one has the true start. So a TCP
// record without SYN gives no start. A router that sends no flags has 0 there, and is believed.
func (c *conversations) see(r *model.Record) (mine, other int64) {
	key, way := c.key(r)
	began, now := r.Start, r.Exported // by the clock of the router, never corrected: the correction can change in between
	isStart := r.Protocol != tcp || r.TCPFlags == 0 || r.TCPFlags&flagSYN != 0
	n := key % uint64(len(c.buckets))
	lock := &c.locks[n%locks]
	lock.Lock()
	defer lock.Unlock()
	bucket := &c.buckets[n]
	oldest := &bucket[0]
	for i := range bucket {
		x := &bucket[i]
		if x.key == key && now-x.last < forget {
			if isStart && (x.began[way] == 0 || began < x.began[way]) {
				x.began[way] = began
			}
			x.last = max(x.last, now)
			return x.began[way], x.began[1-way]
		}
		if x.key == key || x.last < oldest.last {
			oldest = x
		}
		if x.key == key {
			break // silent for too long: a new conversation in its place
		}
	}
	if !isStart {
		return 0, 0
	}
	*oldest = conversation{key: key, last: now}
	oldest.began[way] = began
	return began, 0
}

// key names the conversation of a record at its router, the same for both directions, and says which of the two it is.
func (c *conversations) key(r *model.Record) (key uint64, way int) {
	lowPort, highPort := r.SrcPort, r.DstPort
	if !category.HasPorts(r.Protocol) {
		lowPort, highPort = 0, 0
	}
	low, high := r.Src, r.Dst
	if d := low.Compare(high); d > 0 || d == 0 && lowPort > highPort {
		low, high, lowPort, highPort, way = high, low, highPort, lowPort, 1
	}
	var b [45]byte
	l, h := low.As16(), high.As16()
	copy(b[0:], l[:])
	copy(b[16:], h[:])
	binary.LittleEndian.PutUint16(b[32:], lowPort)
	binary.LittleEndian.PutUint16(b[34:], highPort)
	binary.LittleEndian.PutUint32(b[36:], r.Router)
	binary.LittleEndian.PutUint32(b[40:], r.VRF)
	b[44] = r.Protocol
	return max(1, maphash.Bytes(c.seed, b[:])), way
}

// byPorts takes the end with a service port as the server: a port below 1024, else one below the ports that hosts take
// for themselves.
func byPorts(src, dst uint16) model.Initiator {
	if src == 0 || dst == 0 {
		return model.ByUnknown // a later part of a packet that was cut has no ports
	}
	for _, limit := range []uint16{1024, 32768} {
		switch {
		case dst < limit && src >= limit:
			return model.BySource
		case src < limit && dst >= limit:
			return model.ByDestination
		}
	}
	return model.ByUnknown
}

// byMessage reads the type of an ICMP message: an echo request asks, and an echo reply answers. The IPv4 reply is type 0, which
// a router that sends no type has too.
func byMessage(r *model.Record) model.Initiator {
	switch kind := r.DstPort >> 8; {
	case r.Protocol == icmp && kind == 8, r.Protocol == icmpV6 && kind == 128:
		return model.BySource
	case r.Protocol == icmpV6 && kind == 129:
		return model.ByDestination
	}
	return model.ByUnknown
}
