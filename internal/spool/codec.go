package spool

import (
	"encoding/binary"
	"errors"
	"net/netip"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// A flow on disk is its length and then its fields, one after the other. Small numbers take one byte, so a flow takes
// about 80 bytes. A field is only ever added at the end: this release then reads an older file, where the field is
// missing and becomes 0, and the release before reads this file and passes over what it does not know.

// writer adds fields to b.
type writer struct{ b []byte }

func (w *writer) uint(v uint64) { w.b = binary.AppendUvarint(w.b, v) }
func (w *writer) int(v int64)   { w.b = binary.AppendVarint(w.b, v) }
func (w *writer) text(s string) { w.uint(uint64(len(s))); w.b = append(w.b, s...) }

// addr writes 0, 4 or 16 and as many bytes.
func (w *writer) addr(a netip.Addr) {
	switch {
	case a.Is4():
		v := a.As4()
		w.b = append(append(w.b, 4), v[:]...)
	case a.IsValid():
		v := a.As16()
		w.b = append(append(w.b, 16), v[:]...)
	default:
		w.b = append(w.b, 0)
	}
}

func (w *writer) facts(f *model.Facts) {
	w.uint(uint64(f.Range))
	w.uint(uint64(f.Site))
	w.b = append(w.b, byte(f.Scope), byte(f.Class))
	w.uint(uint64(f.AS))
}

func bit(b bool) byte {
	if b {
		return 1
	}
	return 0
}

// flow writes f. Times are written as differences, from base on.
func (w *writer) flow(f *model.Flow, base int64) {
	w.uint(uint64(f.Router))
	w.uint(uint64(f.Domain))
	w.int(f.Received - base)
	w.int(f.Received - f.Exported)
	w.int(f.Exported - f.End)
	w.int(f.End - f.Start)
	w.int(f.ClockShift)
	w.addr(f.Src)
	w.addr(f.Dst)
	w.addr(f.NextHop)
	w.b = binary.LittleEndian.AppendUint16(w.b, f.SrcPort)
	w.b = binary.LittleEndian.AppendUint16(w.b, f.DstPort)
	w.b = append(w.b, f.Protocol, f.DSCP, bit(f.Leaving), byte(f.InRole), byte(f.Mark), byte(f.Initiator))
	w.uint(uint64(f.TCPFlags))
	w.uint(uint64(f.VRF))
	w.uint(f.Bytes)
	w.uint(f.Packets)
	w.uint(uint64(f.InIf))
	w.uint(uint64(f.OutIf))
	w.uint(uint64(f.SrcAS))
	w.uint(uint64(f.DstAS))
	w.text(f.App)
	w.facts(&f.SrcFacts)
	w.facts(&f.DstFacts)
	w.uint(uint64(f.Category))
	w.uint(uint64(f.Rule))
	w.uint(uint64(f.Settings))
	w.uint(uint64(len(f.Tags)))
	for _, t := range f.Tags {
		w.uint(uint64(t))
	}
	w.int(f.Clock - f.ClockShift) // at the end: a batch of an older release has none, and that reads as 0
	w.int(f.Before)
}

// encodeFlows makes the payload of a frame of flows.
func encodeFlows(flows []model.Flow) []byte {
	base := flows[0].Received
	out := writer{make([]byte, 0, 100*len(flows))}
	out.int(base)
	var one writer
	for i := range flows {
		one.b = one.b[:0]
		one.flow(&flows[i], base)
		out.uint(uint64(len(one.b)))
		out.b = append(out.b, one.b...)
	}
	return out.b
}

// reader takes fields from b. Past the end every field is 0. bad says that a field was cut in two: the checksum of
// the frame was right, so a program wrote it wrong.
type reader struct {
	b     []byte
	bad   bool
	words map[string]string // each name once in memory, and not once for each flow
}

func (r *reader) take(n int) []byte {
	if n > len(r.b) {
		r.bad = r.bad || len(r.b) > 0
		r.b = nil
		return nil
	}
	out := r.b[:n]
	r.b = r.b[n:]
	return out
}

func (r *reader) byte() byte {
	if b := r.take(1); b != nil {
		return b[0]
	}
	return 0
}

func (r *reader) uint16() uint16 {
	if b := r.take(2); b != nil {
		return binary.LittleEndian.Uint16(b)
	}
	return 0
}

func (r *reader) uint() uint64 {
	v, n := binary.Uvarint(r.b)
	r.skip(n)
	return v
}

func (r *reader) int() int64 {
	v, n := binary.Varint(r.b)
	r.skip(n)
	return v
}

func (r *reader) skip(n int) {
	if n <= 0 {
		r.take(len(r.b) + 1)
		return
	}
	r.b = r.b[n:]
}

func (r *reader) addr() netip.Addr {
	a, _ := netip.AddrFromSlice(r.take(int(r.byte()))) // no bytes: the address that says "none"
	return a
}

func (r *reader) text() string {
	b := r.take(int(min(r.uint(), uint64(len(r.b)+1))))
	s, ok := r.words[string(b)]
	if !ok {
		s = string(b)
		r.words[s] = s
	}
	return s
}

func (r *reader) facts(f *model.Facts) {
	f.Range = uint32(r.uint())
	f.Site = uint32(r.uint())
	f.Scope, f.Class = model.Scope(r.byte()), model.Class(r.byte())
	f.AS = uint32(r.uint())
}

func (r *reader) flow(f *model.Flow, base int64) {
	f.Router, f.Domain = uint32(r.uint()), uint32(r.uint())
	f.Received = base + r.int()
	f.Exported = f.Received - r.int()
	f.End = f.Exported - r.int()
	f.Start = f.End - r.int()
	f.ClockShift = r.int()
	f.Src, f.Dst, f.NextHop = r.addr(), r.addr(), r.addr()
	f.SrcPort, f.DstPort = r.uint16(), r.uint16()
	f.Protocol, f.DSCP, f.Leaving = r.byte(), r.byte(), r.byte() == 1
	f.InRole, f.Mark, f.Initiator = model.Role(r.byte()), model.Mark(r.byte()), model.Initiator(r.byte())
	f.TCPFlags, f.VRF = uint16(r.uint()), uint32(r.uint())
	f.Bytes, f.Packets = r.uint(), r.uint()
	f.InIf, f.OutIf = uint32(r.uint()), uint32(r.uint())
	f.SrcAS, f.DstAS = uint32(r.uint()), uint32(r.uint())
	f.App = r.text()
	r.facts(&f.SrcFacts)
	r.facts(&f.DstFacts)
	f.Category, f.Rule, f.Settings = uint16(r.uint()), uint32(r.uint()), uint32(r.uint())
	if n := r.uint(); n > 0 && n <= uint64(len(r.b)) {
		f.Tags = make([]uint32, n)
		for i := range f.Tags {
			f.Tags[i] = uint32(r.uint())
		}
	} else if n > 0 {
		r.bad = true
	}
	f.Clock = f.ClockShift
	if len(r.b) > 0 {
		f.Clock += r.int()
	}
	if len(r.b) > 0 {
		f.Before = r.int()
	}
}

var errContent = errors.New("the content does not fit its checksum: a fault of the program that wrote it")

// decodeFlows adds the n flows of a frame to out.
func decodeFlows(payload []byte, n int, words map[string]string, out []model.Flow) ([]model.Flow, error) {
	all := reader{b: payload, words: words}
	base := all.int()
	for range n {
		one := reader{b: all.take(int(min(all.uint(), uint64(len(all.b)+1)))), words: words}
		if len(one.b) == 0 || all.bad {
			return out, errContent
		}
		var f model.Flow
		if one.flow(&f, base); one.bad {
			return out, errContent
		}
		out = append(out, f)
	}
	return out, nil
}
