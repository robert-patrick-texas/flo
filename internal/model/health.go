package model

import (
	"net/netip"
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
	Reporting bool // a packet of any kind came in the last 3 minutes

	Packets, Records uint64
	LostPackets      uint64 // from the sequence numbers of NetFlow v9
	LostRecords      uint64 // from those of IPFIX; for v9, LostPackets times the usual records in a packet
	Copies           uint64 // packets that came twice, removed
	Late             uint64 // packets that came out of order, taken
	NoTemplate       uint64 // records dropped because their template never came
	BadTime          uint64 // records with a time of no use; see Record.ShiftFor
	Broken           uint64 // packets or sets that could not be read
	Peak10s          uint32 // records in the busiest 10 seconds
	ClockMs          int64  // how far the router's clock is behind the collector's
	Sampling         uint32 // 1: every packet is metered. 0: the router did not say. 100: one in 100
}

// Coverage is the share of the router's traffic that flo has for the minute, from 0 to 1. A router that
// samples one packet in 100 covers a hundredth: flo never multiplies what it was sent.
func (m *RouterMinute) Coverage() float64 {
	if !m.Reporting {
		return 0
	}
	share := 1.0
	if gone := m.LostRecords + m.NoTemplate; gone > 0 {
		share = float64(m.Records) / float64(m.Records+gone)
	}
	return share / float64(max(1, m.Sampling))
}

// CoverageMinute says how complete the counted traffic of one site is in one minute and direction.
//
// Outbound traffic of a site is counted by the site's own counting routers (a router with an interface
// whose role is an entry). Inbound traffic is counted where it entered: nearly all of it at the data
// centers and Internet gateways. So Share is the mean of RouterMinute.Coverage over
//   - Out: the counting routers of the site itself;
//   - In: the counting routers of every data center and gateway, without the site's own.
//
// A site with no counting router has no row for Out: its outbound traffic is not measured, and pages
// say so. A minute without rows has no coverage: flod did not run.
type CoverageMinute struct {
	Time      int64
	Site      uint32
	Direction Direction
	Expected  uint16 // counting routers
	Reporting uint16
	Share     float32 // 0 to 1
}

// CollectorMinute is what flod measured about itself in one minute.
type CollectorMinute struct {
	Time             int64
	Name, Version    string // of the server and of flod
	Settings         uint32 // version of the settings in use
	Packets, Records uint64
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
	BufferAsked, BufferGot uint64 // receive buffer of the sockets
}

// Sender is one address that sends and is not registered. flod keeps at most as many as the option
// collector.waiting_senders says, and drops their flows.
type Sender struct {
	Time    int64 // start of the minute
	Address netip.Addr
	Domain  uint32
	Format  string // "netflow-v9" or "ipfix"
	Packets uint64
}

// RouterState is what flod learned about one router and domain: the answer to Phase 0. flod writes it
// when it changes, and every 5 minutes.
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
	Egress    bool           `json:"egress"`           // it also meters leaving traffic: totals would double
	Options   []string       `json:"options"`          // option data that it sends: "interfaces", "applications", "sampling"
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
	EventNewIndex EventKind = "unknown-interface" // a flow names an interface that is not in the settings
)

// RouterInterface is one row of the interface table that a router sent as option data.
type RouterInterface struct {
	Time              int64
	Router, Index     uint32
	Name, Description string
}

// InterfaceCounters is what an interface counted in one step of 5 minutes, from vakr or SNMP. A nil
// value is not known. Bytes include framing (R-10).
type InterfaceCounters struct {
	Time                int64 // start of the step
	Router, Index       uint32
	Seconds             uint32 // the time that the counters really cover
	InBytes, OutBytes   *uint64
	InErrors, OutErrors *uint64
	InDrops, OutDrops   *uint64
	Source              string // "vakr" or "snmp"
}
