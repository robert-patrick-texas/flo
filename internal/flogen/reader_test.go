package flogen

import (
	"bytes"
	"fmt"
	"net/netip"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// reader is a small collector for the tests. It knows the packets and the settings, and nothing of the generator.
type reader struct {
	t         *testing.T
	s         *model.Settings
	routers   map[netip.Addr]*model.Router
	templates map[string][]field
	waiting   []Packet // their template has not come
	last      map[string][]byte
	next      map[string]uint32 // sequence
	lost      map[string]uint64 // by router: packets for v9, records for IPFIX
	flows     func(r *model.Router, at int64, rec map[uint16][]byte)
	names     map[string]bool // "router/index" from the interface tables
}

func newReader(t *testing.T, s *model.Settings, flows func(*model.Router, int64, map[uint16][]byte)) *reader {
	r := &reader{t: t, s: s, routers: map[netip.Addr]*model.Router{}, templates: map[string][]field{}, last: map[string][]byte{}, next: map[string]uint32{}, lost: map[string]uint64{}, flows: flows, names: map[string]bool{}}
	for i := range s.Routers {
		r.routers[s.Routers[i].Address] = &s.Routers[i]
	}
	return r
}

func (r *reader) packet(p Packet) error {
	from := r.routers[p.Router.Address]
	if from == nil {
		return nil // not registered
	}
	b, format := p.Data, be.Uint16(p.Data)
	head, sequence, domain := r.header(b)
	key := fmt.Sprintf("%s/%d", from.Name, domain)
	if bytes.Equal(r.last[key], b) {
		return nil // a copy
	}
	r.last[key] = bytes.Clone(b)
	at := int64(be.Uint32(b[4:])) * 1000
	boot := int64(0)
	if format == 9 {
		at = int64(be.Uint32(b[8:])) * 1000
		boot = at - int64(be.Uint32(b[4:]))
	}
	shift := p.Seconds*1000 - at // the clock of the router is wrong
	at, boot = at+shift, boot+shift
	n, dataRecords, ok := 0, 0, true
	for rest := b[head:]; len(rest) >= 4; {
		id, length := be.Uint16(rest), int(be.Uint16(rest[2:]))
		body := rest[4:length]
		rest = rest[length:]
		switch id {
		case 0, 2:
			n += r.learn(key, body)
		case 1, 3:
			n += 2
		case setInterfaces:
			k := r.interfaces(from, format, body)
			n, dataRecords = n+k, dataRecords+k
		case setSampling:
			n, dataRecords = n+1, dataRecords+1
		default:
			k, known := r.data(from, fmt.Sprintf("%s/%d", key, id), body, at, boot, shift)
			n, dataRecords, ok = n+k, dataRecords+k, ok && known
		}
	}
	if !ok {
		r.waiting = append(r.waiting, Packet{Router: p.Router, Seconds: p.Seconds, Data: bytes.Clone(b)})
		delete(r.last, key)
		return nil
	}
	if format == 9 && n != int(be.Uint16(b[2:])) {
		r.t.Errorf("v9 packet with %d records says %d", n, be.Uint16(b[2:]))
	}
	step := uint32(1)
	if format == 10 {
		step = uint32(dataRecords)
	}
	if want := r.next[key]; sequence > want {
		r.lost[from.Name] += uint64(sequence - want)
	}
	r.next[key] = sequence + step
	return nil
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

func (r *reader) learn(key string, b []byte) (n int) {
	for len(b) >= 4 && be.Uint16(b) != 0 {
		id, count := be.Uint16(b), int(be.Uint16(b[2:]))
		b = b[4:]
		var fields []field
		for range count {
			f := field{id: be.Uint16(b), length: be.Uint16(b[2:])}
			b = b[4:]
			if f.id&0x8000 != 0 {
				f.vendor = be.Uint32(b)
				f.id = 0 // nobody knows it
				b = b[4:]
			}
			fields = append(fields, f)
		}
		r.templates[fmt.Sprintf("%s/%d", key, id)] = fields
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
	least := 0
	for _, f := range fields {
		least += int(f.length)
		if f.length == variable {
			least += 1 - variable
		}
	}
	for len(b) >= least {
		rec := map[uint16][]byte{}
		for _, f := range fields {
			l := int(f.length)
			if f.length == variable {
				l = int(b[0])
				b = b[1:]
			}
			rec[f.id], b = b[:l], b[l:]
		}
		if rec[22] == nil {
			rec[152] = be.AppendUint64(nil, num(rec[152])+uint64(shift))
			rec[153] = be.AppendUint64(nil, num(rec[153])+uint64(shift))
		} else { // v9 counts from the start of the router
			rec[152] = be.AppendUint64(nil, uint64(boot+int64(be.Uint32(rec[22]))))
			rec[153] = be.AppendUint64(nil, uint64(boot+int64(be.Uint32(rec[21]))))
		}
		r.flows(from, at, rec)
		n++
	}
	return n, true
}

// again reads the packets that waited for a template.
func (r *reader) again() {
	w := r.waiting
	r.waiting = nil
	for _, p := range w {
		_ = r.packet(p)
	}
	if len(r.waiting) > 0 {
		r.t.Errorf("%d packets never got a template", len(r.waiting))
	}
}

func itoa(v uint32) string { return fmt.Sprint(v) }
