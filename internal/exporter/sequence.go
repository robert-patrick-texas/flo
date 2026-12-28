package exporter

import (
	"slices"

	"github.com/robert-patrick-texas/flo/internal/decode"
)

const (
	maxHoles    = 64
	holeKept    = 5         // minutes that a missing packet can still come late
	perSecond   = 2_000_000 // more than any router sends: a larger jump is a counter that began again
	pastEnd     = 100_000   // the same for a jump over the end of the counter: a router that boots looks like one too
	farBack     = 10_000
	onTheWay    = 1000   // numbers around the last one before a restart: a packet with one of them can come after it
	longSilence = 60_000 // ms. After it, what is missing belongs to the time of the silence
)

// sequence follows one counter. NetFlow v9 counts packets, and IPFIX counts data records (R-01).
type sequence struct {
	On     bool   `json:"on"`
	Next   uint32 `json:"next"`   // what the next packet should say
	Newest int64  `json:"newest"` // export time of the newest packet, in ms
	Uptime uint32 `json:"uptime"`
	Holes  []hole `json:"holes,omitempty"`
	Old    uint32 `json:"old,omitempty"` // Next before the counter began again

	// Of the packet before, in IPFIX: records that could not be read. The next packet says how many they were.
	Broken uint32 `json:"broken,omitempty"`
	Waits  uint32 `json:"waits,omitempty"`
	Most   uint32 `json:"most,omitempty"`
}

// hole is what is missing between two packets. A late packet fills it.
type hole struct {
	From   uint32 `json:"from"`
	To     uint32 `json:"to"` // the first one that is there
	Minute int64  `json:"minute"`
}

type order uint8

const (
	inOrder order = iota
	late
	restarted
	aside // it counts no record, and has the number of the packet before, whose records wait. So it says nothing of them
)

// verdict is what one packet says about those before it.
type verdict struct {
	order  order
	lost   uint32 // numbers that are missing before it
	waited uint32 // IPFIX: how many records of the packet before wait for a template
	exact  bool   // waited is known
	filled uint32 // late: numbers that are no longer missing
	minute int64  // and the minute that they were missing in
}

// see takes a packet with n data records. idle is the time since the one before, and usual the longest usual one, in ms.
func (s *sequence) see(h *decode.Header, n uint32, idle, usual, minute int64) verdict {
	step := n
	if h.Version == decode.V9 {
		step = 1
	}
	d := int32(h.Sequence - s.Next)
	v := verdict{}
	switch {
	case !s.On:
		s.On = true
	case s.restarts(h, idle, usual):
		v.order = restarted
	case d == 0 && n == 0 && s.Broken+s.Waits > 0:
		s.Newest = max(s.Newest, h.Exported)
		return verdict{order: aside}
	case d > 0 && s.fromBefore(h):
		v.order = late
		v.filled, v.minute = s.fill(h.Sequence, step, minute)
		return v
	case d > 0:
		v = s.gap(uint32(d))
		if v.lost > 0 && idle <= longSilence {
			s.dig(hole{h.Sequence - v.lost, h.Sequence, minute})
		}
	case d < 0:
		if v.filled, v.minute = s.fill(h.Sequence, step, minute); v.filled > 0 || h.Exported <= s.Newest {
			v.order = late
			return v
		}
	}
	if v.order == restarted {
		s.Old = s.Next
	}
	s.Next, s.Newest, s.Uptime = h.Sequence+step, h.Exported, h.Uptime
	s.Broken, s.Waits, s.Most = 0, 0, 0
	return v
}

// restarts says whether the counter began again with a packet. The header alone tells it, so the packet can be read after.
func (s *sequence) restarts(h *decode.Header, idle, usual int64) bool {
	d, away := int32(h.Sequence-s.Next), idle > usual
	newer := h.Exported > s.Newest || away // a router that boots can have an old clock until NTP has it
	switch v9 := h.Version == decode.V9; {
	case !s.On:
		return false
	case v9 && newer && rebooted(s.Uptime, h.Uptime):
		return true
	case d > 0:
		return !s.fromBefore(h) && int64(d) > s.farthest(h.Sequence, idle)
	default:
		// A router that counts its records in another way steps back a little again and again: that is no restart. But one that boots is away for
		// a while, and its first packets often do not arrive.
		return d < 0 && newer && s.hole(h.Sequence) < 0 && (v9 || h.Sequence == 0 || d < -farBack || away)
	}
}

// fromBefore says that a packet with a number ahead was sent before the counter began again.
func (s *sequence) fromBefore(h *decode.Header) bool {
	return s.Old > 0 && h.Exported < s.Newest && h.Sequence-s.Old+onTheWay < 2*onTheWay
}

// farthest is the largest jump to a number that can be loss, after an idle time in ms.
func (s *sequence) farthest(to uint32, idle int64) int64 {
	if to < s.Next {
		return (idle/1000 + 10) * pastEnd
	}
	return (idle/1000 + 10) * perSecond
}

// gap says how much of a jump is loss. In IPFIX the records that flo could not read stand in it too.
func (s *sequence) gap(d uint32) verdict {
	d -= min(d, s.Broken)
	if s.Most > s.Broken && d <= s.Most-s.Broken {
		return verdict{waited: d, exact: true}
	}
	waited := min(d, s.Waits)
	return verdict{lost: d - waited, waited: waited, exact: waited > 0}
}

// rebooted compares the uptime of two packets. The counter also begins again by itself, after 49 days.
func rebooted(before, now uint32) bool {
	const nearly = 1<<32 - 600_000
	return now < before && !(before > nearly && now < 600_000)
}

func (s *sequence) dig(h hole) {
	s.Holes = slices.DeleteFunc(s.Holes, func(x hole) bool { return h.Minute-x.Minute > holeKept }) // each save writes them
	if len(s.Holes) == maxHoles {
		s.Holes = s.Holes[1:]
	}
	s.Holes = append(s.Holes, h)
}

// hole finds the one that a number is missing in, or gives -1. The subtraction also holds when the counter begins again.
func (s *sequence) hole(number uint32) int {
	return slices.IndexFunc(s.Holes, func(h hole) bool { return number-h.From < h.To-h.From })
}

// fill takes the numbers of a late packet out of the hole that holds them.
func (s *sequence) fill(from, n uint32, minute int64) (filled uint32, of int64) {
	i := s.hole(from)
	if i < 0 {
		return 0, 0
	}
	h := s.Holes[i]
	n = min(n, h.To-from)
	s.Holes = append(s.Holes[:i:i], s.Holes[i+1:]...)
	if minute-h.Minute > holeKept {
		return 0, h.Minute
	}
	for _, rest := range []hole{{h.From, from, h.Minute}, {from + n, h.To, h.Minute}} {
		if rest.From != rest.To {
			s.dig(rest)
		}
	}
	return n, h.Minute
}
