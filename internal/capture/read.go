package capture

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"time"
)

var be, le = binary.BigEndian, binary.LittleEndian

// The kinds of network that a file can come from.
const (
	linkLoop     = 0   // BSD loopback
	linkEthernet = 1   // with VLAN tags or without
	linkIP       = 101 // bare IP packets: what flo writes
	linkCooked   = 113 // tcpdump -i any, first version
	linkCooked2  = 276
)

// maxPacket is more than any capture tool keeps of one packet.
const maxPacket = 256 << 10

// ErrPcapNG says that a file has the newer form.
var ErrPcapNG = errors.New("this is a pcapng file, and flo reads pcap: convert it with tcpdump -r in.pcapng -w out.pcap")

// Reader reads the UDP packets of a pcap file. What it leaves out is counted.
type Reader struct {
	Skipped   int // not UDP over IP
	Fragments int // one packet in pieces: not joined
	Cut       int // the file has only a part of the packet

	in    *bufio.Reader
	order binary.ByteOrder
	nano  bool
	link  uint32
	buf   []byte
}

// NewReader reads the head of a file.
func NewReader(in io.Reader) (*Reader, error) {
	r := &Reader{in: bufio.NewReaderSize(in, 1<<20)}
	var h [24]byte
	switch _, err := io.ReadFull(r.in, h[:]); {
	case err == io.EOF || err == io.ErrUnexpectedEOF:
		return nil, errors.New("the file ends before its first packet")
	case err != nil:
		return nil, fmt.Errorf("the file cannot be read: %w", err)
	}
	switch be.Uint32(h[:]) {
	case 0xa1b2c3d4:
		r.order = be
	case 0xa1b23c4d:
		r.order, r.nano = be, true
	case 0xd4c3b2a1:
		r.order = le
	case 0x4d3cb2a1:
		r.order, r.nano = le, true
	case 0x0a0d0d0a:
		return nil, ErrPcapNG
	default:
		return nil, errors.New("this is not a pcap file")
	}
	switch r.link = r.order.Uint32(h[20:]) & 0xffff; r.link {
	case linkLoop, linkEthernet, linkIP, linkCooked, linkCooked2:
		return r, nil
	}
	return nil, fmt.Errorf("the capture is of a kind of network that flo does not read (link type %d)", r.link)
}

// Next gives the next UDP packet. At the end it gives io.EOF, and io.ErrUnexpectedEOF for a file that is cut.
func (r *Reader) Next() (Datagram, error) {
	for {
		var h [16]byte
		if _, err := io.ReadFull(r.in, h[:]); err != nil {
			return Datagram{}, err
		}
		n, whole := r.order.Uint32(h[8:]), r.order.Uint32(h[12:])
		if n > maxPacket {
			return Datagram{}, fmt.Errorf("the file is damaged: it has a packet of %d bytes", n)
		}
		if cap(r.buf) < int(n) {
			r.buf = make([]byte, n)
		}
		b := r.buf[:n]
		if _, err := io.ReadFull(r.in, b); err != nil {
			return Datagram{}, io.ErrUnexpectedEOF
		}
		if n < whole {
			r.Cut++
			continue
		}
		part := int64(r.order.Uint32(h[4:]))
		if !r.nano {
			part *= 1000
		}
		d := Datagram{At: time.Unix(int64(r.order.Uint32(h[:])), part)}
		ip, ok := r.strip(b)
		if !ok {
			r.Skipped++
			continue
		}
		switch udp, piece := r.ip(ip, &d); {
		case piece:
			r.Fragments++
		case len(udp) < 8 || int(be.Uint16(udp[4:])) != len(udp):
			r.Skipped++
		default:
			d.From, d.To = netip.AddrPortFrom(d.From.Addr(), be.Uint16(udp)), netip.AddrPortFrom(d.To.Addr(), be.Uint16(udp[2:]))
			d.Data = udp[8:]
			return d, nil
		}
	}
}

// strip takes off the head that the network put before the IP packet.
func (r *Reader) strip(b []byte) ([]byte, bool) {
	kind := uint16(0)
	switch r.link {
	case linkEthernet:
		at := 12
		for len(b) >= at+4 && (be.Uint16(b[at:]) == 0x8100 || be.Uint16(b[at:]) == 0x88a8) {
			at += 4
		}
		if len(b) < at+2 {
			return nil, false
		}
		kind, b = be.Uint16(b[at:]), b[at+2:]
	case linkCooked, linkCooked2:
		size, at := 16, 14
		if r.link == linkCooked2 {
			size, at = 20, 0
		}
		if len(b) < size {
			return nil, false
		}
		kind, b = be.Uint16(b[at:]), b[size:]
	case linkLoop:
		if len(b) < 4 {
			return nil, false
		}
		b = b[4:]
	}
	return b, len(b) > 0 && (kind == 0 || (kind == 0x0800 && b[0]>>4 == 4) || (kind == 0x86dd && b[0]>>4 == 6))
}

// ip gives the UDP part of an IP packet, or nil. piece says that it is a fragment.
func (r *Reader) ip(b []byte, d *Datagram) (udp []byte, piece bool) {
	const protocolUDP, fragment = 17, 44
	switch {
	case b[0]>>4 == 4 && len(b) >= 20:
		head, all := int(b[0]&15)*4, int(be.Uint16(b[2:]))
		if head < 20 || all < head || len(b) < all || b[9] != protocolUDP {
			return nil, false
		}
		if be.Uint16(b[6:])&0x3fff != 0 {
			return nil, true
		}
		d.From = netip.AddrPortFrom(netip.AddrFrom4([4]byte(b[12:16])), 0)
		d.To = netip.AddrPortFrom(netip.AddrFrom4([4]byte(b[16:20])), 0)
		return b[head:all], false
	case b[0]>>4 == 6 && len(b) >= 40:
		all := 40 + int(be.Uint16(b[4:]))
		if b[6] == fragment {
			return nil, true
		}
		if b[6] != protocolUDP || len(b) < all {
			return nil, false
		}
		d.From = netip.AddrPortFrom(netip.AddrFrom16([16]byte(b[8:24])), 0)
		d.To = netip.AddrPortFrom(netip.AddrFrom16([16]byte(b[24:40])), 0)
		return b[40:all], false
	}
	return nil, false
}
