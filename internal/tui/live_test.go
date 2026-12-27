package tui

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/robert-patrick-texas/flo/internal/client"
	"github.com/robert-patrick-texas/flo/internal/mockapi"
)

// hear gives one word of the API to the interface, and runs what it asks for. The wait for the next word is left out.
func (r *rig) hear(newest time.Time) string {
	r.live.events = make(chan tea.Msg, 1)
	r.live.events <- lookedAway{}
	r.do(eventMsg{event: "newest", newest: newest})
	return r.since()
}

type lookedAway struct{}

func TestNewDataIsAskedForOnceAMinute(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.press("2")
	r.since()
	at := mockapi.Now
	if got := r.hear(at); got != "" {
		t.Errorf("the first word asked again:\n%s", got)
	}
	r.wants("live, data to 10:00:00")
	if got := r.hear(at.Add(59 * time.Second)); got != "" {
		t.Errorf("after 59 seconds:\n%s", got)
	}
	if got := r.hear(at.Add(60 * time.Second)); strings.Count(got, "POST /query") != 1 {
		t.Errorf("after a minute:\n%s", got)
	}
	if got := r.hear(at.Add(65 * time.Second)); got != "" {
		t.Errorf("5 seconds later:\n%s", got)
	}
	r.press("space").wants("paused")
	if got := r.hear(at.Add(300 * time.Second)); got != "" {
		t.Errorf("paused:\n%s", got)
	}
	r.press("space")
	if got := r.since(); strings.Count(got, "POST /query") != 1 {
		t.Errorf("it did not catch up:\n%s", got)
	}
}

func TestNewRecordsAreAskedForAtOnce(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.press("4")
	r.hear(mockapi.Now)
	if got := r.hear(mockapi.Now.Add(5 * time.Second)); strings.Count(got, "POST /flows") != 1 {
		t.Errorf("after 5 seconds:\n%s", got)
	}
	r.press("n")
	r.hear(mockapi.Now.Add(5 * time.Second))
	if got := r.hear(mockapi.Now.Add(50 * time.Second)); got != "" {
		t.Errorf("the second page moved:\n%s", got)
	}
}

func TestItNeverSaysLiveWithoutALine(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.hear(mockapi.Now)
	r.now = func() time.Time { return mockapi.Now.Add(quiet) }
	r.wants("no news since 10:00")
	r.do(brokenMsg{r.live.events, errors.New("the cable is cut")})
	r.wants("not live").press("i").wants("Not live", "the cable is cut")
	r.do(brokenMsg{nil, nil}) // the end of an older line says nothing of this one
}

// screenOf keeps what the program writes, for a test that waits for a word of it.
type screenOf struct {
	lock sync.Mutex
	bytes.Buffer
}

func (s *screenOf) Write(p []byte) (int, error) {
	s.lock.Lock()
	defer s.lock.Unlock()
	return s.Buffer.Write(p)
}

func (s *screenOf) has(word string) bool {
	s.lock.Lock()
	defer s.lock.Unlock()
	return strings.Contains(s.String(), word)
}

// The whole program: it opens the line, shows the first screen, takes a key, and leaves.
func TestRun(t *testing.T) {
	r := newRig(t, "", 80, 24)
	in, keys := io.Pipe()
	out := new(screenOf)
	done := make(chan error, 1)
	go func() {
		done <- run(t.Context(), r.Options, tea.WithInput(in), tea.WithOutput(out), tea.WithWindowSize(80, 24))
	}()
	until := func(word string) {
		t.Helper()
		ctx, stop := context.WithTimeout(t.Context(), 30*time.Second)
		defer stop()
		for !out.has(word) {
			select {
			case <-ctx.Done():
				t.Fatalf("it never wrote %q:\n%q", word, out.String())
			case err := <-done:
				t.Fatalf("it ended with %v", err)
			case <-time.After(5 * time.Millisecond):
			}
		}
	}
	until("live, data to")
	if _, err := keys.Write([]byte("6")); err != nil {
		t.Fatal(err)
	}
	until("Open alerts")
	if _, err := keys.Write([]byte("q")); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(30 * time.Second):
		t.Error("it did not leave")
	}
}

// A line that says nothing is closed after a while, and a new one opened.
func TestASilentLineIsOpenedAgain(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.API = client.Socket("/nowhere/flo.sock")
	first := r.listen()
	msg := first().(brokenMsg)
	r.Update(msg)
	if r.live.open || r.live.err == nil {
		t.Fatalf("%+v", r.live)
	}
	r.check()
	if !r.live.open || r.live.events == msg.events {
		t.Error("no new line")
	}
	stopped := false
	r.live.stop = func() { stopped = true }
	r.now = func() time.Time { return mockapi.Now.Add(quiet) }
	if r.check(); !stopped {
		t.Error("the silent line still stands")
	}
}
