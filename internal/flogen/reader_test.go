package flogen

import (
	"bytes"
	"fmt"
	"net/netip"
	"slices"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/decode/wire"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// reader is a small collector for the tests. It knows the packets and the settings, and nothing of the generator.
type reader struct {
	t         *testing.T
	s         *model.Settings
	routers   map[netip.Addr]*model.Router
	templates map[string][]wire.Field
	changed   map[string]change
	sequence  uint32   // of the packet that is read
	waiting   []Packet // their template has not come
	last      map[string][]byte
	next      map[string]uint32 // sequence
	lost      map[string]uint64 // by router: packets for v9, records for IPFIX
	flows     func(r *model.Router, at int64, rec map[uint16][]byte)
	names     map[string]bool // "router/index=name" from the interface tables
	seen      map[string]map[string]int64
	blind     map[string]bool  // a packet waits, so the next one says where the sequence stands
	replay    bool             // the packets that waited are read
	known     map[string]bool  // each record as it came, with its router: one that comes again is a double
	ends      map[string]piece // by flow and start
}

// piece is the last record of a flow, and over says that none follows.
type piece struct {
	from, to int64
	over     bool
}

// change is what a template was before, and the packet that changed it. One that was sent before that still has the old one.
type change struct {
	old      []wire.Field
	sequence uint32
}

// saw notes something about a router: how often, or its largest value.
func (r *reader) saw(router, what string, value int64) {
	if r.seen[router] == nil {
		r.seen[router] = map[string]int64{}
	}
	r.seen[router][what] = value
}

func (r *reader) count(router, what string) { r.saw(router, what, r.seen[router][what]+1) }

func (r *reader) most(router, what string, value int64) {
	r.saw(router, what, max(value, r.seen[router][what]))
}

func newReader(t *testing.T, s *model.Settings, flows func(*model.Router, int64, map[uint16][]byte)) *reader {
	r := &reader{t: t, s: s, routers: map[netip.Addr]*model.Router{}, templates: map[string][]wire.Field{}, changed: map[string]change{}, last: map[string][]byte{}, next: map[string]uint32{}, lost: map[string]uint64{}, flows: flows, names: map[string]bool{}, seen: map[string]map[string]int64{}, blind: map[string]bool{}, known: map[string]bool{}, ends: map[string]piece{}}
	for i := range s.Routers {
		r.routers[s.Routers[i].Address] = &s.Routers[i]
	}
	return r
}

func (r *reader) packet(p Packet) error {
	from := r.routers[p.Router.Address]
	if from == nil {
		r.count(p.Router.Name, "unregistered")
		return nil
	}
	b, format := p.Data, be.Uint16(p.Data)
	head, sequence, domain := r.header(b)
	key := fmt.Sprintf("%s/%d", from.Name, domain)
	r.sequence = sequence
	if bytes.Equal(r.last[key], b) {
		r.count(from.Name, "copies")
		return nil
	}
	r.saw(from.Name, fmt.Sprintf("domain %d", domain), 1)
	r.last[key] = bytes.Clone(b)
	at, boot, shift := times(p, format)
	r.saw(from.Name, "clock", shift/1000) // the clock of the router is wrong
	at, boot = at+shift, boot+shift
	n, dataRecords, ok := 0, 0, true
	for rest := b[head:]; len(rest) >= 4; {
		id, length := be.Uint16(rest), int(be.Uint16(rest[2:]))
		body := rest[4:length]
		rest = rest[length:]
		switch id {
		case 0, 2:
			n += r.learn(from.Name, key, body)
		case 1, 3:
			n += 2
		case setInterfaces:
			k := r.interfaces(from, format, body)
			n, dataRecords = n+k, dataRecords+k
		case setSampling:
			r.saw(from.Name, "sampling", sampling(format, body))
			n, dataRecords = n+1, dataRecords+1
		default:
			k, known := r.data(from, fmt.Sprintf("%s/%d", key, id), body, at, boot, shift)
			n, dataRecords, ok = n+k, dataRecords+k, ok && known
		}
	}
	if !ok {
		r.waiting = append(r.waiting, Packet{Router: p.Router, Seconds: p.Seconds, Data: bytes.Clone(b)})
		delete(r.last, key)
		r.count(from.Name, "early")
		r.blind[key] = true
		return nil
	}
	if format == 9 && n != int(be.Uint16(b[2:])) {
		r.t.Errorf("v9 packet with %d records says %d", n, be.Uint16(b[2:]))
	}
	step := uint32(1)
	if format == 10 {
		step = uint32(dataRecords)
	}
	if !r.replay {
		r.order(from.Name, key, sequence, step)
	}
	return nil
}

// times gives when the packet left and when the router started, both by its own clock, and how wrong that clock is.
func times(p Packet, format uint16) (at, boot, shift int64) {
	at = int64(be.Uint32(p.Data[4:])) * 1000
	if format == 9 {
		at = int64(be.Uint32(p.Data[8:])) * 1000
		boot = at - int64(be.Uint32(p.Data[4:]))
	}
	shift = p.Seconds*1000 - at
	if max(shift, -shift) < 59_000 {
		shift = 0 // the packet took its time
	}
	return at, boot, shift
}

// sampling reads the rate from the only row of the table: one packet in so many.
func sampling(format uint16, row []byte) int64 {
	if format == 9 {
		return int64(be.Uint32(row[6:]))
	}
	taken := int64(be.Uint32(row[6:]))
	return (taken + int64(be.Uint32(row[10:]))) / taken
}

// order follows the sequence. A packet that comes late fills the gap that it left.
func (r *reader) order(router, key string, sequence, step uint32) {
	switch want := r.next[key]; {
	case r.blind[key]: // nobody knows how many records the packets before it had
		delete(r.blind, key)
	case sequence == 0 && want > 0:
		r.count(router, "restarts")
	case sequence < want:
		r.count(router, "late")
		r.lost[router] -= uint64(step)
		return
	default:
		r.lost[router] += uint64(sequence - want)
	}
	r.next[key] = sequence + step
}

func (r *reader) header(b []byte) (size int, sequence, domain uint32) {
	if be.Uint16(b) == 9 {
		return 20, be.Uint32(b[12:]), be.Uint32(b[16:])
	}
	if int(be.Uint16(b[2:])) != len(b) {
		r.t.Errorf("IPFIX packet of %d bytes says %d", len(b), be.Uint16(b[2:]))
	}
	return 16, be.Uint32(b[8:]), be.Uint32(b[12:])
}

func (r *reader) learn(router, key string, b []byte) (n int) {
	for len(b) >= 4 && be.Uint16(b) != 0 {
		id, count := be.Uint16(b), int(be.Uint16(b[2:]))
		b = b[4:]
		var fields []wire.Field
		for range count {
			f := wire.Field{ID: be.Uint16(b), Length: be.Uint16(b[2:])}
			b = b[4:]
			if f.ID&0x8000 != 0 {
				f.Vendor = be.Uint32(b)
				f.ID = 0 // nobody knows it
				b = b[4:]
				r.saw(router, "vendor", 1)
			}
			fields = append(fields, f)
		}
		name := fmt.Sprintf("%s/%d", key, id)
		if old := r.templates[name]; old != nil && !slices.Equal(old, fields) {
			r.count(router, "changes")
			r.changed[name] = change{old, r.sequence}
		}
		r.templates[name] = fields
		n++
	}
	return n
}

func (r *reader) interfaces(from *model.Router, format uint16, b []byte) (n int) {
	for len(b) > 4 {
		index, name := be.Uint32(b), ""
		if b = b[4:]; format == 9 {
			name, b = string(bytes.TrimRight(b[:32], "\x00")), b[96:]
		} else {
			name, b = string(b[1:1+b[0]]), b[1+b[0]:]
			b = b[1+b[0]:]
		}
		r.names[fmt.Sprintf("%s/%d=%s", from.Name, index, name)] = true
		n++
	}
	return n
}

func (r *reader) data(from *model.Router, key string, b []byte, at, boot, shift int64) (n int, known bool) {
	fields := r.templates[key]
	if fields == nil {
		return 0, false
	}
	if c := r.changed[key]; r.sequence < c.sequence && c.sequence-r.sequence < 1000 { // else the router began again since
		fields = c.old
	}
	least := 0
	for _, f := range fields {
		least += int(f.Length)
		if f.Length == variable {
			least += 1 - variable
		}
	}
	for len(b) >= least {
		rec, whole := map[uint16][]byte{}, b
		for _, f := range fields {
			l := int(f.Length)
			if f.Length == variable {
				l = int(b[0])
				b = b[1:]
			}
			rec[f.ID], b = b[:l], b[l:]
		}
		n++
		came := fmt.Sprint(from.Name, boot, whole[:len(whole)-len(b)])
		if r.known[came] {
			r.count(from.Name, "twice")
			continue
		}
		r.known[came] = true
		if rec[22] == nil {
			rec[152] = be.AppendUint64(nil, num(rec[152])+uint64(shift))
			rec[153] = be.AppendUint64(nil, num(rec[153])+uint64(shift))
		} else { // v9 counts from the start of the router
			rec[152] = be.AppendUint64(nil, uint64(boot+int64(be.Uint32(rec[22]))))
			rec[153] = be.AppendUint64(nil, uint64(boot+int64(be.Uint32(rec[21]))))
		}
		if rec[61][0] == 1 {
			r.count(from.Name, "leaving")
		} else {
			r.count(from.Name, "entering")
		}
		if rec[48] != nil {
			r.count(from.Name, "sampler")
		}
		start, end := r.begins(from.Name, rec)
		r.most(from.Name, "longest", (end-start+999)/1000)
		r.most(from.Name, "waited", (at-end)/1000)
		r.flows(from, at, rec)
	}
	return n, true
}

// begins gives the time that a record covers. When it has the start of the whole flow, it begins where the one before ended.
func (r *reader) begins(router string, rec map[uint16][]byte) (start, end int64) {
	start, end = int64(num(rec[152])), int64(num(rec[153]))
	flow := fmt.Sprint(router, rec[8], rec[12], rec[27], rec[28], rec[7], rec[11], rec[4], rec[5], rec[10], rec[14], rec[61], start)
	more, last := rec[136] != nil && rec[136][0] == 2, r.ends[flow]
	if last.to > start && end-start >= 30_000 && rec[4][0] != esp { // a tunnel has many records here that are one in a router
		if start = last.to; end <= last.to || last.over || more && end-last.to < 30_000 { // another chip has a part of the same flow
			start = last.from
			r.count(router, "parts")
		}
		rec[152] = be.AppendUint64(nil, uint64(start))
		r.count(router, "starts")
	}
	r.ends[flow] = piece{start, max(end, last.to), rec[136] != nil && !more}
	return start, end
}

// again reads the packets that waited for a template.
func (r *reader) again() {
	w := r.waiting
	r.waiting, r.replay = nil, true
	for _, p := range w {
		_ = r.packet(p)
	}
	if len(r.waiting) > 0 {
		r.t.Errorf("%d packets never got a template", len(r.waiting))
	}
}

func itoa(v uint32) string { return fmt.Sprint(v) }
