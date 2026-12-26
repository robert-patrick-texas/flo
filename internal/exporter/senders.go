package exporter

import (
	"cmp"
	"net/netip"
	"slices"
	"sync"

	"github.com/robert-patrick-texas/flo/internal/decode"
	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	senderTemplates = 32          // that flo keeps for a sender which nobody has accepted yet
	senderDomains   = 8           // that it lists for one
	senderReads     = 100         // packets of one in a minute that flo looks into: the others only count
	senderKept      = 60 * minute // after its last packet
)

// senders are the addresses that send and are not registered. Their flows are dropped, and their templates kept: when
// an admin accepts one, its next flows can be read at once. Anybody can send here, so all of it has a limit.
type senders struct {
	mu    sync.Mutex
	limit int
	list  map[netip.Addr]*waitingSender
	count map[int64]uint64 // packets by minute, from everybody who is not registered
}

type waitingSender struct {
	decoder decode.Decoder
	packet  decode.Packet
	last    int64
	domains map[uint32]*senderDomain
}

type senderDomain struct {
	version uint16
	packets map[int64]uint64 // by minute
}

func newSenders(limit int) *senders {
	return &senders{limit: limit, list: map[netip.Addr]*waitingSender{}, count: map[int64]uint64{}}
}

func (s *senders) setLimit(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.limit = n
}

// see counts one packet. hidden is for a sender that an admin does not want in the list. version is that of a format which
// flo does not read: such a sender is in the list too. full says that the list has no place for this one.
func (s *senders) see(from netip.Addr, b []byte, at int64, hidden bool) (version uint16, full bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.count[at/minute]++
	h, _, err := decode.ReadHeader(b)
	if hidden {
		return 0, false
	}
	if err != nil {
		version = max(h.Version, 1)
	}
	w := s.list[from]
	if w == nil {
		if len(s.list) >= s.limit {
			return version, version == 0
		}
		w = &waitingSender{domains: map[uint32]*senderDomain{}}
		w.decoder.Templates.Limit, w.decoder.TemplatesOnly = senderTemplates, true
		s.list[from] = w
	}
	w.last = at
	d := w.domains[h.Domain]
	if d == nil {
		if len(w.domains) >= senderDomains {
			return version, false
		}
		d = &senderDomain{packets: map[int64]uint64{}}
		w.domains[h.Domain] = d
	}
	if err != nil && decode.Reads(d.version) { // one bad packet of a good sender
		return version, false
	}
	d.version = h.Version
	if d.packets[at/minute]++; err != nil || d.packets[at/minute] > senderReads {
		return version, false
	}
	_ = w.decoder.Decode(b, at, &w.packet) // the header is good, so there is no other error
	return 0, false
}

// accept takes a sender out of the list, and gives its templates.
func (s *senders) accept(from netip.Addr) []*decode.Template {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.list[from]
	if w == nil {
		return nil
	}
	delete(s.list, from)
	return w.decoder.Templates.List()
}

// minute gives the list for one minute, by address, and the number of all packets that were dropped in it. Senders that
// are gone for an hour leave the list, so that false ones make room.
func (s *senders) minute(m int64) (list []model.Sender, packets uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for a, w := range s.list {
		for id, d := range w.domains {
			if n := d.packets[m]; n > 0 {
				list = append(list, model.Sender{Time: m * 60, Address: a, Domain: id, Format: decode.FormatName(d.version), Packets: n})
			}
			for old := range d.packets {
				if old <= m {
					delete(d.packets, old)
				}
			}
		}
		if w.last < (m+1)*minute-senderKept {
			delete(s.list, a)
		}
	}
	packets = s.count[m]
	for old := range s.count {
		if old <= m {
			delete(s.count, old)
		}
	}
	slices.SortFunc(list, func(a, b model.Sender) int {
		return cmp.Or(a.Address.Compare(b.Address), cmp.Compare(a.Domain, b.Domain))
	})
	return list, packets
}
