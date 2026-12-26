package flogen

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/netsampler/goflow2/v2/decoders/netflow"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestAnotherDecoder gives every packet to GoFlow2, which knows nothing of this package: records, bytes and packets are
// those that the truth says each router sent, and no set is left unread.
func TestAnotherDecoder(t *testing.T) {
	s := load(t, "case-vendor-fields")
	stores := map[*Router]netflow.NetFlowTemplateSystem{}
	got, options := map[string]model.Amount{}, map[uint16]int{}
	r := &Run{Scenario: s, OnPacket: func(p Packet) error {
		if stores[p.Router] == nil {
			stores[p.Router] = netflow.CreateTemplateSystem()
		}
		var v9 netflow.NFv9Packet
		var ipfix netflow.IPFIXPacket
		if err := netflow.DecodeMessageVersion(bytes.NewBuffer(p.Data), stores[p.Router], &v9, &ipfix); err != nil {
			t.Fatalf("%s: %v", p.Router.Name, err)
		}
		a := got[p.Router.Name]
		for _, set := range append(v9.FlowSets, ipfix.FlowSets...) {
			switch set := set.(type) {
			case netflow.DataFlowSet:
				for _, rec := range set.Records {
					a.Flows++
					for _, f := range rec.Values {
						switch v, _ := f.Value.([]byte); f.Type {
						case 1:
							a.Bytes += num(v)
						case 2:
							a.Packets += num(v)
						}
					}
				}
			case netflow.OptionsDataFlowSet:
				options[p.Router.format] += len(set.Records)
			case netflow.RawFlowSet:
				t.Fatalf("%s: a set without a template", p.Router.Name)
			}
		}
		got[p.Router.Name] = a
		return nil
	}}
	if err := r.Prepare(); err != nil {
		t.Fatal(err)
	}
	want, err := r.Play(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range want.Sent {
		if got[x.Router] != x.Amount || x.Amount.Flows == 0 {
			t.Errorf("%s: GoFlow2 read %+v, and the truth says %+v", x.Router, got[x.Router], x.Amount)
		}
	}
	if options[9] == 0 || options[10] == 0 {
		t.Errorf("rows of the option tables by format: %v", options)
	}
}

// TestSendAndCapture sends a scenario to a socket and writes it to a file: both hold every packet that the truth names.
func TestSendAndCapture(t *testing.T) {
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetReadBuffer(8 << 20) // the rate is low enough without it
	to := c.LocalAddr().(*net.UDPAddr).AddrPort()
	var file bytes.Buffer
	capture, err := NewCapture(&file, netip.MustParseAddr("192.0.2.250"))
	if err != nil {
		t.Fatal(err)
	}
	send := &Sender{To: [2]netip.AddrPort{to, to}, Rate: 50_000}
	defer send.Close()
	senders, received := map[netip.Addr]int{}, 0
	buf := make([]byte, 2000)
	r := &Run{Scenario: load(t, "case-copies"), Loopback: true}
	r.OnPacket = func(p Packet) error {
		if err := capture.Write(p); err != nil {
			return err
		}
		if err := send.Send(t.Context(), p); err != nil {
			return err
		}
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Second)) // a socket that is open takes a deadline
		n, from, err := c.ReadFromUDPAddrPort(buf)
		if err != nil || !bytes.Equal(buf[:n], p.Data) {
			t.Fatalf("read %d bytes, %v", n, err)
		}
		senders[from.Addr()]++
		received++
		return nil
	}
	if err := r.Prepare(); err != nil {
		t.Fatal(err)
	}
	want, err := r.Play(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	sent, copied, records := uint64(0), uint64(0), uint64(0)
	for _, x := range want.Sent {
		sent, copied, records = sent+x.Packets, copied+x.Copied, records+x.Amount.Flows
	}
	if r.Records != records {
		t.Errorf("the run counts %d records, and the truth has %d without the copies", r.Records, records)
	}
	if uint64(received) != sent+copied || copied == 0 || len(senders) != len(r.Network.Routers) {
		t.Errorf("%d packets from %d addresses, and the truth has %d and %d twice from %d routers", received, len(senders), sent, copied, len(r.Network.Routers))
	}
	if err := capture.Close(); err != nil {
		t.Fatal(err)
	}
	if n := countCapture(t, &file); n != received {
		t.Errorf("the file has %d packets, and %d were sent", n, received)
	}
}

func countCapture(t *testing.T, r io.Reader) (n int) {
	t.Helper()
	head := make([]byte, 24)
	if _, err := io.ReadFull(r, head); err != nil || binary.LittleEndian.Uint32(head) != 0xa1b2c3d4 || head[20] != 101 {
		t.Fatalf("the header of the file: % x, %v", head, err)
	}
	for ; ; n++ {
		if _, err := io.ReadFull(r, head[:16]); err != nil {
			return n
		}
		b := make([]byte, binary.LittleEndian.Uint32(head[8:]))
		if _, err := io.ReadFull(r, b); err != nil {
			t.Fatal(err)
		}
		sum := uint32(0)
		for i := 0; i < 20; i += 2 {
			sum += uint32(be.Uint16(b[i:]))
		}
		if sum>>16+sum&0xffff != 0xffff || int(be.Uint16(b[24:])) != len(b)-20 {
			t.Fatalf("packet %d has a wrong header: % x", n, b[:28])
		}
	}
}
