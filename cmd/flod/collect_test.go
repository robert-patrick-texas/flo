package main

import (
	"bytes"
	"errors"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/capture"
	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/decode/wire"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func address(t *testing.T, flod control.Collector) string {
	t.Helper()
	s, err := flod.Status(t.Context())
	if err != nil || len(s.Listen) != 1 {
		t.Fatalf("%+v, %v", s, err)
	}
	return s.Listen[0]
}

// The whole way of a flow through flod, a capture of it, new settings, and a drain.
func TestCollecting(t *testing.T) {
	p := newPlace(t, "127.0.0.1:0", 2, 16)
	flod, stop := p.start(t)
	to := address(t, flod)
	if err := flod.Capture(t.Context(), control.CaptureRequest{File: "r02.pcap", Router: "s01-wan-r02"}); err != nil {
		t.Fatal(err)
	}
	if s, err := flod.Status(t.Context()); err != nil || s.Capture == nil || s.Settings != 1 || s.Clock != "system" {
		t.Errorf("%+v, %v", s, err)
	}
	sources := []*source{newSource(t, 0, to), newSource(t, 1, to), newSource(t, 2, to)}
	send := func(packets int) {
		for _, s := range sources {
			s.template(t)
			for range packets {
				s.flows(t)
			}
		}
	}
	send(50)
	waitFor(t, "the flows of two routers", func() bool { return readJournal(t, p.journal).flows == 2*50*perPacket })
	if err := flod.Capture(t.Context(), control.CaptureRequest{}); err != nil {
		t.Fatal(err)
	}
	if err := flod.Capture(t.Context(), control.CaptureRequest{File: "x.pcap", Router: "nobody"}); err == nil || !strings.Contains(err.Error(), "nobody") {
		t.Errorf("a capture of a router that is not there: %v", err)
	}
	if err := flod.Capture(t.Context(), control.CaptureRequest{File: "x.pcap", Bytes: 1 << 50}); err == nil {
		t.Error("a capture larger than the options allow")
	}

	// The third router is accepted: flod sees the new settings by itself, and keeps a copy.
	p.publish(t, 2, 3)
	waitFor(t, "the new settings", func() bool { s, err := flod.Status(t.Context()); return err == nil && s.Settings == 2 })
	send(10)
	if err := flod.Drain(t.Context(), 10*time.Second); err != nil {
		t.Fatal(err)
	}
	if got, want := readJournal(t, p.journal).flows, uint64(2*50+3*10)*perPacket; got != want {
		t.Errorf("%d flows are stored after the drain, want %d", got, want)
	}
	if s, err := flod.Status(t.Context()); err != nil || !strings.Contains(strings.Join(s.Faults, "\n"), "drained") {
		t.Errorf("%+v, %v", s, err)
	}
	stop()
	if s, err := model.ReadSettings(filepath.Join(p.dir, "collector", model.SettingsFile)); err != nil || s.Version != 2 {
		t.Errorf("the copy of the settings: %v, %v", s, err)
	}
	checkCapture(t, filepath.Join(p.dir, "capture", "r02.pcap"))
}

// A drain stores what the kernel holds too: with a socket of its own flod would lose it.
func TestADrainRightAfterThePackets(t *testing.T) {
	const routers, packets = 4, 3000
	p := newPlace(t, "127.0.0.1:0", routers, 64)
	flod, _ := p.start(t)
	var senders sync.WaitGroup // together they are faster than the reader
	for i := range routers {
		s := newSource(t, i, address(t, flod))
		s.template(t)
		senders.Go(func() {
			for range packets {
				s.flows(t)
			}
		})
	}
	senders.Wait()
	if err := flod.Drain(t.Context(), deadline); err != nil {
		t.Fatal(err)
	}
	if got := readJournal(t, p.journal).flows; got != routers*packets*perPacket {
		t.Errorf("%d flows are stored after the drain, want %d", got, routers*packets*perPacket)
	}
}

func checkCapture(t *testing.T, file string) {
	t.Helper()
	r, err := readFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if r.Flows != 50*perPacket || r.Bytes != 50*perPacket*1000 || r.Datagrams != 51 || len(r.Routers) != 1 || r.Routers[0].Address != routerAddress(1) || r.Routers[0].Measured[0].State.Format != "ipfix" {
		t.Errorf("the capture: %+v", r)
	}
	text := new(strings.Builder)
	if err := readCapture([]string{file}, text); err != nil || !strings.HasPrefix(text.String(), "flows=1000 packets=2000 bytes=1000000 ") ||
		!strings.Contains(text.String(), "IPV4_SRC_ADDR") {
		t.Errorf("%v\n%s", err, text)
	}
}

// Without the published file flod starts with its own copy, and without both it takes no router.
func TestStartingWithoutSettings(t *testing.T) {
	p := newPlace(t, "127.0.0.1:0", 1, 16)
	file := filepath.Join(p.dir, "published", model.SettingsFile)
	good, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	flod, stop := p.start(t)
	if s, err := flod.Status(t.Context()); err != nil || s.Settings != 0 || !strings.Contains(strings.Join(s.Faults, "\n"), "no settings are published yet") {
		t.Errorf("%+v, %v", s, err)
	}
	if err := os.WriteFile(file, good, 0o600); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the settings", func() bool { s, err := flod.Status(t.Context()); return err == nil && s.Settings == 1 })
	stop()
	// The newest settings are those that flod starts with. It keeps a copy of them too.
	p.publish(t, 2, 1)
	_, stop = p.start(t)
	stop()
	if err := os.WriteFile(file, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	flod, _ = p.start(t)
	if s, err := flod.Status(t.Context()); err != nil || s.Settings != 2 {
		t.Errorf("from its copy: %+v, %v", s, err)
	}
}

// What was wrong with the settings is tried again, and is no fault any more once it is good.
func TestSettingsThatFailAtFirst(t *testing.T) {
	p := newPlace(t, "127.0.0.1:0", 1, 1)
	file := filepath.Join(p.dir, "published", model.SettingsFile)
	good, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	s := openPublished(filepath.Dir(file), t.TempDir(), slog.New(slog.DiscardHandler))
	accept := func(*model.Settings) error { return nil }
	if err := os.WriteFile(file, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if s.look(accept); len(s.faults()) != 1 {
		t.Errorf("a damaged file: %q", s.faults())
	}
	if err := os.WriteFile(file, good, 0o600); err != nil {
		t.Fatal(err)
	}
	if s.look(accept); len(s.faults()) != 0 {
		t.Errorf("the file is good again: %q", s.faults())
	}
	p.publish(t, 2, 1)
	if s.look(func(*model.Settings) error { return errors.New("the AS data cannot be read") }); len(s.faults()) != 1 || s.Current().Version != 1 {
		t.Errorf("version %d, %q", s.Current().Version, s.faults())
	}
	if s.look(accept); len(s.faults()) != 0 || s.Current().Version != 2 {
		t.Errorf("version %d, %q", s.Current().Version, s.faults())
	}
	p.publish(t, 1, 2) // a copy that was put back by hand
	if s.look(accept); len(s.faults()) != 1 || !strings.Contains(s.faults()[0], "no change reaches flod before version 3") || s.Current().Version != 2 {
		t.Errorf("an older version: %d stays, %q", s.Current().Version, s.faults())
	}
	p.publish(t, 3, 2)
	if s.look(accept); len(s.faults()) != 0 || s.Current().Version != 3 {
		t.Errorf("version %d, %q", s.Current().Version, s.faults())
	}
}

func TestSamePorts(t *testing.T) {
	for _, c := range []struct {
		want, have []string
		same       bool
	}{
		{[]string{"0.0.0.0:2055"}, []string{"[::]:2055"}, true},
		{[]string{"127.0.0.1:2055"}, []string{"127.0.0.1:2056"}, false},
		{[]string{":2055", ":4739"}, []string{"[::]:4739", "[::]:2055"}, true},
		{[]string{":2055"}, []string{"[::]:4739", "[::]:2055"}, false},
		{[]string{"127.0.0.1:0"}, []string{"127.0.0.1:40000"}, true},
	} {
		if samePorts(c.want, c.have) != c.same {
			t.Errorf("%v and %v", c.want, c.have)
		}
	}
}

func TestTheSocketForCommands(t *testing.T) {
	dir, log := t.TempDir(), slog.New(slog.DiscardHandler)
	notes := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(notes, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	if ln, err := listenUnix(notes, log); err == nil {
		_ = ln.Close()
		t.Error("a file is taken for a socket")
	}
	if text, err := os.ReadFile(notes); err != nil || string(text) != "keep me" {
		t.Errorf("%q, %v", text, err)
	}
	groups, err := os.Getgroups()
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range groups { // the folder has another group than this process, when there is one
		if g != os.Getgid() {
			if err := os.Chown(dir, -1, g); err != nil {
				t.Fatal(err)
			}
		}
	}
	path := filepath.Join(dir, "control.sock")
	ln, err := listenUnix(path, log)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	folder, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	socket, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if a, b := folder.Sys().(*syscall.Stat_t).Gid, socket.Sys().(*syscall.Stat_t).Gid; a != b || socket.Mode().Perm() != 0o660 {
		t.Errorf("the folder has group %d, and the socket group %d with mode %v", a, b, socket.Mode())
	}
}

// What a capture does not show is not zero. A flow that came before its template is named, because other programs skip it.
func TestWhatReadSays(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a.pcap")
	at := time.Unix(1_798_000_020, 0)
	flow := wire.Flow{Src: netip.MustParseAddr("192.0.2.10"), Dst: netip.MustParseAddr("203.0.113.9"), NextHop: netip.MustParseAddr("198.51.100.1"), Protocol: 17, In: 1, Out: 2,
		Bytes: 1000, Packets: 2, Start: at.UnixMilli() - 5000, End: at.UnixMilli() - 1000}
	data := new(bytes.Buffer)
	if err := capture.WriteHead(data); err != nil {
		t.Fatal(err)
	}
	for i, set := range [][]byte{wire.Set(256, flow.Record(nil, at.UnixMilli()-95_000)), wire.Set(0, wire.Template(256, wire.FlowV9...))} {
		b := wire.V9(wire.Head{Uptime: 100_000, Time: uint32(at.Unix()) + 5, Sequence: uint32(i)}, set)
		data.Write(capture.Append(nil, capture.Datagram{At: at, From: netip.MustParseAddrPort("192.0.2.1:5000"), To: netip.MustParseAddrPort("192.0.2.2:2055"), Data: b}))
	}
	if err := os.WriteFile(file, data.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	text := new(strings.Builder)
	if err := readCapture([]string{file}, text); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"flows=1 packets=2 bytes=1000 ", "came before their template: flows=1 packets=2 bytes=1000.", "clock 5000 ms ahead", "sampling not seen, active timeout not seen, inactive not seen, templates every not seen"} {
		if !strings.Contains(text.String(), want) {
			t.Errorf("it does not say %q:\n%s", want, text)
		}
	}
	// The last packet is cut, as after a full disk. An option stands after the file.
	again := capture.Append(nil, capture.Datagram{At: at, From: netip.MustParseAddrPort("192.0.2.1:5000"), To: netip.MustParseAddrPort("192.0.2.2:2055"), Data: []byte("more")})
	if err := os.WriteFile(file, append(data.Bytes(), again[:len(again)-1]...), 0o600); err != nil {
		t.Fatal(err)
	}
	text.Reset()
	err := readCapture([]string{file, "-json"}, text)
	if err == nil || !strings.Contains(err.Error(), "ends in the middle of a packet") || !strings.Contains(text.String(), `"flows": 1,`) {
		t.Errorf("of a cut file it says %v and\n%s", err, text)
	}
	if err := readCapture([]string{"-help"}, text); err != nil {
		t.Errorf("the help ends with %v", err)
	}
	for _, args := range [][]string{{}, {file, file}, {file, "-json", file}} {
		if err := readCapture(args, text); err == nil || !strings.Contains(err.Error(), "give one capture file") {
			t.Errorf("%q: %v", args, err)
		}
	}
}

func TestTheClockOfTheTrafficNeedsOneSocket(t *testing.T) {
	p := newPlace(t, "127.0.0.1:0", 1, 16)
	text, err := os.ReadFile(filepath.Join(p.dir, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	more := strings.Replace(string(text), "[collector]\nlisten = [", "[collector]\nclock = \"traffic\"\nlisten = [\"127.0.0.1:0\", ", 1)
	if err := os.WriteFile(filepath.Join(p.dir, "config.toml"), []byte(more), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := startError(t, p); err == nil || !strings.Contains(err.Error(), "exactly one address") {
		t.Errorf("%v", err)
	}
}

// A capture can name any number of senders, and each one takes memory.
func TestACaptureOfTooManySenders(t *testing.T) {
	data := new(bytes.Buffer)
	if err := capture.WriteHead(data); err != nil {
		t.Fatal(err)
	}
	for i := range 10_001 {
		from := netip.AddrPortFrom(netip.AddrFrom4([4]byte{198, 18, byte(i >> 8), byte(i)}), 5000)
		data.Write(capture.Append(nil, capture.Datagram{At: time.Unix(1_798_000_000, 0), From: from, To: netip.MustParseAddrPort("192.0.2.2:2055"), Data: []byte("x")}))
	}
	file := filepath.Join(t.TempDir(), "a.pcap")
	if err := os.WriteFile(file, data.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readFile(file); err == nil || !strings.Contains(err.Error(), "it has more than 10000 senders") {
		t.Errorf("%v", err)
	}
}

// A drain that fails has stopped the collection all the same. Whoever ran it must know, and so must the log.
func TestADrainThatFails(t *testing.T) {
	p := newPlace(t, "127.0.0.1:0", 1, 1)
	p.stuck = errors.New("4 flows still wait in the spool")
	flod, _ := p.start(t)
	err := flod.Drain(t.Context(), time.Second)
	if err == nil || !strings.Contains(err.Error(), "4 flows still wait in the spool. flod receives no flows now: systemctl restart flod starts it again") {
		t.Errorf("the drain says %v", err)
	}
}

// The state of flod cannot be written, as on a full disk. The drain stores the flows all the same, which makes place there, and tries
// once more.
func TestADrainWithoutPlaceForTheState(t *testing.T) {
	for _, stays := range []bool{false, true} {
		p := newPlace(t, "127.0.0.1:0", 1, 1)
		file := filepath.Join(p.dir, "collector", "counters.json")
		if err := os.MkdirAll(filepath.Join(file, "in-the-way"), 0o700); err != nil {
			t.Fatal(err)
		}
		drained := false
		p.drained = func() {
			if drained = true; !stays {
				_ = os.Rename(file, file+".gone")
			}
		}
		flod, _ := p.start(t)
		if err := flod.Drain(t.Context(), deadline); !drained || (err != nil) != stays {
			t.Errorf("it stays: %v. The spool was drained: %v, and the drain says %v", stays, drained, err)
		}
		_ = os.Rename(file, file+".gone") // flod tries once more when it ends
	}
}

// Damaged AS data stops nothing, and the status says what to do.
func TestDamagedASData(t *testing.T) {
	p := newPlace(t, "127.0.0.1:0", 1, 1)
	folder := filepath.Join(p.dir, "published")
	if err := os.WriteFile(filepath.Join(folder, "as-data.csv"), []byte("prefix,as\n203.0.113.0/24,645\x00\x00"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := model.WriteSettings(filepath.Join(folder, model.SettingsFile), &model.Settings{Version: 7, ASFile: "as-data.csv"}); err != nil {
		t.Fatal(err)
	}
	flod, _ := p.start(t)
	s, err := flod.Status(t.Context())
	if err != nil || s.Settings != 7 || !slices.ContainsFunc(s.Faults, func(f string) bool {
		return strings.Contains(f, "flod has no AS data") && strings.Contains(f, "get the AS data again")
	}) {
		t.Errorf("settings %d with the faults %q (%v)", s.Settings, s.Faults, err)
	}
}

// The AS data is not there. The routers still need the copy of the settings.
func TestACopyWithoutItsASData(t *testing.T) {
	from, own := t.TempDir(), t.TempDir()
	file := filepath.Join(from, model.SettingsFile)
	if err := model.WriteSettings(file, &model.Settings{Version: 7, ASFile: "as-data.csv", Routers: []model.Router{{ID: 301, Name: "s01-wan-r01", Address: routerAddress(0)}}}); err != nil {
		t.Fatal(err)
	}
	_ = openPublished(from, own, slog.New(slog.DiscardHandler))
	if err := os.WriteFile(file, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if s := openPublished(from, own, slog.New(slog.DiscardHandler)).Current(); s.Version != 7 || len(s.Routers) != 1 || s.ASFile != "" {
		t.Errorf("from the copy: version %d with %d routers and the AS data %q", s.Version, len(s.Routers), s.ASFile)
	}
}

// A capture that broke stays in the status, or a person takes the cut file for a whole one.
func TestACaptureThatBrokeStaysInTheStatus(t *testing.T) {
	for _, c := range []struct {
		r     *capture.Status
		there bool
		fault string
	}{
		{nil, false, ""}, {&capture.Status{File: "a.pcap"}, false, ""}, {&capture.Status{File: "a.pcap", Running: true}, true, ""},
		{&capture.Status{File: "a.pcap", Err: errors.New("no space left on device")}, true, "the capture a.pcap is not whole: no space left on device"},
		{&capture.Status{File: "a.pcap", Missed: 5}, true, "the capture a.pcap lacks 5 packets: the disk was too slow"},
	} {
		got := captured(c.r)
		if (got != nil) != c.there || got != nil && (got.Fault != c.fault || got.Running != c.r.Running) {
			t.Errorf("%+v gives %+v", c.r, got)
		}
	}
}
