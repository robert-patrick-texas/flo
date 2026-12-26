package capture

import (
	"io"
	"net/netip"
)

// headSize and packetHead are what the file and each packet need beside the IP packet.
const (
	headSize   = 24
	packetHead = 16
)

// WriteHead begins a pcap file of bare IP packets, with times in millionths of a second.
func WriteHead(w io.Writer) error {
	b := le.AppendUint16(le.AppendUint16(le.AppendUint32(nil, 0xa1b2c3d4), 2), 4)
	for _, v := range []uint32{0, 0, maxPacket, linkIP} {
		b = le.AppendUint32(b, v)
	}
	_, err := w.Write(b)
	return err
}

// Append adds one packet to b in the form of the file. The kernel gives flo only the payload, so the IP and UDP heads are
// made again from the addresses. A checksum of 0 in UDP means that there is none.
func Append(b []byte, d Datagram) []byte {
	from, to := d.From.Addr().Unmap(), d.To.Addr().Unmap()
	if from.Is4() != to.Is4() { // the socket listens on every address, and says so in IPv6
		to = netip.IPv6Unspecified()
		if from.Is4() {
			to = netip.IPv4Unspecified()
		}
	}
	udp := 8 + len(d.Data)
	size := 40 + udp
	if from.Is4() {
		size = 20 + udp
	}
	b = le.AppendUint32(le.AppendUint32(b, uint32(d.At.Unix())), uint32(d.At.Nanosecond()/1000))
	b = le.AppendUint32(le.AppendUint32(b, uint32(size)), uint32(size))
	ip := len(b)
	if from.Is4() {
		b = be.AppendUint16(append(b, 0x45, 0), uint16(size))
		b = append(b, 0, 0, 0x40, 0, 64, 17, 0, 0)
	} else {
		b = be.AppendUint16(append(b, 0x60, 0, 0, 0), uint16(udp))
		b = append(b, 17, 64)
	}
	b = append(append(b, from.AsSlice()...), to.AsSlice()...)
	if from.Is4() {
		be.PutUint16(b[ip+10:], checksum(b[ip:]))
	}
	b = be.AppendUint16(be.AppendUint16(be.AppendUint16(b, d.From.Port()), d.To.Port()), uint16(udp))
	return append(append(b, 0, 0), d.Data...)
}

// checksum is that of an IPv4 head whose own field is 0.
func checksum(head []byte) uint16 {
	sum := uint32(0)
	for i := 0; i < len(head); i += 2 {
		sum += uint32(be.Uint16(head[i:]))
	}
	for sum > 0xffff {
		sum = sum>>16 + sum&0xffff
	}
	return ^uint16(sum)
}
