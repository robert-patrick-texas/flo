// Package wire makes packets of NetFlow v9 (RFC 3954) and IPFIX (RFC 7011) by hand, for tests and for flogen. It shares no code with the reader, so that a
// mistake in one does not hide the same mistake in the other.
package wire

import (
	"encoding/binary"
	"net/netip"
)

// Field is one field of a template.
type Field struct {
	ID, Length uint16
	Vendor     uint32
}

var be = binary.BigEndian

// U16 and U32 add numbers to b.
func U16(b []byte, v ...uint16) []byte {
	for _, x := range v {
		b = be.AppendUint16(b, x)
	}
	return b
}

func U32(b []byte, v ...uint32) []byte {
	for _, x := range v {
		b = be.AppendUint32(b, x)
	}
	return b
}

// Set puts the head of a set before a body, and fills it up to 4 bytes.
func Set(id uint16, body []byte) []byte {
	for len(body)%4 != 0 {
		body = append(body[:len(body):len(body)], 0)
	}
	return Raw(id, body)
}

// Raw is Set without filling up.
func Raw(id uint16, body []byte) []byte {
	return append(U16(nil, id, uint16(4+len(body))), body...)
}

func fields(b []byte, list []Field) []byte {
	for _, f := range list {
		id := f.ID
		if f.Vendor != 0 {
			id |= 0x8000
		}
		b = U16(b, id, f.Length)
		if f.Vendor != 0 {
			b = U32(b, f.Vendor)
		}
	}
	return b
}

// Template is one template of flow records, for both formats.
func Template(id uint16, list ...Field) []byte { return fields(U16(nil, id, uint16(len(list))), list) }

// OptionsV9 is one template of option data in NetFlow v9, and OptionsIPFIX in IPFIX.
func OptionsV9(id uint16, scope, list []Field) []byte {
	return fields(fields(U16(nil, id, uint16(4*len(scope)), uint16(4*len(list))), scope), list)
}

func OptionsIPFIX(id uint16, scope, list []Field) []byte {
	return fields(fields(U16(nil, id, uint16(len(scope)+len(list)), uint16(len(scope))), scope), list)
}

// Head is what the head of a packet says. Uptime is for NetFlow v9 only.
type Head struct {
	Uptime, Time, Sequence, Domain uint32
}

// V9 and IPFIX make a packet from sets.
func V9(h Head, sets ...[]byte) []byte {
	b := U32(U16(nil, 9, uint16(len(sets))), h.Uptime, h.Time, h.Sequence, h.Domain)
	for _, s := range sets {
		b = append(b, s...)
	}
	return b
}

func IPFIX(h Head, sets ...[]byte) []byte {
	b := U32(U16(nil, 10, 0), h.Time, h.Sequence, h.Domain)
	for _, s := range sets {
		b = append(b, s...)
	}
	be.PutUint16(b[2:], uint16(len(b)))
	return b
}

// Text is a name, filled up with zeros as routers do.
func Text(s string, length int) []byte { return append([]byte(s), make([]byte, length-len(s))...) }

// Flow is a record in the template that FlowV9 and FlowIPFIX describe.
type Flow struct {
	Src, Dst         netip.Addr // both IPv4
	SrcPort, DstPort uint16
	Protocol, TOS    uint8
	Flags            uint8
	In, Out          uint32
	NextHop          netip.Addr
	Bytes, Packets   uint64
	Start, End       int64 // ms, absolute
	Direction        uint8
}

var common = []Field{{ID: 8, Length: 4}, {ID: 12, Length: 4}, {ID: 7, Length: 2}, {ID: 11, Length: 2}, {ID: 4, Length: 1}, {ID: 5, Length: 1},
	{ID: 6, Length: 1}, {ID: 10, Length: 4}, {ID: 14, Length: 4}, {ID: 15, Length: 4}, {ID: 1, Length: 8}, {ID: 2, Length: 8}, {ID: 61, Length: 1}}

// FlowV9 and FlowIPFIX are the templates of Flow.
var (
	FlowV9    = append(common[:len(common):len(common)], Field{ID: 22, Length: 4}, Field{ID: 21, Length: 4})
	FlowIPFIX = append(common[:len(common):len(common)], Field{ID: 152, Length: 8}, Field{ID: 153, Length: 8})
)

// Record adds a flow to b. boot is when the router started, in ms: 0 writes the times of IPFIX.
func (f Flow) Record(b []byte, boot int64) []byte {
	b = append(append(b, f.Src.AsSlice()...), f.Dst.AsSlice()...)
	b = append(U16(b, f.SrcPort, f.DstPort), f.Protocol, f.TOS, f.Flags)
	b = append(U32(b, f.In, f.Out), f.NextHop.AsSlice()...)
	b = append(be.AppendUint64(be.AppendUint64(b, f.Bytes), f.Packets), f.Direction)
	if boot != 0 {
		return U32(b, uint32(f.Start-boot), uint32(f.End-boot))
	}
	return be.AppendUint64(be.AppendUint64(b, uint64(f.Start)), uint64(f.End))
}
