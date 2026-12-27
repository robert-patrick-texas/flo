package exporter

import (
	"github.com/robert-patrick-texas/flo/internal/decode"
)

// maxWaiting is how many bytes of one router may wait for a template. A router that sends its templates every 60 seconds
// can fill it: what does not fit is given up and counted, like all that waited too long. Each packet and each set costs
// something beside its data, so that many small ones cannot take more.
const (
	maxWaiting = 4 << 20
	packetCost = 200
	setCost    = 40
)

// waiting is what a packet held for which no template is known yet. Its records count as dropped (NoTemplate) from the
// start, so that no total looks complete while they wait. Reading them takes that back.
type waiting struct {
	header  decode.Header
	sets    []decode.Set
	cost    int
	records uint64 // counted as dropped
	at      int64
	domain  *domain
	stream  *stream

	// IPFIX, for the count of the sequence.
	late   bool   // it came out of order: its records fill a gap
	read   uint32 // records of it that could be read, or were broken
	told   int64  // when the next packet came, which says how many it had. 0: none did
	booked uint32 // so many
	lost   uint32 // and so many were called lost before the next packet
}

// hold keeps the sets of the packet just read that have no template. It gives how many bytes of records they have.
func (r *Router) hold(d *domain, s *stream, at int64) (w *waiting, bytes int) {
	for _, s := range r.packet.Missing {
		bytes += len(s.Body)
	}
	if bytes == 0 {
		return nil, 0
	}
	w = &waiting{header: r.packet.Header, cost: bytes + packetCost + setCost*len(r.packet.Missing), records: d.usual(bytes), at: at, domain: d, stream: s}
	d.at(at).NoTemplate += w.records
	if r.waitBytes+w.cost <= maxWaiting {
		all := make([]byte, 0, bytes)
		for _, s := range r.packet.Missing {
			from := len(all)
			all = append(all, s.Body...)
			w.sets = append(w.sets, decode.Set{ID: s.ID, Body: all[from:len(all):len(all)]})
		}
		r.waits = append(r.waits, w)
		r.waitBytes += w.cost
	}
	return w, bytes
}

// note tells the sequence what of the packet just read it could not count.
func (s *stream) note(w *waiting, broken uint64, bytes int) {
	s.Broken = uint32(broken)
	if s.open = w; w != nil {
		s.Waits, s.Most = uint32(w.records), uint32(broken)+uint32(bytes/8)
	}
}

// correct sets the number of records that a packet really had, once the next packet has told it. That number may hold
// records that are lost too: reading the packet shows it.
func (w *waiting) correct(v verdict, at int64) {
	c := w.domain.at(w.at)
	c.NoTemplate += uint64(v.waited) - min(w.records, c.NoTemplate+uint64(v.waited))
	w.records, w.booked, w.lost, w.told = uint64(v.waited), v.waited, v.lost, at
}

// readWaiting tries all that waits in a domain, after a new template came.
func (r *Router) readWaiting(d *domain) {
	left := r.waits[:0]
	for _, w := range r.waits {
		if w.domain == d && r.readOne(d, w) {
			r.waitBytes -= w.cost
			continue
		}
		left = append(left, w)
	}
	clear(r.waits[len(left):])
	r.waits = left
}

// readOne reads what it can of a packet that waits, and says whether that was all.
func (r *Router) readOne(d *domain, w *waiting) (all bool) {
	r.decoder.Read(w.header, w.sets, &r.packet)
	p, c := &r.packet, d.at(w.at)
	broken := d.usual(p.Broken)
	all = len(p.Missing) == 0
	had := uint64(p.Records) + broken
	read := min(had, w.records)
	if all {
		read = w.records
	}
	c.NoTemplate -= min(c.NoTemplate, read)
	w.records -= read
	c.Broken += broken
	r.settle(d, w, uint32(had), all)
	r.learn(d, w.at)
	r.take(d, w.stream, c, w.at)
	if len(p.Flows) > 0 {
		d.count(len(p.Flows))
		r.group.addWaited(p.Flows)
	}
	w.sets = append(w.sets[:0:0], p.Missing...)
	return all
}

// settle puts the count of an IPFIX sequence right, after n more records of a packet that waited were read.
func (r *Router) settle(d *domain, w *waiting, n uint32, all bool) {
	s := w.stream
	first := w.header.Sequence + w.read
	w.read += n
	switch {
	case w.late:
		filled, m := s.fill(first, n, w.at/minute)
		d.unlose(filled, m, false)
	case s.open == w: // the next packet is still to come
		s.Next += n
		if s.Waits = uint32(w.records); all {
			s.Most, s.open = 0, nil
		}
	case all && w.told > 0:
		c := d.at(w.told)
		if w.read < w.booked {
			c.LostRecords += uint64(w.booked - w.read)
			s.dig(hole{from: w.header.Sequence + w.read, to: w.header.Sequence + w.booked, minute: w.told / minute})
			return
		}
		c.LostRecords -= min(c.LostRecords, uint64(min(w.lost, w.read-w.booked)))
	}
}

// giveUp forgets what came before a time. It is counted already.
func (r *Router) giveUp(before int64) {
	for len(r.waits) > 0 && r.waits[0].at < before {
		r.waitBytes -= r.waits[0].cost
		r.waits[0] = nil
		r.waits = r.waits[1:]
	}
}
