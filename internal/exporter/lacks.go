package exporter

import (
	"slices"

	"github.com/robert-patrick-texas/flo/internal/decode"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Here stands all that flo cannot count as a router sends it (D-34 in docs/DECISIONS.md). For each case flo does the same three things: the
// records count as Broken, so that no total looks complete; the page of the router gets one event; and that says what to change.
// docs/operations/routers.md has the list for people. The first ones are those of the decoder, which sees them in one record. The others show
// in what a router does over some minutes. When two of them hold for a minute, the later one takes more.
const (
	lackInputs   = decode.LackBack + 1 + iota // most records have the input interface 0
	lackOrigins                               // most records of what leaves have it, and the settings ask for those
	lackStart                                 // each record has the start of the whole flow, and flo did not know it yet. That is no fault of the router
	lackClock                                 // the clock of the router jumped
	lackTotals                                // each record of a long flow has the amounts of all of it
	lackIdentity                              // two routers send from one address
	lackRate                                  // records name a sampler, and nothing says its rate
	lackTimeout                               // long transfers come too late. The query layer says of each period whether that matters
	sentTwice                                 // no lack: flo counts each record once
	arrivesToo                                // nor this one: see compare
	muteLAN                                   // nor this: nobody can say how much is missing, or whether anything is
	allLacks
)

var lackWords = [allLacks]string{
	decode.LackAddress: "Records of the router do not have both full addresses, so flo cannot store them: have it send the source and the destination address of each flow.",
	decode.LackInput:   "Records of the router have no input interface or no bytes. flo stores them and cannot count them: have it send both.",
	decode.LackPackets: "Records of the router do not say how many packets they are of. flo stores them and cannot count them: have it send the packets (field 2).",
	decode.LackTime:    "Records of the router have no start or no end, so nobody knows which minutes they belong to: have it send both, such as collect timestamp absolute first and last.",
	decode.LackWidth:   "The byte counter of the router has 4 bytes, and a flow was so large that it can have run over: 4.3 GB are missing each time. Set a long one, such as collect counter bytes long.",
	decode.LackSense:   "A record of the router says an amount that no router can have seen. flo stores such a record and does not count it: look for a newer version of its software.",
	decode.LackBack:    "A record of the router holds both ways of a conversation. flo reads only the way out, so the way back is missing from the totals: have the router send a record for each way.",
	lackInputs:         "Most records of the router have the input interface 0, so flo cannot count them: have it send the interface that the traffic arrived on.",
	lackOrigins:        "Records that the router makes as traffic leaves do not say where it came in, or have the input interface 0. So flo cannot tell which of them count, and counts none: add match interface input to the flow record of each monitor with output.",
	lackClock:          "The clock of the router jumped by more than 5 seconds against that of this server, or this server stood still for so long. Nobody knows the times of its flows around that moment, so those minutes are incomplete. When it happens again to this router alone, look at its NTP.",
	lackTotals:         "Each record of a long transfer has the bytes of all of it, and not those since the last record. So flo counts them again and again: have the router send the amounts of each record (field 1, octetDeltaCount).",
	lackIdentity:       "Two routers send from one address, and flo cannot tell them apart. Give each one a sending address of its own: look for address translation (NAT) between them and flo.",
	lackRate:           "The router names a sampler in its records, and does not say how many packets it leaves out. So nobody knows what is missing: turn sampling off.",
	sentTwice:          "The router sends the same flows twice, from two exporters or two monitors. flo counts each flow once: remove one of the two from the settings of the router.",
}

const (
	enough      = 20     // records by which a minute speaks for itself
	fewInputs   = 10     // records in the minutes around it: some of a router itself are normal
	fewBoots    = 6      // times that a start time came back. Late packets from before a restart make some
	sameBoot    = 10_000 // ms between two measures of one start time
	onTime      = 90_000 // ms: an active timeout of 60 seconds can show as a little more. The query layer has the same limit
	sureTimeout = 3      // minutes in which it cut a flow
	mostUnrated = 64
)

// once gives an event when something shows, and again when it comes back after a day without it.
func (r *Router) once(d *domain, at int64, l decode.Lack) { r.onceWith(d, at, l, lackWords[l]) }

func (r *Router) onceWith(d *domain, at int64, l decode.Lack, words string) {
	if d.Lacked == nil {
		d.Lacked = map[decode.Lack]int64{}
	}
	last, had := d.Lacked[l]
	d.Lacked[l] = max(last, at)
	if had && at-last <= day*minute {
		return
	}
	kind := model.EventSetting
	switch l {
	case lackClock:
		kind = model.EventClock
	case sentTwice:
		kind = model.EventTwice
	}
	r.event(d, at, kind, words)
}

// lack counts a record that flo stores, by what it lacks.
func (r *Router) lack(d *domain, c *counts, l decode.Lack, at int64) {
	if l.Counts() {
		c.Records++
	}
	if l != decode.None {
		c.Broken++
		r.once(d, at, l)
	}
}

// boots notes when the router started, as each header of NetFlow v9 tells it. After a restart there is another time once. With two routers
// behind one address the one before comes back again and again.
func (d *domain) boots(c *counts, h *decode.Header) {
	if h.Version != decode.V9 {
		return
	}
	boot := h.Exported - int64(h.Uptime)
	near := func(x int64) bool { return max(x-boot, boot-x) < sameBoot }
	if near(d.Boots[0]) {
		return
	}
	if near(d.Boots[1]) {
		c.Boots++
	}
	c.Both = c.Both || c.Packets > 1 // the packet before came in this minute, too
	d.Boots = [2]int64{boot, d.Boots[0]}
}

// changes counts how often the start time before came back in a minute, and in those around it as far as each of them has a change.
func (d *domain) changes(m int64) (n int) {
	from, has := m, func(m int64) bool { return d.Minutes[m] != nil && (d.Minutes[m].Both || d.Minutes[m].Boots > 0) }
	for has(from - 1) {
		from--
	}
	for ; has(from); from++ {
		n += d.Minutes[from].Boots
	}
	return n
}

// ends counts a record that is stored by the end of the router that made it. both: the settings ask for some of each end.
func (c *counts) ends(f *model.Flow, both bool) {
	switch {
	case !f.Leaving && f.InIf == 0:
		c.NoInput++
	case f.Leaving:
		if c.Extra++; f.InIf == 0 && both {
			c.NoOrigin++
		}
	}
}

// arrived and left give the records of one end of the router, and those of them with the input interface 0.
func (c *counts) arrived() (zero, all uint64) { return c.NoInput, c.Records - c.Extra }
func (c *counts) left() (zero, all uint64)    { return c.NoOrigin, c.Extra }

// noInputs says that most records of one end in a minute have the input interface 0. One with few records takes the word of the minutes around it.
func (d *domain) noInputs(m int64, end func(*counts) (zero, all uint64)) bool {
	zero, all := uint64(0), uint64(0)
	for k := int64(0); k < kept && all < enough; k++ {
		for _, x := range slices.Compact([]int64{m - k, m + k}) {
			if c := d.Minutes[x]; c != nil {
				some, of := end(c)
				zero, all = zero+some, all+of
			}
		}
	}
	return zero >= fewInputs && 2*zero > all
}

// uncounted gives how many of the records of a minute do not count, for what the router did in it. What was said of a minute is never taken
// back. But the rate of a sampler can still come: rated has those that are known. A minute that is over by some minutes also gives the event.
func (r *Router) uncounted(d *domain, m int64, c *counts, rated map[uint64]bool, over bool) uint64 {
	l := c.Lack
	switch {
	case c.Both && d.changes(m) >= fewBoots:
		l = lackIdentity
	case l == decode.None && d.noInputs(m, (*counts).arrived):
		l = lackInputs
	case l == decode.None && d.noInputs(m, (*counts).left):
		l = lackOrigins
	}
	if c.Lack = l; !rated[0] && slices.ContainsFunc(c.Unrated, func(id uint64) bool { return !rated[id] }) {
		l = lackRate
	}
	if l != decode.None && l != lackStart && over {
		r.once(d, m*minute, l)
	}
	switch l {
	case decode.None:
		return 0
	case lackInputs:
		return min(c.NoInput+c.NoOrigin, c.Records)
	case lackOrigins:
		return min(c.NoOrigin, c.Records)
	case lackStart, lackClock: // its bytes come with records of other minutes, so it lacks something also when it has none
		return max(c.Records, 1)
	}
	return c.Records
}

// notStored counts the records of a packet that flo needs and cannot store.
func (r *Router) notStored(p *decode.Packet) int {
	if r.group.plan.Load().leaving[r.id] {
		return p.NoAddress + p.NoneLeft
	}
	return p.NoAddress
}

// slow reports an active timeout that is longer than flo asks for. A router that repeats the start of its flows looks the same at first. So the
// longest records have to come again and again with the same length, and none with a start from before. Such a router itself reports with the
// next full minute after the timeout.
func (r *Router) slow(d *domain, activeMs, at int64) {
	limit, sure := int64(onTime), d.Repeats == 0 && d.Longest.Minutes >= sureTimeout
	if d.repeats() {
		limit, sure = onTime+minute, d.times.begun > 0 && at-d.times.begun >= stateEvery*minute
	}
	if sure && activeMs > limit {
		r.onceWith(d, at, lackTimeout, "The router reports a long transfer only every "+format.Plural((activeMs+minute/2)/minute, "minute")+". Until then it is missing from the totals: set the active timeout to 60 seconds.")
	}
}
