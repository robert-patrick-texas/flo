package capture

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/iotest"
	"time"
)

var (
	at = time.Unix(1_798_000_000, 5000).UTC()
	v4 = Datagram{At: at, From: netip.MustParseAddrPort("192.0.2.1:5000"), To: netip.MustParseAddrPort("192.0.2.9:2055"), Data: []byte("hello")}
	v6 = Datagram{At: at, From: netip.MustParseAddrPort("[2001:db8::1]:5000"), To: netip.MustParseAddrPort("[2001:db8::9]:4739"), Data: []byte("hello")}
)

// file makes a capture as another tool would write it.
func file(order binary.AppendByteOrder, link uint32, packets ...[]byte) []byte {
	b := append(order.AppendUint32(nil, 0xa1b2c3d4), make([]byte, 16)...)
	b = order.AppendUint32(b, link)
	for _, p := range packets {
		for _, v := range []uint32{uint32(at.Unix()), 5, uint32(len(p)), uint32(len(p))} {
			b = order.AppendUint32(b, v)
		}
		b = append(b, p...)
	}
	return b
}

func ip(d Datagram) []byte { return Append(nil, d)[packetHead:] }

func TestTheFormsOfAFile(t *testing.T) {
	cat := func(p ...[]byte) []byte { return bytes.Join(p, nil) }
	mac := make([]byte, 12)
	for _, c := range []struct {
		name string
		file []byte
		want Datagram
	}{
		{"bare IPv4", file(binary.LittleEndian, linkIP, ip(v4)), v4},
		{"bare IPv6, the other byte order", file(binary.BigEndian, linkIP, ip(v6)), v6},
		{"Ethernet, filled up", file(binary.LittleEndian, linkEthernet, cat(mac, []byte{8, 0}, ip(v4), make([]byte, 9))), v4},
		{"two VLAN tags, IPv6", file(binary.LittleEndian, linkEthernet, cat(mac, []byte{0x88, 0xa8, 0, 1, 0x81, 0, 0, 2, 0x86, 0xdd}, ip(v6))), v6},
		{"any interface of Linux", file(binary.LittleEndian, linkCooked, cat(make([]byte, 14), []byte{8, 0}, ip(v4))), v4},
		{"any interface, second version", file(binary.LittleEndian, linkCooked2, cat([]byte{8, 0}, make([]byte, 18), ip(v4))), v4},
	} {
		r, err := NewReader(bytes.NewReader(c.file))
		if err != nil {
			t.Fatal(c.name, err)
		}
		d, err := r.Next()
		if err != nil || d.From != c.want.From || d.To != c.want.To || !bytes.Equal(d.Data, c.want.Data) || !d.At.Equal(at) {
			t.Errorf("%s: %+v, %v", c.name, d, err)
		}
		if _, err := r.Next(); err != io.EOF {
			t.Errorf("%s: at the end %v", c.name, err)
		}
	}
}

// The sum of an IPv4 head with its own checksum is 0.
func TestTheHeadOfIPv4(t *testing.T) {
	if head := ip(v4)[:20]; checksum(head) != 0 || head[10]|head[11] == 0 {
		t.Errorf("% x", head)
	}
}

func TestWhatAFileLeavesOut(t *testing.T) {
	piece, tcp := ip(v4), ip(v4)
	piece[6], tcp[9] = 0x20, 6
	short := file(binary.LittleEndian, linkIP, ip(v4))
	binary.LittleEndian.PutUint32(short[headSize+12:], 99) // the packet was longer than what is there
	r, err := NewReader(bytes.NewReader(append(short, file(binary.LittleEndian, linkIP, piece, tcp, []byte{0x45}, ip(v6))[headSize:]...)))
	if err != nil {
		t.Fatal(err)
	}
	if d, err := r.Next(); err != nil || d.From != v6.From || r.Cut != 1 || r.Fragments != 1 || r.Skipped != 2 {
		t.Errorf("%+v, %v: cut %d, pieces %d, skipped %d", d, err, r.Cut, r.Fragments, r.Skipped)
	}
	for name, in := range map[string]io.Reader{"the file ends before its first packet": bytes.NewReader(make([]byte, 9)), "the file cannot be read: it is a folder": iotest.ErrReader(errors.New("it is a folder"))} {
		if _, err := NewReader(in); err == nil || err.Error() != name {
			t.Errorf("%v, want %s", err, name)
		}
	}
	if _, err := NewReader(bytes.NewReader(append([]byte{0x0a, 0x0d, 0x0d, 0x0a}, make([]byte, 40)...))); !errors.Is(err, ErrPcapNG) {
		t.Errorf("pcapng: %v", err)
	}
	large := file(binary.LittleEndian, linkIP, nil)
	binary.LittleEndian.PutUint32(large[headSize+8:], 256<<10+1)
	r, _ = NewReader(bytes.NewReader(large))
	if _, err := r.Next(); err == nil || err.Error() != "the file is damaged: it has a packet of 262145 bytes" {
		t.Errorf("a packet that is too large: %v", err)
	}
	whole := file(binary.LittleEndian, linkIP, ip(v4))
	r, _ = NewReader(bytes.NewReader(whole[:len(whole)-2]))
	if _, err := r.Next(); err != io.ErrUnexpectedEOF {
		t.Errorf("a file that is cut: %v", err)
	}
}

func readAll(t *testing.T, path string) (out []Datagram) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r, err := NewReader(f)
	for err == nil {
		var d Datagram
		if d, err = r.Next(); err == nil {
			d.Data = bytes.Clone(d.Data)
			out = append(out, d)
		}
	}
	if err != io.EOF {
		t.Fatal(err)
	}
	return out
}

func TestARecording(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "capture")
	r := NewRecorder(dir)
	r.See(v4) // nobody asked: nothing happens
	if r.Status() != nil || r.Stop() != nil {
		t.Error("there is a capture that nobody began")
	}
	if err := r.Start(Request{File: "a.pcap", Bytes: 1 << 20, From: v4.From.Addr()}); err != nil {
		t.Fatal(err)
	}
	if r.Start(Request{File: "b.pcap", Bytes: 1 << 20}) == nil {
		t.Error("two captures run at once")
	}
	for range 100 {
		r.See(v4)
		r.See(v6) // not asked for
	}
	if err := r.Stop(); err != nil {
		t.Fatal(err)
	}
	got := readAll(t, filepath.Join(dir, "a.pcap"))
	if len(got) != 100 || got[0].From != v4.From || got[0].To != v4.To || string(got[0].Data) != "hello" || !got[0].At.Equal(at) {
		t.Errorf("%d packets, the first one %+v", len(got), got[0])
	}
	if s := r.Status(); s.Running || s.Packets != 100 || s.Missed != 0 {
		t.Errorf("%+v", s)
	}
	info, err := os.Stat(filepath.Join(dir, "a.pcap"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("%v, %v: only flod may read it", info.Mode(), err)
	}
	for _, name := range []string{"a.pcap", "../b.pcap", "", ".b", "/tmp/b"} {
		if r.Start(Request{File: name, Bytes: 1 << 20}) == nil {
			t.Errorf("a capture named %q began", name)
		}
	}
}

func TestARecordingStopsAtItsLimits(t *testing.T) {
	dir := t.TempDir()
	r := NewRecorder(dir)
	if err := r.Start(Request{File: "size.pcap", Bytes: 2000}); err != nil {
		t.Fatal(err)
	}
	for range 1000 {
		r.See(v6)
	}
	<-r.last.done // by itself
	if info, err := os.Stat(filepath.Join(dir, "size.pcap")); err != nil || info.Size() > 2000 || info.Size() < 1500 {
		t.Errorf("%d bytes, %v", info.Size(), err)
	}
	if err := r.Start(Request{File: "time.pcap", Bytes: 2000, Seconds: 1}); err != nil {
		t.Fatal(err)
	}
	<-r.last.done
	if len(readAll(t, filepath.Join(dir, "time.pcap"))) != 0 || r.Start(Request{File: "x.pcap", Bytes: 2000, Seconds: 1 << 40}) == nil {
		t.Error("a capture without packets, or without an end")
	}
}

func FuzzRead(f *testing.F) {
	for _, link := range []uint32{linkLoop, linkEthernet, linkIP, linkCooked, linkCooked2} {
		f.Add(file(binary.LittleEndian, link, append(make([]byte, 14), ip(v4)...), ip(v6)))
	}
	f.Fuzz(func(_ *testing.T, b []byte) {
		r, err := NewReader(bytes.NewReader(b))
		for err == nil {
			_, err = r.Next()
		}
	})
}

// A router with a link-local address sends with a zone, and its name in the settings has none.
func TestACaptureOfALinkLocalAddress(t *testing.T) {
	r := NewRecorder(t.TempDir())
	if err := r.Start(Request{File: "a.pcap", From: netip.MustParseAddr("fe80::1%eth0"), Bytes: 1 << 20}); err != nil {
		t.Fatal(err)
	}
	for _, zone := range []string{"%eth0", "%eth1", ""} {
		r.See(Datagram{At: time.Now(), From: netip.MustParseAddrPort("[fe80::1" + zone + "]:5000"), To: netip.MustParseAddrPort("[::]:2055"), Data: []byte("x")})
	}
	if err := r.Stop(); err != nil || r.Status().Packets != 3 {
		t.Errorf("%+v, %v", r.Status(), err)
	}
}

// A capture that failed long ago is no error of flod when it ends. Whoever stops the capture hears of it.
func TestAFailedCaptureIsNoErrorAtTheEnd(t *testing.T) {
	var all syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &all); err != nil {
		t.Fatal(err)
	}
	r := NewRecorder(t.TempDir())
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: 100, Max: all.Max}); err != nil { // in place of a full disk
		t.Fatal(err)
	}
	err := r.Start(Request{File: "a.pcap", Bytes: 1 << 30})
	large := v4
	large.Data = make([]byte, 60_000)
	for range 40 { // more than waits in memory: it fails while the capture runs
		r.See(large)
	}
	stopped := r.Stop()
	if back := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &all); err != nil || back != nil {
		t.Fatal(err, back)
	}
	if stopped == nil || r.Status().Err == nil || strings.Count(stopped.Error(), "too large") != 1 {
		t.Errorf("nobody hears once that the capture failed: %v", stopped)
	}
	if err := r.Close(); err != nil {
		t.Errorf("flod ends with %v", err)
	}
}
