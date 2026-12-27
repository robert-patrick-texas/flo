package exporter

import (
	"github.com/robert-patrick-texas/flo/internal/decode"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// membership says when a router was registered. The settings can change at any second, and up to 12 minutes that are over
// can still be corrected: each of them keeps the routers that it had.
type membership struct {
	since int64 // ms: accepted from then on, or with this address
	gone  bool  // no longer registered. It stays here until its minutes cannot change any more
	// In a minute in which it was accepted, or taken out, it counts nowhere: flo dropped the rest of its flows, and the
	// coverage must not call them complete.
	parts map[int64]model.RouterPart
}

// mark writes down what the router is in the minutes up to one. A minute that has its part keeps it.
func (r *Router) mark(p *plan, from, to int64) {
	m := p.routers[r.id]
	if m == nil {
		return
	}
	for w := max(from, r.since/minute); w <= to; w++ {
		if _, had := r.parts[w]; had {
			continue
		}
		counts, line := p.counting(r.id, w)
		r.parts[w] = model.PartOf(m.Site, p.kinds[m.Site], counts && r.since <= w*minute, line)
	}
}

// leave ends the time of a router, or of the box that sent from its address. p are the settings that it was in.
func (r *Router) leave(p *plan, now int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	open := now / minute
	r.mark(p, open-kept, open-1)
	if _, had := r.parts[open]; !had && now > max(open*minute, r.since) {
		r.parts[open] = model.RouterPart{Site: p.routers[r.id].Site}
	}
	r.gone = true
}

// enter begins it again.
func (r *Router) enter(now int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.gone, r.since = false, now
}

// again makes the router ready for another box: what the old one said holds no more. What is measured stays.
func (r *Router) again(templates []*decode.Template) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.decoder = decode.Decoder{}
	r.decoder.Names.Dirty = true
	r.decoder.Templates.Load(templates)
	r.decoder.Templates.Dirty = true
	r.copies, r.waits, r.waitBytes = newCopies(), nil, 0
	r.ports, r.useless, r.interfaces = ports{}, map[uint16]bool{}, map[uint32]decode.Interface{}
	for id, d := range r.domains {
		r.domains[id] = d.again()
	}
}

// over says whether the router is gone and nothing of it can change any more.
func (r *Router) over() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.gone && len(r.parts) == 0
}
