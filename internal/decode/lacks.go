package decode

// Lack is what a record does not show and flo needs, or what flo cannot believe. flo does not repair it (P-23 in docs/DECISIONS.md): the
// coverage of the router falls, and its page names what to change. A record has one lack at most, and one that arrived.
type Lack uint8

// The first ones have no record that counts. LackBack is in a record that does: half of what it reports is missing.
const (
	LackAddress Lack = iota // it has bytes and not both full addresses, so flo cannot store it
	LackInput               // it has no input interface, or no bytes
	LackWidth               // it has so many packets that its short byte counter can have run over
	LackSense               // no router can have seen such an amount
	LackBack                // it also has bytes of the way back, and flo reads only the way out
	lacks
)

// Lacks counts the records of a packet with each lack.
type Lacks [lacks]int

// Uncounted gives how many of the records in Packet.Flows cannot count.
func (l *Lacks) Uncounted() int { return l[LackInput] + l[LackWidth] + l[LackSense] }

const (
	usualPacket = 1500 // bytes
	mostHeader  = 100  // bytes that a tunnel adds to a packet
)

// lack says what a finished record lacks. ok is false when nothing does.
func (w *work) lack(t *Template) (l Lack, ok bool) {
	switch r := w.r; {
	case r.Leaving:
	case t.lacking:
		return LackInput, true
	case r.Impossible():
		return LackSense, true
	case t.runsOver > 0 && r.Packets >= t.runsOver:
		return LackWidth, true
	case w.back || r.Bytes > 0 && w.after > r.Bytes+mostHeader*r.Packets: // the same traffic, counted after the device worked on it, has no more
		return LackBack, true
	}
	return 0, false
}
