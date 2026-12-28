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
	want := played(t, r)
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
	want := played(t, r)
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

// TestAPacketSaysWhenItLeaves: a sender that is ten seconds behind writes the time of now into each header, as a router does.
func TestAPacketSaysWhenItLeaves(t *testing.T) {
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	to := c.LocalAddr().(*net.UDPAddr).AddrPort()
	send := &Sender{To: [2]netip.AddrPort{to, to}, Live: true}
	defer send.Close()
	word := func(b []byte, at int) int64 { return int64(binary.BigEndian.Uint32(b[at:])) }
	for _, format := range []uint16{9, 10} {
		wanted := time.Now().Unix() - 10
		data := binary.BigEndian.AppendUint16(nil, format)
		if data = append(data, 0, 20); format == 9 {
			data = binary.BigEndian.AppendUint32(data, 5000) // for how long it runs, in ms
		}
		data = append(binary.BigEndian.AppendUint32(data, uint32(wanted)), make([]byte, 12)...)
		if err := send.Send(t.Context(), Packet{Router: &Router{format: format, Address: netip.MustParseAddr("127.0.0.1")}, Seconds: wanted, Data: data}); err != nil {
			t.Fatal(err)
		}
		at := map[uint16]int{9: 8, 10: 4}[format]
		if late := word(data, at) - wanted; late < 10 || late > 12 || format == 9 && word(data, 4) != 5000+1000*late {
			t.Errorf("format %d: a packet that is 10 s late says % x", format, data)
		}
	}
}

// TestAhead: the packets that wait leave in their order, and a fault of one ends the run.
func TestAhead(t *testing.T) {
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetReadBuffer(8 << 20)
	to := c.LocalAddr().(*net.UDPAddr).AddrPort()
	send := &Sender{To: [2]netip.AddrPort{to, to}}
	defer send.Close()
	router := &Router{format: 10, Address: netip.MustParseAddr("127.0.0.1")}
	put, finish := send.Ahead(t.Context())
	for i := range byte(200) {
		if err := put(Packet{Router: router, Data: []byte{i}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := finish(); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	for i := range byte(200) {
		b := make([]byte, 2)
		if n, err := c.Read(b); n != 1 || err != nil || b[0] != i {
			t.Fatalf("packet %d is % x, %v", i, b[:n], err)
		}
	}
	put, finish = send.Ahead(t.Context())
	stranger := &Router{Name: "far", format: 10, Address: netip.MustParseAddr("203.0.113.1")}
	for range 10_000_000 {
		if err = put(Packet{Router: stranger, Data: []byte{1}}); err != nil {
			break
		}
	}
	if last := finish(); err == nil || last == nil {
		t.Errorf("a router that cannot send ends the run with %v and %v", err, last)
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
