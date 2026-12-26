package cli

import (
	"errors"
	"net"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
)

func serveCollector(t *testing.T, c control.Collector) (socket string) {
	t.Helper()
	socket = filepath.Join(t.TempDir(), "flod.sock")
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewUnstartedServer(control.Handler(c))
	s.Listener = l
	s.Start()
	t.Cleanup(s.Close)
	return socket
}

func TestSpoolStatus(t *testing.T) {
	flod := &fake.Collector{S: control.Status{Faults: []string{"Flows wait in the spool."}, Spool: control.SpoolStatus{Bytes: 5 << 29, Limit: 100 << 30, Records: 30_000_000,
		Oldest: time.Now().Add(-10 * time.Minute), Batch: 120, Databases: []control.Feed{{Name: "main", Stored: 100, Error: "it does not answer"}}}}}
	socket := serveCollector(t, flod)
	out, errOut, code := runMock(t, "", "spool", "status", "--socket", socket)
	for _, want := range []string{"main", "100", "120", "30000000", "2.5 GB", "it does not answer", "The oldest flow has waited for 10m", "place for 100.0 GB", "Flows wait in the spool."} {
		if !strings.Contains(out, want) {
			t.Errorf("%q is not in\n%s%s", want, out, errOut)
		}
	}
	if code != ExitOK {
		t.Errorf("it ended with %d", code)
	}
	if out, _, _ = runMock(t, "", "spool", "status", "--socket", socket, "-o", "csv"); !strings.HasPrefix(out, "database,stored_batch,newest_batch,waiting_flows,waiting_bytes,error\nmain,100,120,30000000,2684354560,") {
		t.Errorf("as CSV: %s", out)
	}
}

func TestSpoolDrainAndReplay(t *testing.T) {
	flod := &fake.Collector{}
	socket := serveCollector(t, flod)
	if out, _, code := runMock(t, "", "spool", "drain", "--limit", "1m", "--socket", socket); code != ExitOK || !strings.Contains(out, "systemctl restart flod") {
		t.Errorf("drain gave %q and %d", out, code)
	}
	if out, _, code := runMock(t, "", "spool", "replay", "--last", "2h", "--socket", socket); code != ExitOK || !strings.Contains(out, "All batches since 20") {
		t.Errorf("replay gave %q and %d", out, code)
	}
	if want := []string{"drain", "replay"}; !slices.Equal(flod.Calls(), want) {
		t.Errorf("flod was asked %v, want %v", flod.Calls(), want)
	}
	for _, args := range [][]string{{"replay"}, {"drain", "--limit", "0s"}, {"drain", "--server", "https://flo.example.com"}} {
		if _, errOut, code := runMock(t, "", append([]string{"spool"}, args...)...); code != ExitUsage {
			t.Errorf("%v ended with %d: %s", args, code, errOut)
		}
	}
	flod.Err = errors.New("5 flows still wait")
	if _, errOut, code := runMock(t, "", "spool", "drain", "--socket", socket); code != ExitFailed || !strings.Contains(errOut, "5 flows still wait") {
		t.Errorf("a refusal gave %q and %d", errOut, code)
	}
	if _, errOut, code := runMock(t, "", "spool", "status", "--socket", filepath.Join(t.TempDir(), "none")); code != ExitFailed || !strings.Contains(errOut, "systemctl status flod") {
		t.Errorf("without a collector: %q and %d", errOut, code)
	}
}
