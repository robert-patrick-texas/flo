package exporter

import "github.com/robert-patrick-texas/flo/internal/decode"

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
	Holes  []hole `json:"-"`
	Old    uint32 `json:"old,omitempty"` // Next before the counter began again

	// Of the packet before, in IPFIX: records that could not be read. The next packet says how many they were.
	Broken uint32 `json:"broken,omitempty"`
	Waits  uint32 `json:"waits,omitempty"`
	Most   uint32 `json:"most,omitempty"`
}

// hole is what is missing between two packets. A late packet fills it.
type hole struct {
	from, to uint32 // to is the first one that is there
	minute   int64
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

// see takes a packet with n data records. idle is the time since the one before, in ms.
func (s *sequence) see(h *decode.Header, n uint32, idle, minute int64) verdict {
	step := n
	if h.Version == decode.V9 {
		step = 1
	}
	d := int32(h.Sequence - s.Next)
	v := verdict{}
	switch {
	case !s.On:
		s.On = true
	case h.Version == decode.V9 && h.Exported > s.Newest && rebooted(s.Uptime, h.Uptime):
		v.order = restarted
	case d == 0 && n == 0 && s.Broken+s.Waits > 0:
		s.Newest = max(s.Newest, h.Exported)
		return verdict{order: aside}
	case d > 0 && s.Old > 0 && h.Exported < s.Newest && h.Sequence-s.Old+onTheWay < 2*onTheWay:
		v.order = late // from before the restart
		v.filled, v.minute = s.fill(h.Sequence, step, minute)
		return v
	case d > 0 && int64(d) > s.farthest(h.Sequence, idle):
		v.order = restarted
	case d > 0:
		v = s.gap(uint32(d))
		if v.lost > 0 && idle <= longSilence {
			s.dig(hole{from: h.Sequence - v.lost, to: h.Sequence, minute: minute})
		}
	case d < 0:
		if v.filled, v.minute = s.fill(h.Sequence, step, minute); v.filled > 0 || h.Exported <= s.Newest {
			v.order = late
			return v
		}
		// A router that counts its records in another way steps back a little again and again: that is no restart.
		if h.Version == decode.V9 || h.Sequence == 0 || d < -farBack {
			v.order = restarted
		}
	}
	if v.order == restarted {
		s.Old = s.Next
	}
	s.Next, s.Newest, s.Uptime = h.Sequence+step, h.Exported, h.Uptime
	s.Broken, s.Waits, s.Most = 0, 0, 0
	return v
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
	if len(s.Holes) == maxHoles {
		s.Holes = s.Holes[1:]
	}
	s.Holes = append(s.Holes, h)
}

// fill takes the numbers of a late packet out of the hole that holds them.
func (s *sequence) fill(from, n uint32, minute int64) (filled uint32, of int64) {
	for i, h := range s.Holes {
		if from-h.from >= h.to-h.from {
			continue // not in this one. The subtraction also holds when the counter begins again
		}
		n = min(n, h.to-from)
		s.Holes = append(s.Holes[:i:i], s.Holes[i+1:]...)
		if minute-h.minute > holeKept {
			return 0, h.minute
		}
		for _, rest := range []hole{{h.from, from, h.minute}, {from + n, h.to, h.minute}} {
			if rest.from != rest.to {
				s.dig(rest)
			}
		}
		return n, h.minute
	}
	return 0, 0
}
