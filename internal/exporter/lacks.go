package exporter

import (
	"github.com/robert-patrick-texas/flo/internal/decode"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Here stands all that flo cannot count as a router sends it (P-23 in docs/DECISIONS.md). For each case flo does the same three things: the
// records count as Broken, so that no total looks complete; the page of the router gets one event; and that says what to change.
// docs/operations/routers.md has the list for people. The first ones are those of the decoder, which sees them in one record. The others show
// in what a router does over some minutes.
const (
	lackInputs   = decode.LackBack + 1 + iota // most records have the input interface 0
	lackRate                                  // records name a sampler, and nothing says its rate
	lackIdentity                              // two routers send from one address
	lackTotals                                // each record of a long flow has the amounts of all of it
	lackTimeout                               // long transfers come too late. The query layer says of each period whether that matters
	sentTwice                                 // no lack: flo counts each record once
)

var lackWords = map[decode.Lack]string{
	decode.LackAddress: "Records of the router do not have both full addresses, so flo cannot store them: have it send the source and the destination address of each flow.",
	decode.LackInput:   "Records of the router have no input interface or no bytes. flo stores them and cannot count them: have it send both.",
	decode.LackWidth:   "The byte counter of the router has 4 bytes, and a large flow runs over it: 4.3 GB are missing each time. Set a long one, such as collect counter bytes long.",
	decode.LackSense:   "A record of the router says an amount that no router can have seen. flo stores such a record and does not count it: look for a newer version of its software.",
	decode.LackBack:    "A record of the router holds both ways of a conversation. flo reads only the way out, so the way back is missing from the totals: have the router send a record for each way.",
	lackInputs:         "Most records of the router have the input interface 0, so flo cannot count them: have it send the interface that the traffic arrived on.",
	lackRate:           "The router names a sampler in its records, and does not say how many packets it leaves out. So nobody knows what is missing: turn sampling off.",
	lackTotals:         "Each record of a long transfer has the bytes of all of it, and not those since the last record. So flo counts them again and again: have the router send the amounts of each record (field 1, octetDeltaCount).",
	lackIdentity:       "Two routers send from one address, and flo cannot tell them apart. Give each one a sending address of its own: look for address translation (NAT) between them and flo.",
}

const (
	fewInputs = 10     // records in the last minutes: some of a router itself are normal
	fewBoots  = 10     // changes between two start times. A late packet from before a restart makes two
	sameBoot  = 10_000 // ms between two measures of one start time
	onTime    = 90_000 // ms: an active timeout of 60 seconds can show as a little more. The query layer has the same limit
)

// once gives an event the first time that something shows.
func (r *Router) once(d *domain, at int64, l decode.Lack, kind model.EventKind, words string) {
	if d.Lacks&(1<<l) == 0 {
		d.Lacks |= 1 << l
		r.event(d, at, kind, words)
	}
}

func (r *Router) lacks(d *domain, at int64, l decode.Lack, words string) {
	r.once(d, at, l, model.EventSetting, words)
}

// records counts the records of a packet, of which n went on, and what they lack.
func (r *Router) records(d *domain, c *counts, n int, at int64) {
	all := &r.packet.Lacks
	for l, many := range all {
		if many > 0 {
			r.lacks(d, at, decode.Lack(l), lackWords[decode.Lack(l)])
		}
	}
	lacking := min(n, all.Uncounted())
	c.Records += uint64(n - lacking)
	c.Broken += uint64(lacking + min(n, all[decode.LackBack]) + all[decode.LackAddress])
}

// boots notes when the router started, as each header of NetFlow v9 tells it. After a restart there is another time once. With two routers
// behind one address the old one comes back again and again.
func (d *domain) boots(c *counts, h *decode.Header) {
	if h.Version != decode.V9 {
		return
	}
	boot := h.Exported - int64(h.Uptime)
	near := func(x int64) bool { return max(x-boot, boot-x) < sameBoot }
	switch {
	case near(d.Boots[0]):
	case near(d.Boots[1]):
		d.Boots[0], d.Boots[1] = d.Boots[1], d.Boots[0]
		c.Boots++
	default:
		d.Boots = [2]int64{boot, d.Boots[0]}
	}
}

// uncounted gives how many of the records of a minute do not count, for what the router did in the minutes around it. sampling is the rate
// that the router said. A minute that is over by some minutes also gives the event: until then the rate can still come.
func (r *Router) uncounted(d *domain, c *counts, sampling uint32, at int64, over bool) uint64 {
	inputs, records, boots := uint64(0), uint64(0), 0
	for _, x := range d.Minutes {
		inputs, records, boots = inputs+x.NoInput, records+x.Records, boots+x.Boots
	}
	say := func(l decode.Lack) {
		if over {
			r.lacks(d, at, l, lackWords[l])
		}
	}
	switch {
	case boots >= fewBoots:
		say(lackIdentity)
	case c.Totals:
		say(lackTotals)
	case c.Sampler && sampling == 0:
		say(lackRate)
	case inputs >= fewInputs && 2*inputs > records:
		say(lackInputs)
		return min(c.NoInput, c.Records)
	default:
		return 0
	}
	return c.Records
}

// slow reports an active timeout that is longer than flo asks for. A router that names the start of the whole flow in each record looks the
// same at first (goesOn). So it waits for some minutes, in which such a router has named a start again.
func (r *Router) slow(d *domain, activeMs, at int64) {
	if activeMs > onTime && d.Same == 0 && d.times.begun > 0 && at-d.times.begun >= stateEvery*minute {
		r.lacks(d, at, lackTimeout, "The router reports a long transfer only every "+format.Plural((activeMs+minute/2)/minute, "minute")+". Until then it is missing from the totals: set the active timeout to 60 seconds.")
	}
}
