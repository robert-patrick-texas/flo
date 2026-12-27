package snmptest

import (
	"encoding/binary"
	"errors"
	"slices"
)

// The part of BER (X.690) that SNMP needs, written for this agent alone: a mistake in the library that flo asks with must not
// be hidden by the same mistake here.

const (
	tInteger   = 0x02
	tString    = 0x04
	tNull      = 0x05
	tOID       = 0x06
	tSequence  = 0x30
	tAddress   = 0x40
	tCounter32 = 0x41
	tGauge32   = 0x42
	tTicks     = 0x43
	tCounter64 = 0x46

	tNoSuchInstance = 0x81
	tEndOfMib       = 0x82

	tGet      = 0xa0
	tGetNext  = 0xa1
	tResponse = 0xa2
	tGetBulk  = 0xa5
	tReport   = 0xa8
)

func tlv(tag byte, parts ...[]byte) []byte {
	body := slices.Concat(parts...)
	n := len(body)
	switch {
	case n < 0x80:
		return append([]byte{tag, byte(n)}, body...)
	case n < 0x100:
		return append([]byte{tag, 0x81, byte(n)}, body...)
	default:
		return append([]byte{tag, 0x82, byte(n >> 8), byte(n)}, body...)
	}
}

// integer writes a number with as few bytes as it needs, and never as a negative one.
func integer(tag byte, n uint64) []byte {
	raw := binary.BigEndian.AppendUint64([]byte{0}, n)
	for len(raw) > 1 && raw[0] == 0 && raw[1] < 0x80 {
		raw = raw[1:]
	}
	return tlv(tag, raw)
}

func oid(numbers []uint32) []byte {
	body := []byte{byte(numbers[0]*40 + numbers[1])}
	for _, n := range numbers[2:] {
		part := []byte{byte(n & 0x7f)}
		for n >>= 7; n > 0; n >>= 7 {
			part = append(part, byte(n&0x7f)|0x80)
		}
		slices.Reverse(part)
		body = append(body, part...)
	}
	return tlv(tOID, body)
}

var errBER = errors.New("not BER")

// reader takes values from the front of its bytes. The first mistake stays in err.
type reader struct {
	b   []byte
	err error
}

func (r *reader) next() (tag byte, body []byte) {
	if r.err != nil || len(r.b) < 2 {
		r.err = errBER
		return 0, nil
	}
	tag, n, rest := r.b[0], int(r.b[1]), r.b[2:]
	if n >= 0x80 {
		size := n & 0x7f
		if size > 2 || len(rest) < size {
			r.err = errBER
			return 0, nil
		}
		n = 0
		for _, b := range rest[:size] {
			n = n<<8 | int(b)
		}
		rest = rest[size:]
	}
	if n > len(rest) {
		r.err = errBER
		return 0, nil
	}
	r.b = rest[n:]
	return tag, rest[:n]
}

func (r *reader) want(tag byte) []byte {
	got, body := r.next()
	if got != tag {
		r.err = errBER
	}
	return body
}

func (r *reader) inside(tag byte) *reader { return &reader{b: r.want(tag), err: r.err} }

func (r *reader) number() int {
	n := 0
	for _, b := range r.want(tInteger) {
		n = n<<8 | int(b)
	}
	return n
}

func (r *reader) oid() []uint32 {
	body := r.want(tOID)
	if len(body) == 0 {
		return nil
	}
	out, n := []uint32{uint32(body[0]) / 40, uint32(body[0]) % 40}, uint32(0)
	for _, b := range body[1:] {
		n = n<<7 | uint32(b&0x7f)
		if b < 0x80 {
			out, n = append(out, n), 0
		}
	}
	return out
}
