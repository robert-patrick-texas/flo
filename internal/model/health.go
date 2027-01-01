package model

import (
	"math"
	"net/netip"
	"slices"
	"time"
)

// RouterMinute is what flod measured for one router and observation domain in one minute. There is one
// for every accepted router and every minute, also when it sent nothing: a router without traffic is
// not the same as a minute without a collector.
type RouterMinute struct {
	Time      int64 // start of the minute, in seconds
	Router    uint32
	Domain    uint32
	Site      uint32
	Reporting bool // a packet of any kind came in the last 3 minutes. See HealthSink for the start of a silence. A domain that never brought a flow of its own follows its router

	Packets, Records uint64 // that could be read, stored or not
	LostPackets      uint64 // from the sequence numbers of NetFlow v9
	LostRecords      uint64 // from those of IPFIX; for v9, LostPackets times the usual records in a packet with flows
	Copies           uint64 // packets that came twice, removed. Also those with records that another exporter of the router had sent
	Late             uint64 // packets that came out of order, taken
	NoTemplate       uint64 // records dropped because their template never came
	BadTime          uint64 // records with a time of no use; see Record.ShiftFor
	Broken           uint64 // records in packets or sets that could not be read: the usual number for each. Never in LostRecords too. Also those that flo cannot count as the router sends them: internal/exporter/lacks.go
	NotStored        uint64 // of Records: given up because the spool was full, or lost with a damaged file of it
	NotSet           uint64 // of Records: arrived on an interface whose role nobody has set, so a total may miss them
	Extra            uint64 // of Records: metered on leaving. They count only where the interface that the traffic came in by says so (Interface.Leaving)
	Unmetered        bool   // traffic crossed the router that came in by an entry interface, and for 10 minutes no record of it came from the end that the settings ask for: that of its arrival, as a rule
	Peak10s          uint32 // records in the busiest 10 seconds
	ClockMs          int64  // how far the router's clock is behind the collector's
	Sampling         uint32 // 1: every packet is metered. 0: the router did not say. 100: one in 100
}

// RouterCoverage is the share of one router's traffic that totals have for one minute, from 0 to 1. It takes the
// minutes of all observation domains of the router: a router with 4 line cards is one router. When one of the 4 is silent,
// a quarter is missing: nobody knows what it had to say. A router that samples one packet in 100 covers a hundredth: flo
// never multiplies what it was sent.
//
// A domain that was silent for a day is forgotten, with the event domain-gone. It has no rows from then on.
func RouterCoverage(domains []RouterMinute) float64 {
	reporting, have, all, sampling := 0.0, 0.0, 0.0, uint32(1)
	for i := range domains {
		m := &domains[i]
		if m.Unmetered {
			return 0
		}
		if m.Reporting {
			reporting++
		}
		sampling = max(sampling, m.Sampling)
		have += float64(m.Records-min(m.Records, m.NotStored+m.NotSet)) / float64(max(1, m.Sampling))
		all += float64(m.Records + m.LostRecords + m.NoTemplate + m.Broken)
	}
	share := 1 / float64(sampling) // quiet, and not silent
	if all > 0 {
		share = have / all
	}
	return share * reporting / float64(max(1, len(domains)))
}

// CoverageMinute says how complete the counted traffic of one site is in one minute and direction.
//
// Outbound traffic of a site is counted by the site's own counting routers (a router with an interface
// whose role is an entry). Inbound traffic is counted where it entered: nearly all of it at the data
// centers and Internet gateways. So Share is the mean of RouterCoverage over
//   - Out: the counting routers of the site itself. For a site that lies behind the firewall of another one (D-64): the routers of
//     that one with an interface of the role firewall, and no others;
//   - In: the counting routers of every data center and gateway, but not of a site behind a firewall, the site's own too: the inside
//     router of a data center counts what comes to it from the Internet. For a field site with a line of its own to the Internet,
//     also those of its routers that have an interface with the role firewall: number 17 of contract/flows.md.
//
// What other field sites send is not in In: their own rows say it, and contract/query.md says when a question
// reads those.
//
// A site with no counting router has a row for Out only in a minute in which any router saw a record from it:
// Expected 0 and Share 0, for traffic that is there and that nothing counts. A minute without any rows has no
// coverage: flod did not run.
//
// A router counts in the minutes in which it was registered from start to end. A minute keeps the routers that it had:
// new settings do not change it.
//
// flod writes these rows, and flo-worker writes them again when it rebuilds after a change of a role. SiteCoverage makes them
// for both, and for the demo.
type CoverageMinute struct {
	Time      int64
	Site      uint32
	Direction Direction
	Expected  uint16 // counting routers, not domains
	Reporting uint16
	Share     float32 // 0 to 1
}

// RouterPart is what a router counts in one minute, by the rules of CoverageMinute.
type RouterPart struct {
	Site uint32 `json:"site"`
	Out  bool   `json:"out,omitempty"`  // it counts what its site sends
	In   bool   `json:"in,omitempty"`   // and what all sites get: it stands at a data center or a gateway
	Line bool   `json:"line,omitempty"` // and what its own site gets from the Internet: a field site with a line of its own
	// Behind are the other sites whose traffic it counts: those that lie behind the firewall of its site, and those that its interfaces name (D-86).
	// counting.Rules.Part fills it, so that a minute keeps the sites that it had.
	Behind []uint32 `json:"behind,omitempty"`
}

// PartOf gives the part of a router at a site. counts says that it has an interface where traffic enters, and line that one of
// those leads to the Internet.
func PartOf(site uint32, kind SiteKind, counts, line bool) RouterPart {
	in := counts && (kind == DataCenter || kind == Gateway)
	return RouterPart{Site: site, Out: counts, In: in, Line: counts && !in && line}
}

// RouterRows are the measures of one router in one minute, a row for each domain, and its part in that minute.
type RouterRows struct {
	RouterPart
	Rows []RouterMinute
}

// SiteCoverage gives the rows of all sites for the minute that starts at a time, in seconds. sent are the sites that any router
// saw a record from.
func SiteCoverage(at int64, sites []Site, routers []RouterRows, sent map[uint32]bool) (out []CoverageMinute) {
	own, lines, centers := map[uint32]share{}, map[uint32]share{}, share{}
	for _, r := range routers {
		s := shareOf(r.Rows)
		if r.Out {
			own[r.Site] = own[r.Site].plus(s)
		}
		for _, site := range r.Behind {
			own[site] = own[site].plus(s)
		}
		if r.In {
			centers = centers.plus(s)
		}
		if r.Line {
			lines[r.Site] = lines[r.Site].plus(s)
		}
	}
	for _, x := range sites {
		if x.ID < FirstNumber {
			continue
		}
		out = append(out, centers.plus(lines[x.ID]).row(at, x.ID, In))
		if o := own[x.ID]; o.expected > 0 || sent[x.ID] {
			out = append(out, o.row(at, x.ID, Out))
		}
	}
	return out
}

// share adds up the coverage of some routers.
type share struct {
	expected, reporting uint16
	sum                 float64
}

func shareOf(rows []RouterMinute) share {
	s := share{expected: 1, sum: RouterCoverage(rows)}
	if slices.ContainsFunc(rows, func(m RouterMinute) bool { return m.Reporting }) {
		s.reporting = 1
	}
	return s
}

func (s share) plus(o share) share {
	return share{s.expected + o.expected, s.reporting + o.reporting, s.sum + o.sum}
}

// row holds the mean. One that is nearly 1 stays below it: one lost record in a billion is a loss too.
func (s share) row(at int64, site uint32, d Direction) CoverageMinute {
	c := CoverageMinute{Time: at, Site: site, Direction: d, Expected: s.expected, Reporting: s.reporting}
	if s.expected > 0 {
		mean := s.sum / float64(s.expected)
		c.Share = float32(mean)
		if c.Share >= 1 && mean < 1 {
			c.Share = math.Nextafter32(1, 0)
		}
	}
	return c
}

// CollectorMinute is what flod measured about itself in one minute.
type CollectorMinute struct {
	Time             int64
	Name, Version    string // of the server and of flod
	Settings         uint32 // version of the settings in use
	Packets, Records uint64 // of registered routers only: Unknown is no part of Packets
	Peak10s          uint32 // records in the busiest 10 seconds
	KernelDrops      uint64 // packets that found the socket's buffer full
	Unknown          uint64 // packets from senders that are not registered
	Broken           uint64
	NotStored        uint64 // records given up because the spool was full: never more than 0 in a good minute

	SpoolBytes, SpoolLimit uint64
	SpoolRecords           uint64 // waiting for the database
	OldestMs               uint64 // age of the oldest record that waits
	WriteMs                uint32 // mean time of one batch to the database
	SearchableMs           uint32 // mean time from arrival to searchable

	CPUPercent             float32 // of the whole host
	MemoryUsed, MemoryAll  uint64
	DiskUsed, DiskAll      uint64 // where the flows are
	LimitBy                string // the option retention.* that is nearest to its end: disk_percent, disk_free or max_size. "": not measured, and then the next five say nothing
	LimitBytes, LimitUsed  uint64 // how much that option allows, and how much counts against it
	RecordBytes            uint64 // what the flow records take, with those of the demo
	SummaryBytes           uint64 // and the summaries
	RecordDays             uint16 // whole days of flow records that are there: without the day of now, and without the demo
	BufferAsked, BufferGot uint64 // receive buffer of the sockets
}

// Sender is one address that sends and is not registered. flod keeps at most as many as the option
// collector.waiting_senders says, and drops their flows.
type Sender struct {
	Time    int64 // start of the minute
	Address netip.Addr
	Domain  uint32
	Format  string // "netflow-v9", "ipfix", "netflow-v5" or "other"
	Packets uint64
}

// RouterState is what flod learned about one router and domain: the answer to Phase 0. flod writes it
// when it changes, and every 5 minutes. 0 in ActiveMs, IdleMs and TemplateS means not known: the API gives null.
type RouterState struct {
	Router    uint32         `json:"router"`
	Domain    uint32         `json:"domain"`
	Format    string         `json:"format"`
	First     time.Time      `json:"first"`
	Last      time.Time      `json:"last"`
	Templates []TemplateSeen `json:"templates"`
	Unknown   []FieldSeen    `json:"unknown"`  // fields that flo does not know
	Missing   []string       `json:"missing"`  // fields of the settings that flo asks for, in no template
	Sampling  uint32         `json:"sampling"` // 1: off. 0: the router did not say
	ActiveMs  int64          `json:"active_ms"`
	IdleMs    int64          `json:"idle_ms"`
	TemplateS int64          `json:"template_seconds"` // time between two templates
	Egress    bool           `json:"egress"`           // it also meters leaving traffic
	// The interfaces, by their ID in the settings, that the router does not measure as those say: the ones that are measured where their traffic
	// leaves and send records of the arrival too, and the LANs of such a router that send none of what leaves.
	ArrivesToo []uint32 `json:"arrives_too,omitempty"`
	NotLeaving []uint32 `json:"not_leaving,omitempty"`
	// Since when the first of NotLeaving sends, in seconds.
	NotLeavingSince int64 `json:"not_leaving_since,omitempty"`
	// Undirected: such a router measures both directions, and its records do not say which one they are of. Then the two lists are empty.
	Undirected bool     `json:"undirected,omitempty"`
	Repeats    bool     `json:"repeats"` // each record of a long flow has the start of the whole flow. Such a router reports with the next full minute after a timeout
	Options    []string `json:"options"` // option data that it sends: "interfaces", "applications", "sampling"
}

type TemplateSeen struct {
	ID     uint16      `json:"id"`
	Since  time.Time   `json:"since"`
	Fields []FieldSeen `json:"fields"`
}

type FieldSeen struct {
	Vendor uint32 `json:"vendor"`
	Number uint16 `json:"number"`
	Name   string `json:"name"` // "" when flo does not know it
	Length uint16 `json:"length"`
}

// RouterEvent is something that happened to a router, for its page and for alerts.
type RouterEvent struct {
	Time   int64
	Router uint32
	Domain uint32
	Kind   EventKind
	Detail string // plain words
}

type EventKind string

const (
	EventTemplate EventKind = "template-changed"
	EventRestart  EventKind = "restarted"
	EventSilent   EventKind = "silent"
	EventBack     EventKind = "back"
	EventSampled  EventKind = "sampled"
	EventEgress   EventKind = "egress-metering"
	EventClock    EventKind = "clock"
	EventNewIndex EventKind = "unknown-interface" // a flow names an interface that is not in the settings. Never for 0
	EventDomain   EventKind = "domain-gone"       // an observation domain was silent for a day and is forgotten
	EventTwice    EventKind = "sent-twice"        // two exporters of the router send the same records
	EventSetting  EventKind = "wrong-setting"     // flo cannot count what the router sends, and says what to change
)

// RouterInterface is one row of the interface table that a router sent as option data.
type RouterInterface struct {
	Time              int64
	Router, Index     uint32
	Name, Description string
}

// Framing is what a counter adds to each packet and a flow does not hold: the header of Ethernet and its check sum (R-10, RFC 3635).
const Framing = 14 + 4

// InterfaceCounters is what an interface counted in one step of 5 minutes, from vakr or SNMP. A nil
// value is not known. Bytes include Framing.
type InterfaceCounters struct {
	Time                int64 // start of the step
	Router, Index       uint32
	Seconds             uint32 // the time that the counters really cover
	InBytes, OutBytes   *uint64
	InErrors, OutErrors *uint64
	InDrops, OutDrops   *uint64
	Source              string // "vakr" or "snmp"
}
