package flogen

import (
	"encoding/binary"
	"net/netip"

	"github.com/robert-patrick-texas/flo/internal/decode/wire"
)

// Packets of NetFlow v9 (RFC 3954) and IPFIX (RFC 7011), made by hand.

var be = binary.BigEndian

const (
	setFlow4      = 256
	setFlow6      = 257
	setInterfaces = 258
	setSampling   = 259

	exampleVendor = 32473 // the number for examples: RFC 5612
	variable      = 65535 // the length of a field that says its own, in IPFIX only
)

// form is how a router lays out its records.
type form struct {
	format  uint16
	changed bool // someone changed its template
	vendor  bool // with a field that nobody knows and one of variable length. In IPFIX only
	sampler bool // with the number of a sampler
	ends    bool // with the reason why the router sent the record
}

func (x form) vendors() bool { return x.vendor && x.format == 10 }

// flowFields gives the fields of a flow template.
func (x form) flowFields(family int) []wire.Field {
	src, dst, next, size := uint16(8), uint16(12), uint16(15), uint16(4)
	if family == 1 {
		src, dst, next, size = 27, 28, 62, 16
	}
	f := []wire.Field{{ID: src, Length: size}, {ID: dst, Length: size}, {ID: 7, Length: 2}, {ID: 11, Length: 2}, {ID: 4, Length: 1}, {ID: 5, Length: 1}, {ID: 6, Length: 1}}
	if x.changed {
		f = append(f, wire.Field{ID: 60, Length: 1})
	}
	f = append(f, wire.Field{ID: 10, Length: 4}, wire.Field{ID: 14, Length: 4}, wire.Field{ID: next, Length: size}, wire.Field{ID: 1, Length: 8}, wire.Field{ID: 2, Length: 8})
	if x.format == 9 {
		f = append(f, wire.Field{ID: 22, Length: 4}, wire.Field{ID: 21, Length: 4})
	} else {
		f = append(f, wire.Field{ID: 152, Length: 8}, wire.Field{ID: 153, Length: 8})
	}
	f = append(f, wire.Field{ID: 61, Length: 1}, wire.Field{ID: 234, Length: 4}, wire.Field{ID: 16, Length: 4}, wire.Field{ID: 17, Length: 4})
	if x.sampler {
		f = append(f, wire.Field{ID: 48, Length: 2})
	}
	if x.ends {
		f = append(f, wire.Field{ID: 136, Length: 1})
	}
	if x.vendors() {
		f = append(f, wire.Field{ID: 1001, Length: 4, Vendor: exampleVendor}, wire.Field{ID: 1002, Length: variable, Vendor: exampleVendor})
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
	leaving, reason  uint8
	srcAS, dstAS     uint32
}

// put appends the record in the order of flowFields. boot is the router's start: v9 counts its times from there.
func (r *record) put(b []byte, x form, boot int64) []byte {
	b = append(append(b, r.src.AsSlice()...), r.dst.AsSlice()...)
	b = be.AppendUint16(be.AppendUint16(b, r.srcPort), r.dstPort)
	b = append(b, r.protocol, r.tos, r.flags)
	if x.changed {
		b = append(b, byte(4+2*b2i(r.src.Is6())))
	}
	b = be.AppendUint32(be.AppendUint32(b, r.in), r.out)
	b = append(b, r.next.AsSlice()...)
	b = be.AppendUint64(be.AppendUint64(b, r.bytes), r.packets)
	if x.format == 9 {
		b = be.AppendUint32(be.AppendUint32(b, uint32(r.start-boot)), uint32(r.end-boot))
	} else {
		b = be.AppendUint64(be.AppendUint64(b, uint64(r.start)), uint64(r.end))
	}
	b = be.AppendUint32(append(b, r.leaving), 0)
	b = be.AppendUint32(be.AppendUint32(b, r.srcAS), r.dstAS)
	if x.sampler {
		b = append(b, 0, 1)
	}
	if x.ends {
		b = append(b, r.reason)
	}
	if x.vendors() {
		b = append(be.AppendUint32(b, 7), 5, 'h', 'e', 'l', 'l', 'o')
	}
	return b
}

func (x form) templateSet() []byte {
	var body []byte
	for family, id := range []uint16{setFlow4, setFlow6} {
		body = append(body, wire.Template(id, x.flowFields(family)...)...)
	}
	if x.format == 9 {
		return wire.Set(0, body)
	}
	return wire.Set(2, body)
}

// optionTemplates describe the two tables that a router sends beside its flows: interface names, and sampling. One that does not say how it
// samples leaves out the rows of the second one.
func optionTemplates(format uint16) []byte {
	if format == 9 {
		names := wire.OptionsV9(setInterfaces, []wire.Field{{ID: 2, Length: 4}}, []wire.Field{{ID: 82, Length: 32}, {ID: 83, Length: 64}})                                               // scope: interface
		return wire.Set(1, append(names, wire.OptionsV9(setSampling, []wire.Field{{ID: 1, Length: 4}}, []wire.Field{{ID: 48, Length: 1}, {ID: 49, Length: 1}, {ID: 50, Length: 4}})...)) // scope: system
	}
	names := wire.OptionsIPFIX(setInterfaces, []wire.Field{{ID: 10, Length: 4}}, []wire.Field{{ID: 82, Length: variable}, {ID: 83, Length: variable}})
	return wire.Set(3, append(names, wire.OptionsIPFIX(setSampling, []wire.Field{{ID: 149, Length: 4}}, []wire.Field{{ID: 304, Length: 2}, {ID: 305, Length: 4}, {ID: 306, Length: 4}})...))
}

// optionData gives both tables. records counts their rows. sampling 0: the router does not say it.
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
	if sampling == 0 {
		return wire.Set(setInterfaces, names), len(r.list)
	}
	rate := be.AppendUint32(nil, domain)
	if format == 9 {
		rate = be.AppendUint32(append(rate[:0], 0, 0, 0, 0, 1, 2), sampling) // sampler 1, random
	} else {
		rate = be.AppendUint32(be.AppendUint32(be.AppendUint16(rate, 1), 1), sampling-1) // one packet, then a gap
	}
	return append(wire.Set(setInterfaces, names), wire.Set(setSampling, rate)...), len(r.list) + 1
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
