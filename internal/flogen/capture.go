package flogen

import (
	"bufio"
	"encoding/binary"
	"io"
	"net/netip"
)

// Ports of the two formats at the collector.
const (
	portV9    = 2055
	portIPFIX = 4739
)

// Port is where the collector takes the packets of this router.
func (r *Router) Port() uint16 {
	if r.format == 9 {
		return portV9
	}
	return portIPFIX
}

// Capture writes a classic pcap file of bare IP packets (link type 101), as tcpdump would write it at the collector.
type Capture struct {
	w  *bufio.Writer
	to netip.Addr
	b  []byte
}

// NewCapture begins a file. to is the address of the collector.
func NewCapture(w io.Writer, to netip.Addr) (*Capture, error) {
	c := &Capture{w: bufio.NewWriterSize(w, 1<<20), to: to}
	le := binary.LittleEndian
	b := le.AppendUint16(le.AppendUint16(le.AppendUint32(nil, 0xa1b2c3d4), 2), 4)
	for _, v := range []uint32{0, 0, 262144, 101} {
		b = le.AppendUint32(b, v)
	}
	_, err := c.w.Write(b)
	return c, err
}

// Write adds one export packet, with the headers of IP and UDP. A checksum of 0 in UDP means that there is none.
func (c *Capture) Write(p Packet) error {
	udp := 8 + len(p.Data)
	ip := be.AppendUint16([]byte{0x45, 0}, uint16(20+udp))
	ip = append(ip, 0, 0, 0x40, 0, 64, 17, 0, 0)
	ip = append(append(ip, p.Router.Address.AsSlice()...), c.to.AsSlice()...)
	sum := uint32(0)
	for i := 0; i < len(ip); i += 2 {
		sum += uint32(be.Uint16(ip[i:]))
	}
	for sum > 0xffff {
		sum = sum>>16 + sum&0xffff
	}
	be.PutUint16(ip[10:], ^uint16(sum))
	ip = be.AppendUint16(be.AppendUint16(ip, 40000+uint16(p.Router.ID)), p.Router.Port())
	ip = append(be.AppendUint16(ip, uint16(udp)), 0, 0)
	le := binary.LittleEndian
	c.b = le.AppendUint32(le.AppendUint32(c.b[:0], uint32(p.Seconds)), 1000)
	c.b = le.AppendUint32(le.AppendUint32(c.b, uint32(20+udp)), uint32(20+udp))
	c.b = append(append(c.b, ip...), p.Data...)
	_, err := c.w.Write(c.b)
	return err
}

// Close writes what is left. The file itself belongs to the caller.
func (c *Capture) Close() error { return c.w.Flush() }
