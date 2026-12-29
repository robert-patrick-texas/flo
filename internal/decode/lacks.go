package decode

// Lack is what a record does not show and flo needs, or what flo cannot believe. flo does not repair it (D-34 in docs/DECISIONS.md): the
// coverage of the router falls, and its page names what to change. A record has one lack at most. It takes nothing away where the record counts
// nowhere anyway: the settings say whether a record of traffic that left is one of those.
type Lack uint8

// A record with one of them does not count, but for LackBack: half of what it reports is missing.
const (
	None        Lack = iota
	LackAddress      // it has bytes and not both full addresses, so flo cannot store it
	LackInput        // it has no input interface, or no bytes
	LackPackets      // it has no packets
	LackTime         // it has no start, or no end
	LackWidth        // it has so many packets that its short byte counter can have run over
	LackSense        // no router can have seen such an amount
	LackBack         // it also has bytes of the way back, and flo reads only the way out
)

// Counts says whether the record counts all the same.
func (l Lack) Counts() bool { return l == None || l == LackBack }

const (
	largePacket = 9216 // bytes, in a data center
	mostHeader  = 100  // bytes that a tunnel adds to a packet
	maxSamplers = 16   // in one packet
)

// lack says what a finished record lacks.
func (w *work) lack(t *Template) Lack {
	switch r := w.r; {
	case t.lack != None:
		return t.lack
	case r.Impossible():
		return LackSense
	case t.runsOver > 0 && r.Packets >= t.runsOver:
		return LackWidth
	case w.back || r.Bytes > 0 && w.after > r.Bytes+mostHeader*r.Packets: // the same traffic, counted after the device worked on it, has no more
		return LackBack
	}
	return None
}
