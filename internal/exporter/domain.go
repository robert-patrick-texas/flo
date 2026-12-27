package exporter

import (
	"math"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// kept is how many closed minutes can still be corrected: a silence that is known after 3 minutes, a template that came
// after its data, a late packet, and an interface that is not metered, which is sure after 10 minutes.
const (
	kept   = 12
	silent = 3 // minutes without a packet
	minute = 60_000
	day    = 24 * 60 // minutes
	meanOf = 64      // packets that the mean of their records is of
)

// counts are the measures of one minute.
type counts struct {
	Seen        bool      `json:"seen,omitempty"` // a packet of any kind
	Packets     uint64    `json:"packets,omitempty"`
	Records     uint64    `json:"records,omitempty"`
	LostPackets uint64    `json:"lost_packets,omitempty"`
	LostRecords uint64    `json:"lost_records,omitempty"`
	Unpriced    uint64    `json:"unpriced,omitempty"` // of LostPackets, in NetFlow v9: nobody knows yet how many records a packet has
	Copies      uint64    `json:"copies,omitempty"`
	Late        uint64    `json:"late,omitempty"`
	NoTemplate  uint64    `json:"no_template,omitempty"`
	BadTime     uint64    `json:"bad_time,omitempty"`
	Broken      uint64    `json:"broken,omitempty"`
	NotStored   uint64    `json:"not_stored,omitempty"`
	NotSet      uint64    `json:"not_set,omitempty"`
	Extra       uint64    `json:"extra,omitempty"`
	Tens        [6]uint32 `json:"tens"` // records in each 10 seconds
	Clock       int64     `json:"clock,omitempty"`
	Sampling    uint32    `json:"sampling,omitempty"`
}

// domain is one observation domain of a router, such as a line card.
type domain struct {
	ID       uint32             `json:"id"`
	Version  uint16             `json:"version"`
	First    int64              `json:"first"` // ms
	Last     int64              `json:"last"`
	Streams  []*stream          `json:"streams"`
	Mean     float64            `json:"mean"`    // records in a packet with flows. 0: not known yet
	Counted  float64            `json:"counted"` // packets in Mean, meanOf at most
	Part     float64            `json:"part"`    // of a lost record: what the last rounding of LostRecords left
	Size     float64            `json:"size"`    // bytes of a record
	Pause    float64            `json:"pause"`   // ms between two packets
	Minutes  map[int64]*counts  `json:"minutes"`
	Samplers map[string]sampler `json:"samplers"`
	Sampling uint32             `json:"sampling"`
	Egress   bool               `json:"egress"`
	ClockOff bool               `json:"clock_off"`
	Clocks   []int64            `json:"clocks"`  // of the last packets
	Lows     map[int64]int64    `json:"lows"`    // the smallest measure of the clock in each of the last minutes
	Behind   int64              `json:"behind"`  // how far its clock is behind, in ms
	OneWay   bool               `json:"one_way"` // its records also have the way back, which flo does not read
	Options  []string           `json:"options"`
	Timeouts [2]int64           `json:"timeouts"` // active and inactive in ms, as last given out
	Away     bool               `json:"away"`     // it was silent before flod began to measure
	Silent   bool               `json:"silent"`   // while others of the router send
	Twice    bool               `json:"twice"`    // another exporter of the router sends the same records
	Told     int64              `json:"-"`        // minute in which its state was last given out
	News     bool               `json:"-"`

	times timeouts
	sent  map[int64]model.RouterMinute
}

func newDomain(id uint32, version uint16, at int64) *domain {
	return &domain{ID: id, Version: version, First: at, Last: at, Size: 60, News: true}
}

// again gives the domain to another box: only what is measured stays.
func (d *domain) again() *domain {
	n := newDomain(d.ID, d.Version, d.First)
	n.Last, n.Minutes, n.sent = d.Last, d.Minutes, d.sent
	return n
}

// at gives the measures of the minute that a time in ms falls in.
func (d *domain) at(ms int64) *counts {
	if d.Minutes == nil {
		d.Minutes = map[int64]*counts{}
	}
	m := ms / minute
	c := d.Minutes[m]
	if c == nil {
		c = new(counts)
		d.Minutes[m] = c
	}
	return c
}

// usual is the number of records that so many bytes hold, 1 at least.
func (d *domain) usual(bytes int) uint64 {
	if bytes == 0 {
		return 0
	}
	return uint64(max(1, math.Round(float64(bytes)/d.Size)))
}

// lose counts what is missing. After a long silence it belongs to the minutes of the silence, by their length: else the
// first minute after it would look as if nearly nothing had come. oldest gives the minute that can still say so.
func (d *domain) lose(from, to int64, n uint32, v9 bool, oldest func(m int64) int64) {
	records := float64(n)
	if v9 { // one packet at a time is lost, of 1.4 records or so: without the part, each would be rounded down
		records = records*d.Mean + d.Part
		d.Part = records - math.Floor(records)
		records = math.Floor(records)
	}
	add := func(m int64, share float64, left *[2]uint64) {
		c := d.at(oldest(m) * minute)
		p, r := min(left[0], uint64(math.Round(float64(n)*share))), min(left[1], uint64(math.Round(records*share)))
		if v9 {
			c.LostPackets += p
			if d.Mean == 0 {
				c.Unpriced += p
			}
		}
		c.LostRecords += r
		left[0], left[1] = left[0]-p, left[1]-r
	}
	left := [2]uint64{uint64(n), uint64(math.Round(records))}
	if to-from <= longSilence {
		add(to/minute, 1, &left)
		return
	}
	// The router was quiet for a moment before it went, and after it came back: that is no loss.
	usual := int64(min(3*d.Pause, 10_000))
	from, to = from+usual, to-usual
	for t := from; t < to; {
		end := min((t/minute+1)*minute, to)
		add(t/minute, float64(end-t)/float64(to-from), &left)
		t = end
	}
	add(from/minute+1, 1, &left) // what the rounding left: the first minute of the silence
}

// unlose takes back what a late packet brought. In NetFlow v9 it takes the same part of the records as of the packets: so
// nothing is left when no packet is missing.
func (d *domain) unlose(n uint32, m int64, v9 bool) {
	c := d.Minutes[m]
	if c == nil || n == 0 {
		return
	}
	if !v9 {
		c.LostRecords -= min(c.LostRecords, uint64(n))
		return
	}
	if back := min(c.LostPackets, uint64(n)); back > 0 {
		c.LostRecords -= uint64(math.Round(float64(c.LostRecords) * float64(back) / float64(c.LostPackets)))
		c.LostPackets -= back
		c.Unpriced -= min(c.Unpriced, back)
	}
}

// count adds a packet to the usual number of records. The first one also says what the packets before it had that were
// lost while flo could read none. A packet with only templates or options is left out: nobody knows what a lost packet
// held, so flo takes it as one with flows. The coverage may then be a little too low, and is never too high.
func (d *domain) count(records int) {
	if records == 0 {
		return
	}
	if d.Mean > 0 {
		d.Counted = min(d.Counted+1, meanOf) // the first packets weigh the same, so that one of them does not rule the mean
		d.Mean += (float64(records) - d.Mean) / d.Counted
		return
	}
	d.Mean, d.Counted = float64(records), 1
	for _, c := range d.Minutes {
		c.LostRecords += uint64(math.Round(float64(c.Unpriced) * d.Mean))
		c.Unpriced = 0
	}
}

const (
	clockStep = 2000 // ms: a packet has the full second in which the router sent it, and it can be late. What is further off is another clock
	lowKept   = 5    // minutes
)

// measureClock keeps how far the router's clock is behind: the smallest measure of the last minutes. The delay of a packet only adds
// to it, and so does the part of a second that the header leaves out. So one late packet moves the time of no record. When the middle one
// of the last 5 packets is far from it, the router has another clock.
func (d *domain) measureClock(ms, m int64) int64 {
	if len(d.Clocks) == 5 {
		d.Clocks = d.Clocks[1:]
	}
	d.Clocks = append(d.Clocks, ms)
	s := slices.Sorted(slices.Values(d.Clocks))
	off := func(x int64) bool { return max(x-d.Behind, d.Behind-x) > clockStep }
	if middle := s[(len(s)-1)/2]; len(s) == 1 || off(middle) {
		d.Lows, ms = nil, middle
	} else if off(ms) {
		return d.Behind
	}
	if d.Lows == nil {
		d.Lows = map[int64]int64{}
	}
	if low, had := d.Lows[m]; !had || ms < low {
		d.Lows[m] = ms
	}
	d.Behind = d.Lows[m]
	for k, low := range d.Lows {
		if k <= m-lowKept || k > m {
			delete(d.Lows, k)
			continue
		}
		d.Behind = min(d.Behind, low)
	}
	return d.Behind
}

// reporting says whether the domain was there in a minute. closed is the newest full minute, and begin the first one that
// flod measured. A minute without a packet is quiet until there are 3 in a row: then all of them were silent. What was
// silent before the begin stays so until its first packet.
func (d *domain) reporting(m, closed, begin int64) bool {
	seen := func(m int64) bool { c := d.Minutes[m]; return c != nil && c.Seen }
	if seen(m) {
		return true
	}
	from, to := m, m
	for from > begin && from > m-silent && !seen(from-1) {
		from--
	}
	for to < closed && to < m+silent && !seen(to+1) {
		to++
	}
	return to-from+1 < silent && !(d.Away && from == begin)
}

// row gives the measures of one minute.
func (d *domain) row(m, closed, begin int64) model.RouterMinute {
	c := d.Minutes[m]
	if c == nil {
		c = &counts{Clock: d.Behind, Sampling: d.Sampling}
	}
	sampling := c.Sampling
	if sampling == 0 {
		sampling = d.Sampling // it said so later, and it held then too
	}
	return model.RouterMinute{Time: m * 60, Domain: d.ID, Reporting: d.reporting(m, closed, begin), Packets: c.Packets, Records: c.Records,
		LostPackets: c.LostPackets, LostRecords: c.LostRecords, Copies: c.Copies, Late: c.Late, NoTemplate: c.NoTemplate, BadTime: c.BadTime,
		Broken: c.Broken, NotStored: c.NotStored, NotSet: c.NotSet, Extra: c.Extra, Peak10s: slices.Max(c.Tens[:]), ClockMs: c.Clock, Sampling: sampling}
}
