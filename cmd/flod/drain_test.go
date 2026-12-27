package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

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
