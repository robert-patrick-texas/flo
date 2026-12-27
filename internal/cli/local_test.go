package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/client"
	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
)

// While flo-api is away, the collector of the server answers, and the exit code still says what is wrong.
func TestStatusWithoutTheAPI(t *testing.T) {
	socket := serveCollector(t, &fake.Collector{S: control.Status{Version: "1.2.3", Last: model.CollectorMinute{Time: 1798297140, Name: "flo01", Records: 487_200}, Spool: control.SpoolStatus{Records: 5000, Bytes: 3 << 20, Limit: 100 << 30},
		Faults: []string{"the flow database does not answer"}}})
	nowhere := filepath.Join(t.TempDir(), "none")
	status := func(server string, args ...string) (string, string, int) {
		var o, e bytes.Buffer
		code := Run(t.Context(), &App{Out: &o, Err: &e, api: client.Socket(nowhere), server: server}, append([]string{"status"}, args...))
		return o.String(), e.String(), code
	}
	out, errOut, code := status("", "--socket", socket)
	if code != ExitAway {
		t.Errorf("it ended with %d", code)
	}
	holds(t, "output", out, "487,200", "5,000", "3.0 MB", "flo-api does not answer. This is what the collector says of itself.", "Fault: the flow database does not answer")
	holds(t, "standard error", errOut, "flo-api does not answer")
	if out, _, code = status("", "--socket", socket, "-o", "jsonl"); code != ExitAway || strings.Count(out, "\n") != 1 || !strings.Contains(out, `"spool_records":5000`) {
		t.Errorf("as JSON Lines: %q and %d", out, code)
	}
	if out, errOut, code = status("", "--socket", nowhere); code != ExitAway || out != "" || !strings.Contains(errOut, "systemctl status flod") {
		t.Errorf("without a collector too: %q, %q and %d", out, errOut, code)
	}
	if out, _, code = status("", "--socket", socket, "--server", "https://flo.example.com", "--token-file", "x"); code != ExitAway || out != "" {
		t.Errorf("for another server the collector of this one answered: %q and %d", out, code)
	}
}

// The usual outage: flo-api answers, and its flow database does not. A person must see that flows still arrive.
func TestStatusWithoutADatabase(t *testing.T) {
	socket := serveCollector(t, &fake.Collector{S: control.Status{Version: "1.2.3", Last: model.CollectorMinute{Time: 1798297140, Name: "flo01", Records: 487_200}, Spool: control.SpoolStatus{Records: 5000, Bytes: 3 << 20, Limit: 100 << 30}}})
	out, errOut, code := runMock(t, "state=failed", "status", "--socket", socket)
	if code != ExitFailed || !strings.Contains(errOut, "The flow database does not answer.") {
		t.Errorf("it ended with %d: %s", code, errOut)
	}
	holds(t, "output", out, "487,200", "5,000", "flo-api has no figures now. This is what the collector says of itself.", "The collector knows of no fault of its own.")
	if strings.Contains(out+errOut, "flo knows of no fault") || strings.Contains(errOut, "flo status") {
		t.Errorf("it denies the outage, or sends the person to itself:\n%s%s", out, errOut)
	}
	if out, _, code = runMock(t, "state=signed-out", "status", "--socket", socket); code != ExitRefused || out != "" {
		t.Errorf("without a right it gave %q and %d", out, code)
	}
}

func TestCapture(t *testing.T) {
	flod := &fake.Collector{}
	socket := serveCollector(t, flod)
	run := func(args ...string) (string, string, int) {
		return runMock(t, "", append([]string{"capture", "--socket", socket}, args...)...)
	}
	if out, _, code := run("status"); code != ExitOK || out != "No capture runs.\n" {
		t.Errorf("status gave %q and %d", out, code)
	}
	if out, _, code := run("stop"); code != ExitOK || out != "No capture runs.\n" || len(flod.Calls()) != 0 {
		t.Errorf("stop gave %q and %d, and asked %v", out, code, flod.Calls())
	}
	if out, _, code := run("start", "s01.pcap", "--router", "s01-wan-r01", "--for", "90s"); code != ExitOK || !strings.Contains(out, "It ends in 1m30s at the latest") {
		t.Errorf("start gave %q and %d", out, code)
	}
	flod.S.Capture = &control.CaptureStatus{File: "s01.pcap", Bytes: 3 << 20, Packets: 12_000, Started: time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC), Running: true, Fault: "the capture s01.pcap lacks 5 packets"}
	out, _, _ := run("status")
	holds(t, "status", out, "s01.pcap", "12,000", "3.0 MB", "Fault: the capture s01.pcap lacks 5 packets")
	if out, _, code := run("stop"); code != ExitOK || out != "The capture s01.pcap has ended.\n" {
		t.Errorf("stop gave %q and %d", out, code)
	}
	flod.S.Capture.Running = false // the disk was full, and it ended by itself
	for _, command := range []string{"status", "stop"} {
		if out, errOut, code := run(command); code != ExitFailed || out != "" || errOut != "flo: no capture runs, and the capture s01.pcap lacks 5 packets\n" {
			t.Errorf("%s of a capture that broke gave %q, %q and %d", command, out, errOut, code)
		}
	}
	if n := len(flod.Calls()); n != 2 {
		t.Errorf("flod was asked %v", flod.Calls())
	}
	for _, args := range [][]string{{"start"}, {"start", "x", "--for", "0s"}, {"start", "x", "--server", "https://flo.example.com"}} {
		if _, errOut, code := run(args...); code != ExitUsage {
			t.Errorf("%v ended with %d: %s", args, code, errOut)
		}
	}
}
