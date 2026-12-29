package exporter

import (
	"math"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/decode"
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
	Seen        bool        `json:"seen,omitempty"` // a packet of any kind
	Packets     uint64      `json:"packets,omitempty"`
	Records     uint64      `json:"records,omitempty"`
	LostPackets uint64      `json:"lost_packets,omitempty"`
	LostRecords uint64      `json:"lost_records,omitempty"`
	Unpriced    uint64      `json:"unpriced,omitempty"` // of LostPackets, in NetFlow v9: nobody knows yet how many records a packet has
	Copies      uint64      `json:"copies,omitempty"`
	Late        uint64      `json:"late,omitempty"`
	NoTemplate  uint64      `json:"no_template,omitempty"`
	BadTime     uint64      `json:"bad_time,omitempty"`
	Broken      uint64      `json:"broken,omitempty"`
	NotStored   uint64      `json:"not_stored,omitempty"`
	NotSet      uint64      `json:"not_set,omitempty"`
	Extra       uint64      `json:"extra,omitempty"`
	NoInput     uint64      `json:"no_input,omitempty"` // of Records without Extra: with the input interface 0
	Out         uint64      `json:"out,omitempty"`      // records of an arrival that an answer can follow: counting.Rules.GoesOut
	Left        uint64      `json:"left,omitempty"`     // records that the router made as traffic left, whatever they lack
	Old         bool        `json:"old,omitempty"`      // a flow began long before, and flo did not know yet whether the router repeats the start
	Twice       uint64      `json:"twice,omitempty"`    // records that came before, and are left out
	Shared      uint64      `json:"shared,omitempty"`   // records that another domain of the router had too
	Boots       int         `json:"boots,omitempty"`    // how often the start time before the last one came back
	Both        bool        `json:"both,omitempty"`     // packets of this minute have more than one start time
	Unrated     []uint64    `json:"unrated,omitempty"`  // samplers that records named without a rate
	Lack        decode.Lack `json:"lack,omitempty"`     // what flo cannot count of the minute
	Tens        [6]uint32   `json:"tens"`               // records in each 10 seconds
	Clock       int64       `json:"clock,omitempty"`
	Sampling    uint32      `json:"sampling,omitempty"`
}

// domain is one observation domain of a router, such as a line card.
type domain struct {
	ID        uint32                `json:"id"`
	Version   uint16                `json:"version"`
	First     int64                 `json:"first"` // ms
	Last      int64                 `json:"last"`
	Streams   []*stream             `json:"streams"`
	Mean      float64               `json:"mean"`    // records in a packet with flows. 0: not known yet
	Counted   float64               `json:"counted"` // packets in Mean, meanOf at most
	Part      float64               `json:"part"`    // of a lost record: what the last rounding of LostRecords left
	Size      float64               `json:"size"`    // bytes of a record
	Pause     float64               `json:"pause"`   // ms between two packets
	Minutes   map[int64]*counts     `json:"minutes"`
	Samplers  map[string]sampler    `json:"samplers"`
	Sampling  uint32                `json:"sampling"`
	Egress    bool                  `json:"egress"`
	ClockOff  bool                  `json:"clock_off"`
	OffSince  int64                 `json:"off_since"` // when that began. 0: a person was told, or the clock is good
	Clocks    []int64               `json:"clocks"`    // of the last packets
	Lows      map[int64]int64       `json:"lows"`      // the best measure of the clock in each of the last minutes
	Behind    int64                 `json:"behind"`    // how far its clock is behind, in ms
	Steady    int64                 `json:"steady"`    // when a packet last had the clock of the ones before
	Jump      int64                 `json:"jump"`      // when the clock had jumped
	Dated     bool                  `json:"dated"`     // its records tell their times by its clock
	Lacked    map[decode.Lack]int64 `json:"lacked"`    // when each thing in lacks.go last showed, in ms
	Boots     [2]int64              `json:"boots"`     // the last two times at which it started, by NetFlow v9
	Options   []string              `json:"options"`
	Timeouts  [2]int64              `json:"timeouts"`   // active and inactive in ms, as last given out
	Away      bool                  `json:"away"`       // it was silent before flod began to measure
	Silent    bool                  `json:"silent"`     // while others of the router send
	Singles   int                   `json:"singles"`    // records of a second or more that came once, since the last double of one
	Doubles   int                   `json:"doubles"`    // and the doubles of such records
	Echo      bool                  `json:"echo"`       // nearly all that it sent last came from another domain, too
	Repeats   int                   `json:"repeats"`    // records of long flows with the start of the one before, sureRepeat at most
	Grown     int                   `json:"grown"`      // records of long flows in a row that had more than the one before
	GrownFrom int64                 `json:"grown_from"` // ms
	Totals    bool                  `json:"totals"`     // so each record has the amounts of the whole flow
	Longest   cuts                  `json:"longest"`
	Told      int64                 `json:"-"` // minute in which its state was last given out
	News      bool                  `json:"-"`

	times      timeouts
	missed     int // records in a row without the one that must be before them: see miss
	missedFrom int64
	sent       map[int64]model.RouterMinute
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

// heard notes a packet, and how long the router was quiet before it.
func (d *domain) heard(at int64) {
	idle := at - d.Last
	if d.quiet(idle); idle > longSilence {
		d.missed = 0 // what came before is too long ago
	}
	if d.Last = max(d.Last, at); idle >= 0 && idle <= longSilence {
		d.Pause += (float64(idle) - d.Pause) / 16
	}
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
	left := missing{uint64(n), uint64(math.Round(records))}
	if to-from <= longSilence {
		d.book(oldest(to/minute), left, v9)
		return
	}
	d.spread(from, to, left, v9, oldest)
}

// missing are packets, and the records in them.
type missing struct{ packets, records uint64 }

// book counts what is missing in a minute. The packets count in NetFlow v9 only.
func (d *domain) book(m int64, x missing, v9 bool) {
	c := d.at(m * minute)
	if v9 {
		c.LostPackets += x.packets
		if d.Mean == 0 {
			c.Unpriced += x.packets
		}
	}
	c.LostRecords += x.records
}

// quietFor is how long the router can be quiet without a loss: it was so before it went, and after it came back.
func (d *domain) quietFor() int64 { return int64(min(3*d.Pause, 10_000)) }

// usualPause is the longest time in ms between two packets of a router that did not go away.
func (d *domain) usualPause() int64 { return max(10_000, int64(2*d.Pause)) }

// spread gives the minutes of a silence what is missing, by their length.
func (d *domain) spread(from, to int64, all missing, v9 bool, oldest func(m int64) int64) {
	from, to = from+d.quietFor(), to-d.quietFor()
	left := all
	for t := from; t < to; {
		end := min((t/minute+1)*minute, to)
		share := float64(end-t) / float64(to-from)
		x := missing{min(left.packets, uint64(math.Round(float64(all.packets)*share))), min(left.records, uint64(math.Round(float64(all.records)*share)))}
		d.book(oldest(t/minute), x, v9)
		left.packets, left.records = left.packets-x.packets, left.records-x.records
		t = end
	}
	d.book(oldest(from/minute+1), left, v9) // what the rounding left: the first minute of the silence
}

// away books a time in which the router sent nothing, and after which its numbers began again: they do not say what is missing. flo
// takes it for what the router sends in such a time as a rule.
func (d *domain) away(from, to int64, oldest func(m int64) int64) {
	if quiet := to - from - 2*d.quietFor(); quiet > 0 && d.Mean > 0 {
		d.spread(from, to, missing{records: uint64(math.Ceil(d.rate(from) * float64(quiet)))}, false, oldest)
	}
}

// rate is how many records the router sent in a ms, in the minutes before a time.
func (d *domain) rate(before int64) float64 {
	from, n := max(d.First, (before/minute-2)*minute), uint64(0)
	for m := from / minute; m <= before/minute; m++ {
		if c := d.Minutes[m]; c != nil {
			n += c.Records + c.Broken + c.NoTemplate
		}
	}
	if n == 0 { // it is too long ago
		return d.Mean / max(1, d.Pause)
	}
	return float64(n) / float64(max(before-from, minute/6))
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
//
// The clock of the traffic is no clock: it stands until another router sends, up to a second too early. So with it the largest measure holds.
func (d *domain) measureClock(ms, at int64, traffic bool) int64 {
	m, before := at/minute, d.Behind
	best := func(a, b int64) int64 {
		if (a < b) != traffic {
			return a
		}
		return b
	}
	if len(d.Clocks) == 5 {
		d.Clocks = d.Clocks[1:]
	}
	d.Clocks = append(d.Clocks, ms)
	s := slices.Sorted(slices.Values(d.Clocks))
	off := func(x int64) bool { return max(x-d.Behind, d.Behind-x) > clockStep }
	if middle := s[(len(s)-1)/2]; len(s) == 1 || off(middle) {
		if d.Lows, ms = nil, middle; len(s) > 1 && !traffic && model.ClockIsOff(middle-before, false) {
			d.jumped(at, middle-before)
		}
	} else if off(ms) {
		return d.Behind
	}
	d.Steady = at
	if d.Lows == nil {
		d.Lows = map[int64]int64{}
	}
	if low, had := d.Lows[m]; had {
		ms = best(ms, low)
	}
	d.Lows[m], d.Behind = ms, ms
	for k, low := range d.Lows {
		if k <= m-lowKept || k > m {
			delete(d.Lows, k)
			continue
		}
		d.Behind = best(d.Behind, low)
	}
	return d.Behind
}

// jumped notes that the clock of the router jumped, by how many ms back. Its records can have the start by the old clock, and the end by the new
// one. So nobody knows the times of those that go out until the longest flow of before is over, nor what the minutes before have of them. The first
// packets after a jump back looked late, so theirs went to minutes that are as far back.
func (d *domain) jumped(at, back int64) {
	if d.Jump = at; !d.Dated {
		return
	}
	d.times = timeouts{} // the first packets by the new clock told wrong times
	for _, by := range []int64{0, max(0, back)} {
		for m := max(d.First, min(d.Steady, at)-d.across()-by) / minute; m <= (at-by)/minute; m++ {
			c := d.at(m * minute)
			c.Lack = max(c.Lack, lackClock)
		}
	}
}

// across is how long before its export a flow can begin, in ms: the active timeout, and the inactive one, which waits for its end.
func (d *domain) across() int64 { return d.active() + max(20_000, d.Timeouts[1]+5000) }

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
func (d *domain) row(m, closed, begin int64) (model.RouterMinute, *counts) {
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
		Broken: c.Broken, NotStored: c.NotStored, NotSet: c.NotSet, Extra: c.Extra, Peak10s: slices.Max(c.Tens[:]), ClockMs: c.Clock, Sampling: sampling}, c
}
