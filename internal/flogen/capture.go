package flogen

import (
	"bufio"
	"io"
	"net/netip"
	"time"

	"github.com/robert-patrick-texas/flo/internal/capture"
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

// Capture writes a pcap file, as tcpdump would write it at the collector.
type Capture struct {
	w  *bufio.Writer
	to netip.Addr
	b  []byte
}

// NewCapture begins a file. to is the address of the collector.
func NewCapture(w io.Writer, to netip.Addr) (*Capture, error) {
	c := &Capture{w: bufio.NewWriterSize(w, 1<<20), to: to}
	return c, capture.WriteHead(c.w)
}

// Write adds one export packet. Each router sends from a port of its own.
func (c *Capture) Write(p Packet) error {
	c.b = capture.Append(c.b[:0], capture.Datagram{At: time.Unix(p.Seconds, int64(time.Millisecond)), Data: p.Data,
		From: netip.AddrPortFrom(p.Router.Address, 40000+uint16(p.Router.ID)), To: netip.AddrPortFrom(c.to, p.Router.Port())})
	_, err := c.w.Write(c.b)
	return err
}

// Close writes what is left. The file itself belongs to the caller.
func (c *Capture) Close() error { return c.w.Flush() }
