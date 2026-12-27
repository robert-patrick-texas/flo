package cli

import (
	"encoding/json"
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
	for _, want := range []string{"main", "100", "120", "it does not answer", "30000000 flows wait (2.5 GB), the oldest for 10m", "The option spool.max_size lets the spool take 100.0 GB.", "Flows wait in the spool."} {
		if !strings.Contains(out, want) {
			t.Errorf("%q is not in\n%s%s", want, out, errOut)
		}
	}
	if code != ExitOK {
		t.Errorf("it ended with %d", code)
	}
	out, errOut, _ = runMock(t, "", "spool", "status", "--socket", socket, "-o", "csv")
	if !strings.HasPrefix(out, "database,stored_batch,newest_batch,error\nmain,100,120,it does not answer") {
		t.Errorf("as CSV: %s", out)
	}
	if !strings.Contains(errOut, "30000000 flows wait") || !strings.Contains(errOut, "Flows wait in the spool.") {
		t.Errorf("as CSV, standard error leaves out what waits: %s", errOut)
	}
	out, _, _ = runMock(t, "", "spool", "status", "--socket", socket, "-o", "json")
	var got struct {
		Records uint64
		Faults  []string
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || got.Records != 30_000_000 || !slices.Equal(got.Faults, []string{"Flows wait in the spool."}) {
		t.Errorf("as JSON (%v): %s", err, out)
	}
}

func TestSpoolDrainAndReplay(t *testing.T) {
	flod := &fake.Collector{}
	socket := serveCollector(t, flod)
	if out, _, code := runMock(t, "", "spool", "drain", "--limit", "1m", "--socket", socket); code != ExitOK || !strings.Contains(out, "systemctl restart flod") {
		t.Errorf("drain gave %q and %d", out, code)
	}
	if out, _, code := runMock(t, "", "spool", "replay", "--last", "1d", "--socket", socket); code != ExitOK || !strings.Contains(out, "All batches since 20") {
		t.Errorf("replay gave %q and %d", out, code)
	}
	if want := []string{"drain", "replay"}; !slices.Equal(flod.Calls(), want) {
		t.Errorf("flod was asked %v, want %v", flod.Calls(), want)
	}
	for _, args := range [][]string{{"replay"}, {"drain", "--limit", "0s"}, {"replay", "--last", "1x"}, {"drain", "--server", "https://flo.example.com"}} {
		if _, errOut, code := runMock(t, "", append([]string{"spool"}, args...)...); code != ExitUsage {
			t.Errorf("%v ended with %d: %s", args, code, errOut)
		}
	}
	for format, want := range map[string]string{"json": "{\n  \"message\": \"The spool is empty.", "jsonl": `{"message":"The spool is empty.`, "csv": "message\nThe spool is empty."} {
		if out, _, code := runMock(t, "", "spool", "drain", "-o", format, "--socket", socket); code != ExitOK || !strings.HasPrefix(out, want) {
			t.Errorf("drain as %s gave %q and %d", format, out, code)
		}
	}
	before := len(flod.Calls())
	for _, args := range [][]string{{"drain"}, {"replay", "--last", "1h"}, {"status"}} {
		_, errOut, code := runMock(t, "", append([]string{"spool", "-o", "xml", "--socket", socket}, args...)...)
		if code != ExitUsage || !strings.Contains(errOut, "table, json, jsonl or csv") {
			t.Errorf("%v as xml gave %q and %d", args, errOut, code)
		}
	}
	if calls := flod.Calls(); len(calls) != before {
		t.Errorf("flod was asked %v for a form that does not exist", calls[before:])
	}
	flod.Err = errors.New("5 flows still wait")
	if _, errOut, code := runMock(t, "", "spool", "drain", "--socket", socket); code != ExitFailed || !strings.Contains(errOut, "5 flows still wait") {
		t.Errorf("a refusal gave %q and %d", errOut, code)
	}
	if _, errOut, code := runMock(t, "", "spool", "status", "--socket", filepath.Join(t.TempDir(), "none")); code != ExitFailed || !strings.Contains(errOut, "systemctl status flod") {
		t.Errorf("without a collector: %q and %d", errOut, code)
	}
}
