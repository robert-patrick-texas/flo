package model

import "net/netip"

// Record is one flow record in one form, whatever the router's format. The decoder fills it in and
// nobody changes it later. Router is the number of the registered router that sent it.
type Record struct {
	Router uint32
	Domain uint32 // observation domain, or source ID in NetFlow v9

	Start, End int64 // as the router sent them, in ms
	Exported   int64 // when the router sent the packet
	Received   int64 // when it arrived here: the kernel's time, not the time it was read
	ClockShift int64 // ms to add to Start and End. 0 when the router's clock is good; see ShiftFor
	Before     int64 // ms after Start that belong to the records before this one: the router names the start of the whole flow in each record. 0 as a rule
	Clock      int64 // ms that the router's clock is behind the collector's, as measured, also when it is good; see Sent

	Src, Dst         netip.Addr // IPv4 stays IPv4 (Unmap): the store maps it to ::ffff:0:0/96
	SrcPort, DstPort uint16     // for ICMP, DstPort holds type*256 + code
	Protocol         uint8
	TCPFlags         uint16
	DSCP             uint8
	VRF              uint32     // 0: the router sent none
	NextHop          netip.Addr // invalid: the router sent none

	Bytes, Packets uint64
	InIf, OutIf    uint32 // interface index as sent. 0: the router itself, or dropped. InIf 0 is kept, with InRole unused
	Leaving        bool   // the router metered it on leaving. It counts only where its input interface says so (Interface.Leaving), and has the mark Extra elsewhere

	SrcAS, DstAS uint32 // as the router sent them. 0: none
	App          string // the application that the router named, or ""
}

// Sent is when the router sent the record, in ms by the collector's clock. It says what an interface index meant. The column
// sent_ms of the table flow repeats it. Its arrival is not the same: a late packet can come after a restart of the router. But
// nothing arrives before it was sent, and the clock is right to a second only.
//
// Exported has the full second, and Clock leaves out its part: so this is the last moment at which the router can have sent it.
func (r *Record) Sent() int64 { return min(r.Exported+999+r.Clock, r.Received) }

// mostInPacket is above the bytes of any packet: its length has 16 bits, and that of IPv6 leaves out the header.
const mostInPacket = 1 << 17

// Impossible says that no router can have seen such an amount, as when a counter ran below zero. Such a record is stored and gets the mark
// Extra: in a sum its bytes could run over.
func (r *Record) Impossible() bool {
	return r.Bytes > 0 && r.Packets > 0 && (r.Bytes < r.Packets || r.Bytes/r.Packets > mostInPacket)
}

// ImpossibleSQL says the same of a row of the table flow. A test compares the two.
const ImpossibleSQL = "(bytes > 0 AND packets > 0 AND (bytes < packets OR intDivOrZero(bytes, packets) > 131072))"

// Flow is one stored record: the Record, and what flo adds on arrival. The columns of the ClickHouse table
// flow have the same names (contract/clickhouse). src_as and dst_as are Facts.AS, not what the router sent:
// many routers send a private number, or none.
type Flow struct {
	Record
	SrcFacts, DstFacts Facts

	InRole    Role
	Mark      Mark
	Category  uint16
	Rule      uint32 // the rule that chose the category; its row says which evidence it used
	Initiator Initiator
	Tags      []uint32 // sorted, without doubles
	Settings  uint32   // version of the settings used
}

// Facts are what flo knows of one address on arrival.
type Facts struct {
	Range uint32
	Site  uint32
	Scope Scope
	Class Class
	AS    uint32 // from the AS data, else from the router. 0: not known, or an enterprise address
}

// maxSpan is the longest time that the amounts of one record are spread over.
const maxSpan = 3_600_000

// Span gives the time that a record covers in every summary and page, in ms: its own times, moved by
// the clock shift, without what the record before covers. A record longer than one hour covers its last hour. The column "time" of the table
// flow is from, in seconds, and the ALIAS columns from_ms and to_ms repeat this rule in SQL. A test
// compares the two.
func (r *Record) Span() (from, to int64) {
	to = max(r.End, r.Start) + r.ClockShift
	return max(r.Start+r.Before+r.ClockShift, to-maxSpan), to
}

// Limits for a router's clock and for the times in a record, in ms.
const (
	clockTolerance = 5000       // a smaller difference is not corrected
	clockGood      = 4000       // and a clock that was off is good again below this one. Between the two the flows would jump
	oldest         = 86_400_000 // a record that ended longer before its arrival has a wrong time
	newest         = 60_000     // and one that ended longer after it, too
)

// ClockIsOff says whether flo corrects the times of a router. clock is how far its clock is behind the collector's, in ms,
// and was says whether flo corrected them until now.
func ClockIsOff(clock int64, was bool) bool {
	limit := int64(clockTolerance)
	if was {
		limit = clockGood
	}
	return clock > limit || clock < -limit
}

// ShiftFor gives the clock shift of a record. clock is how far the router's clock is behind the
// collector's, in ms, as the collector measured it, and off is what ClockIsOff says of it. When the times are of no use
// even so, the shift puts the end of the record at its arrival, and bad is true: the router's page then reports it.
func (r *Record) ShiftFor(clock int64, off bool) (shift int64, bad bool) {
	if off {
		shift = clock
	}
	end := max(r.End, r.Start) + shift
	if end > r.Received+newest || end < r.Received-oldest {
		return r.Received - max(r.End, r.Start), true
	}
	return shift, false
}
