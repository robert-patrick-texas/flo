package exporter

import "github.com/robert-patrick-texas/flo/internal/decode"

const (
	maxHoles    = 64
	holeKept    = 5         // minutes that a missing packet can still come late
	perSecond   = 2_000_000 // more than any router sends: a larger jump is a counter that began again
	farBack     = 10_000
	longSilence = 60_000 // ms. After it, what is missing belongs to the time of the silence
)

// sequence follows the counter of one domain. NetFlow v9 counts packets, and IPFIX counts data records (R-01).
type sequence struct {
	On     bool    `json:"on"`
	Next   uint32  `json:"next"`   // what the next packet should say
	Newest int64   `json:"newest"` // export time of the newest packet, in ms
	Uptime uint32  `json:"uptime"`
	Mean   float64 `json:"mean"` // records in a packet
	Holes  []hole  `json:"-"`

	// Of the packet before, in IPFIX: records that could not be read. The next packet says how many they were.
	broken, waits, most uint32
}

// hole is what is missing between two packets. A late packet fills it.
type hole struct {
	from, to uint32 // to is the first one that is there
	minute   int64
	each     float64 // records for each number: in NetFlow v9, the usual number in a packet
}

type order uint8

const (
	inOrder order = iota
	late
	restarted
)

// verdict is what one packet says about those before it.
type verdict struct {
	order  order
	lost   uint32 // numbers that are missing before it
	waited uint32 // IPFIX: how many records of the packet before wait for a template
	exact  bool   // waited is known
	filled uint32 // late: numbers that are no longer missing
	hole   hole   // and what was said of them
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
	case d > 0 && int64(d) > (idle/1000+10)*perSecond:
		v.order = restarted
	case d > 0:
		v = s.gap(uint32(d))
		if v.lost > 0 && idle <= longSilence {
			s.dig(hole{from: h.Sequence - v.lost, to: h.Sequence, minute: minute, each: s.each(h.Version)})
		}
	case d < 0:
		if v.filled, v.hole = s.fill(h.Sequence, step, minute); v.filled > 0 || h.Exported <= s.Newest {
			v.order = late
			return v
		}
		// A router that counts its records in another way steps back a little again and again: that is no restart.
		if h.Version == decode.V9 || h.Sequence == 0 || d < -farBack {
			v.order = restarted
		}
	}
	if v.order == restarted {
		s.Holes = nil
	}
	s.Next, s.Newest, s.Uptime = h.Sequence+step, h.Exported, h.Uptime
	s.broken, s.waits, s.most = 0, 0, 0
	return v
}

// gap says how much of a jump is loss. In IPFIX the records that flo could not read stand in it too.
func (s *sequence) gap(d uint32) verdict {
	if s.most > 0 && d <= s.most {
		return verdict{waited: d - min(d, s.broken), exact: true}
	}
	return verdict{lost: d - min(d, s.broken+s.waits)}
}

func (s *sequence) each(version uint16) float64 {
	if version == decode.V9 {
		return s.Mean
	}
	return 1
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
func (s *sequence) fill(from, n uint32, minute int64) (uint32, hole) {
	for i, h := range s.Holes {
		if from-h.from >= h.to-h.from {
			continue // not in this one. The subtraction also holds when the counter begins again
		}
		n = min(n, h.to-from)
		s.Holes = append(s.Holes[:i:i], s.Holes[i+1:]...)
		if minute-h.minute > holeKept {
			return 0, h
		}
		for _, rest := range []hole{{h.from, from, h.minute, h.each}, {from + n, h.to, h.minute, h.each}} {
			if rest.from != rest.to {
				s.dig(rest)
			}
		}
		return n, h
	}
	return 0, hole{}
}

// count adds a packet to the usual number of records.
func (s *sequence) count(records int) {
	if s.Mean == 0 {
		s.Mean = float64(records)
		return
	}
	s.Mean += (float64(records) - s.Mean) / 64
}
