package exporter

import (
	"github.com/robert-patrick-texas/flo/internal/decode"
)

// maxWaiting is how many bytes of one router may wait for a template. A router that sends its templates every 60 seconds
// can fill it: what does not fit is given up and counted, like all that waited too long.
const maxWaiting = 4 << 20

// waiting is what a packet held for which no template is known yet. Its records count as dropped (NoTemplate) from the
// start, so that no total looks complete while they wait. Reading them takes that back.
type waiting struct {
	header  decode.Header
	sets    []decode.Set
	bytes   int
	records uint64 // counted as dropped
	at      int64
	domain  *domain
}

// hold keeps the sets of the packet just read that have no template. It gives how many records they may hold.
func (r *Router) hold(d *domain, at int64) (w *waiting, bytes int) {
	for _, s := range r.packet.Missing {
		bytes += len(s.Body)
	}
	if bytes == 0 {
		return nil, 0
	}
	w = &waiting{header: r.packet.Header, bytes: bytes, records: d.usual(bytes), at: at, domain: d}
	d.at(at).NoTemplate += w.records
	if r.waitBytes+bytes <= maxWaiting {
		all := make([]byte, 0, bytes)
		for _, s := range r.packet.Missing {
			from := len(all)
			all = append(all, s.Body...)
			w.sets = append(w.sets, decode.Set{ID: s.ID, Body: all[from:len(all):len(all)]})
		}
		r.waits = append(r.waits, w)
		r.waitBytes += bytes
	}
	return w, bytes
}

// correct sets the number of records that a packet really had, once the next packet has told it.
func (w *waiting) correct(records uint64) {
	c := w.domain.at(w.at)
	c.NoTemplate += records - min(w.records, c.NoTemplate+records)
	w.records = records
}

// readWaiting tries all that waits in a domain, after a new template came.
func (r *Router) readWaiting(d *domain) {
	left := r.waits[:0]
	for _, w := range r.waits {
		if w.domain != d {
			left = append(left, w)
			continue
		}
		r.decoder.Read(w.header, w.sets, &r.packet)
		c := d.at(w.at)
		read := min(uint64(r.packet.Records), w.records)
		if len(r.packet.Missing) == 0 {
			read = w.records
		}
		c.NoTemplate -= min(c.NoTemplate, read)
		w.records -= read
		c.Broken += d.usual(r.packet.Broken)
		r.learn(d, w.at)
		r.take(d, c, w.at)
		if len(r.packet.Missing) == 0 {
			r.waitBytes -= w.bytes
			continue
		}
		w.sets = append(w.sets[:0:0], r.packet.Missing...)
		left = append(left, w)
	}
	clear(r.waits[len(left):])
	r.waits = left
}

// giveUp forgets what came before a time. It is counted already.
func (r *Router) giveUp(before int64) {
	for len(r.waits) > 0 && r.waits[0].at < before {
		r.waitBytes -= r.waits[0].bytes
		r.waits[0] = nil
		r.waits = r.waits[1:]
	}
}
