package control_test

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

func serve(t *testing.T, c control.Collector) control.Collector {
	t.Helper()
	socket := filepath.Join(t.TempDir(), "flod.sock")
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewUnstartedServer(control.Handler(c))
	s.Listener = l
	s.Start()
	t.Cleanup(s.Close)
	return control.Dial(socket)
}

func TestEachCallArrives(t *testing.T) {
	flod := &fake.Collector{S: control.Status{Version: "1.2.3", Spool: control.SpoolStatus{Records: 5}}}
	c := serve(t, flod)
	ctx := t.Context()
	s, err := c.Status(ctx)
	if err != nil || s.Version != "1.2.3" || s.Spool.Records != 5 {
		t.Fatalf("got %+v, %v", s, err)
	}
	err = errors.Join(c.Hold(ctx, time.Minute), c.Release(ctx), c.Drain(ctx), c.Replay(ctx, time.Now()), c.Capture(ctx, control.CaptureRequest{File: "a.pcap"}))
	if want := []string{"hold", "release", "drain", "replay", "capture"}; err != nil || !slices.Equal(flod.Calls(), want) {
		t.Errorf("flod got %v (%v), want %v", flod.Calls(), err, want)
	}
}

func TestARefusalKeepsItsWords(t *testing.T) {
	c := serve(t, &fake.Collector{Err: errors.New("a capture runs already")})
	if err := c.Capture(t.Context(), control.CaptureRequest{}); err == nil || !strings.Contains(err.Error(), "a capture runs already") {
		t.Errorf("got %v", err)
	}
}

func TestNobodyThereSaysWhatToDo(t *testing.T) {
	_, err := control.Dial(filepath.Join(t.TempDir(), "none.sock")).Status(t.Context())
	if err == nil || !strings.Contains(err.Error(), "systemctl status flod") {
		t.Errorf("got %v", err)
	}
}
