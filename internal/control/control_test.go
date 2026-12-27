package control_test

import (
	"context"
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
	h, err := c.Hold(ctx, time.Minute)
	if err != nil || h.ID == "" || time.Until(h.Ends) > time.Minute {
		t.Fatalf("the hold is %+v, %v", h, err)
	}
	still, err := c.Held(ctx, h.ID)
	if err != nil || still.ID != h.ID {
		t.Errorf("asked for %s, got %+v, %v", h.ID, still, err)
	}
	err = errors.Join(c.Release(ctx, h.ID), c.Drain(ctx, time.Second), c.Replay(ctx, time.Now()), c.Capture(ctx, control.CaptureRequest{File: "a.pcap"}))
	if want := []string{"hold", "held", "release", "drain", "replay", "capture"}; err != nil || !slices.Equal(flod.Calls(), want) {
		t.Errorf("flod got %v (%v), want %v", flod.Calls(), err, want)
	}
}

func TestAHoldHasALimit(t *testing.T) {
	flod := &fake.Collector{}
	c := serve(t, flod)
	for _, limit := range []time.Duration{0, -time.Minute, control.MaxHold + time.Second} {
		if h, err := c.Hold(t.Context(), limit); err == nil {
			t.Errorf("a hold of %s was given: %+v", limit, h)
		}
	}
	if len(flod.Calls()) > 0 {
		t.Errorf("flod was asked: %v", flod.Calls())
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

// A collector that hangs takes the call and never answers. The advice is never the command that has just failed.
func TestACollectorThatHangsSaysWhatToDo(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "flod.sock")
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	c := control.Dial(socket)
	for next, call := range map[string]func(context.Context) error{
		"systemctl status flod": func(ctx context.Context) error { _, err := c.Status(ctx); return err },
		"flo spool status":      func(ctx context.Context) error { return c.Replay(ctx, time.Now()) },
	} {
		ctx, stop := context.WithTimeout(t.Context(), 20*time.Millisecond)
		err := call(ctx)
		stop()
		if err == nil || !strings.HasSuffix(err.Error(), "look at "+next) || strings.Contains(err.Error(), "/") {
			t.Errorf("got %v, want the advice %s", err, next)
		}
	}
}

// The JSON of an empty spool gives no time for its oldest flow, and not one in the year 1.
func TestAnEmptySpoolHasNoOldestFlow(t *testing.T) {
	if b, err := json.Marshal(control.SpoolStatus{}); err != nil || strings.Contains(string(b), "oldest") {
		t.Errorf("%s (%v)", b, err)
	}
	if b, err := json.Marshal(control.SpoolStatus{Oldest: time.Unix(1_798_000_020, 0).UTC()}); err != nil || !strings.Contains(string(b), `"oldest":"2026-12-2`) {
		t.Errorf("%s (%v)", b, err)
	}
}
