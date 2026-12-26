package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/control"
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
	if s, err := model.ReadSettings(filepath.Join(p.dir, "collector", settingsFile)); err != nil || s.Version != 2 {
		t.Errorf("the copy of the settings: %v, %v", s, err)
	}
	checkCapture(t, filepath.Join(p.dir, "capture", "r02.pcap"))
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
	file := filepath.Join(p.dir, "published", settingsFile)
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
	if err := os.WriteFile(file, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	flod, _ = p.start(t)
	if s, err := flod.Status(t.Context()); err != nil || s.Settings != 1 {
		t.Errorf("from its copy: %+v, %v", s, err)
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
