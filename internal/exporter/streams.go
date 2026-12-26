package exporter

import "github.com/robert-patrick-texas/flo/internal/decode"

const (
	maxStreams = 16     // of one domain
	portNear   = 1000   // numbers: a jump so small goes on with the same counter
	portQuiet  = 30_000 // ms
)

// stream is one sender inside a domain, with a counter of its own. Nearly every domain has one. Some routers send from
// two processes with the same domain, and only the source port tells them apart (RFC 7011, 3.1).
type stream struct {
	sequence
	Port   uint16 `json:"port"`
	Before uint16 `json:"before"` // the port that it sent from earlier
	Last   int64  `json:"last"`   // ms

	open *waiting // IPFIX: the packet before, when it waits
}

// stream finds the stream of a packet. A router can change its port, such as after a restart. So a new port goes on with
// the stream before when the numbers fit, or when that one is quiet. A port that comes back is a second sender.
func (d *domain) stream(port uint16, h *decode.Header, at int64) *stream {
	var newest *stream
	oldest := 0
	for i, s := range d.Streams {
		if s.Port == port {
			return s
		}
		if newest == nil || s.Last >= newest.Last {
			newest = s
		}
		if s.Last < d.Streams[oldest].Last {
			oldest = i
		}
	}
	if newest != nil && (h.Sequence-newest.Next <= portNear || (at-newest.Last > portQuiet && newest.Before != port)) {
		newest.Before, newest.Port = newest.Port, port
		return newest
	}
	if len(d.Streams) == maxStreams {
		d.Streams = append(d.Streams[:oldest:oldest], d.Streams[oldest+1:]...)
	}
	s := &stream{Port: port}
	d.Streams = append(d.Streams, s)
	return s
}
