package flogen

import (
	"encoding/binary"
	"net/netip"
)

// Packets of NetFlow v9 (RFC 3954) and IPFIX (RFC 7011), made by hand.

var be = binary.BigEndian

// field is one field of a template. A length of 65535 is variable, in IPFIX only.
type field struct {
	id, length uint16
	vendor     uint32
}

const (
	setFlow4      = 256
	setFlow6      = 257
	setInterfaces = 258
	setSampling   = 259

	exampleVendor = 32473 // the number for examples: RFC 5612
	variable      = 65535
)

// flowFields gives the fields of a flow template. changed is the form after someone changed the router. vendor adds one
// field that nobody knows and one of variable length.
func flowFields(format uint16, family int, changed, vendor bool) []field {
	src, dst, next, size := uint16(8), uint16(12), uint16(15), uint16(4)
	if family == 1 {
		src, dst, next, size = 27, 28, 62, 16
	}
	f := []field{{id: src, length: size}, {id: dst, length: size}, {id: 7, length: 2}, {id: 11, length: 2}, {id: 4, length: 1}, {id: 5, length: 1}, {id: 6, length: 1}}
	if changed {
		f = append(f, field{id: 60, length: 1})
	}
	f = append(f, field{id: 10, length: 4}, field{id: 14, length: 4}, field{id: next, length: size}, field{id: 1, length: 8}, field{id: 2, length: 8})
	if format == 9 {
		f = append(f, field{id: 22, length: 4}, field{id: 21, length: 4})
	} else {
		f = append(f, field{id: 152, length: 8}, field{id: 153, length: 8})
	}
	f = append(f, field{id: 61, length: 1}, field{id: 234, length: 4}, field{id: 16, length: 4}, field{id: 17, length: 4})
	if vendor {
		f = append(f, field{id: 1001, length: 4, vendor: exampleVendor}, field{id: 1002, length: variable, vendor: exampleVendor})
	}
	return f
}

// record is one flow record as a router sends it. The times are those of its own clock.
type record struct {
	src, dst, next   netip.Addr
	srcPort, dstPort uint16
	protocol, tos    uint8
	flags            uint8
	in, out          uint32
	bytes, packets   uint64
	start, end       int64 // ms
	leaving          uint8
	srcAS, dstAS     uint32
}

// put appends the record in the order of flowFields. boot is the router's start: v9 counts its times from there.
func (r *record) put(b []byte, format uint16, boot int64, changed, vendor bool) []byte {
	b = append(append(b, r.src.AsSlice()...), r.dst.AsSlice()...)
	b = be.AppendUint16(be.AppendUint16(b, r.srcPort), r.dstPort)
	b = append(b, r.protocol, r.tos, r.flags)
	if changed {
		b = append(b, byte(4+2*b2i(r.src.Is6())))
	}
	b = be.AppendUint32(be.AppendUint32(b, r.in), r.out)
	b = append(b, r.next.AsSlice()...)
	b = be.AppendUint64(be.AppendUint64(b, r.bytes), r.packets)
	if format == 9 {
		b = be.AppendUint32(be.AppendUint32(b, uint32(r.start-boot)), uint32(r.end-boot))
	} else {
		b = be.AppendUint64(be.AppendUint64(b, uint64(r.start)), uint64(r.end))
	}
	b = be.AppendUint32(append(b, r.leaving), 0)
	b = be.AppendUint32(be.AppendUint32(b, r.srcAS), r.dstAS)
	if vendor {
		b = append(be.AppendUint32(b, 7), 5, 'h', 'e', 'l', 'l', 'o')
	}
	return b
}

func putFields(b []byte, fields []field) []byte {
	for _, f := range fields {
		id := f.id
		if f.vendor != 0 {
			id |= 0x8000
		}
		b = be.AppendUint16(be.AppendUint16(b, id), f.length)
		if f.vendor != 0 {
			b = be.AppendUint32(b, f.vendor)
		}
	}
	return b
}

// set puts a header before a body, and fills it up to 4 bytes.
func set(id uint16, body []byte) []byte {
	for len(body)%4 != 0 {
		body = append(body, 0)
	}
	return append(be.AppendUint16(be.AppendUint16(nil, id), uint16(4+len(body))), body...)
}

func templateSet(format uint16, changed, vendor bool) []byte {
	var body []byte
	for family, id := range []uint16{setFlow4, setFlow6} {
		f := flowFields(format, family, changed, vendor && format == 10)
		body = putFields(be.AppendUint16(be.AppendUint16(body, id), uint16(len(f))), f)
	}
	if format == 9 {
		return set(0, body)
	}
	return set(2, body)
}

// optionTemplates describe the two tables that a router sends beside its flows: interface names, and sampling.
func optionTemplates(format uint16) []byte {
	if format == 9 {
		body := be.AppendUint16(be.AppendUint16(be.AppendUint16(nil, setInterfaces), 4), 8)
		body = putFields(body, []field{{id: 2, length: 4}, {id: 82, length: 32}, {id: 83, length: 64}}) // scope: interface
		body = be.AppendUint16(be.AppendUint16(be.AppendUint16(body, setSampling), 4), 12)
		body = putFields(body, []field{{id: 1, length: 4}, {id: 48, length: 1}, {id: 49, length: 1}, {id: 50, length: 4}}) // scope: system
		return set(1, body)
	}
	body := be.AppendUint16(be.AppendUint16(be.AppendUint16(nil, setInterfaces), 3), 1)
	body = putFields(body, []field{{id: 10, length: 4}, {id: 82, length: variable}, {id: 83, length: variable}})
	body = be.AppendUint16(be.AppendUint16(be.AppendUint16(body, setSampling), 4), 1)
	body = putFields(body, []field{{id: 149, length: 4}, {id: 304, length: 2}, {id: 305, length: 4}, {id: 306, length: 4}})
	return set(3, body)
}

// optionData gives both tables. records counts their rows.
func optionData(r *Router, format uint16, domain, renumber, sampling uint32) (b []byte, records int) {
	var names []byte
	for _, f := range r.list {
		names = be.AppendUint32(names, f.index+renumber)
		if format == 9 {
			names = append(append(names, fixed(f.Name, 32)...), fixed(f.Description, 64)...)
		} else {
			names = append(append(names, byte(len(f.Name))), f.Name...)
			names = append(append(names, byte(len(f.Description))), f.Description...)
		}
	}
	rate := be.AppendUint32(nil, domain)
	if format == 9 {
		rate = be.AppendUint32(append(rate[:0], 0, 0, 0, 0, 1, 2), sampling) // sampler 1, random
	} else {
		rate = be.AppendUint32(be.AppendUint32(be.AppendUint16(rate, 1), 1), sampling-1) // one packet, then a gap
	}
	return append(set(setInterfaces, names), set(setSampling, rate)...), len(r.list) + 1
}

func fixed(s string, n int) []byte {
	b := make([]byte, n)
	copy(b, s)
	return b
}

// header fills the first 20 or 16 bytes, which the packet already has. at is the router's own time in ms.
func header(b []byte, format uint16, at, boot int64, sequence, domain uint32, records int) {
	be.PutUint16(b, format)
	if format == 9 {
		be.PutUint16(b[2:], uint16(records))
		be.PutUint32(b[4:], uint32(at-boot))
		be.PutUint32(b[8:], uint32(at/1000))
		be.PutUint32(b[12:], sequence)
		be.PutUint32(b[16:], domain)
		return
	}
	be.PutUint16(b[2:], uint16(len(b)))
	be.PutUint32(b[4:], uint32(at/1000))
	be.PutUint32(b[8:], sequence)
	be.PutUint32(b[12:], domain)
}

func headerSize(format uint16) int {
	if format == 9 {
		return 20
	}
	return 16
}
