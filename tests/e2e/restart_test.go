//go:build e2e

package e2e

import (
	"net"
	"testing"
	"time"
)

// TestPT04Restart is PT-04 for what is stored. flod stops and starts again while an hour of the whole network arrives, and the
// socket stays open, as systemd holds it. Every total equals the truth: nothing is lost and nothing counts twice.
// TestRestartUnderLoad in cmd/flod counts what is lost with a smaller buffer.
func TestPT04Restart(t *testing.T) {
	t.Parallel()
	p := restarted(t, "hour", 4*time.Second, 2)
	p.equal(t)
	p.complete(t)
}

// TestPT04RestartWithAJuniperRouter does the same with a router whose records do not say when they begin: flod cannot remember the ones before.
// The last record of a flow can then begin some seconds too early or too late.
func TestPT04RestartWithAJuniperRouter(t *testing.T) {
	t.Parallel()
	p := restarted(t, "case-juniper", 300*time.Millisecond, 1)
	p.lacks(t)
	p.minutes(t, 3)
	p.complete(t)
}

// restarted plays a scenario, and flod starts again each time that so long has passed, some times at least.
func restarted(t *testing.T, name string, each time.Duration, least int) *played {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	udp := conn.(*net.UDPConn)
	if err := udp.SetReadBuffer(128 << 20); err != nil {
		t.Fatal(err)
	}
	held, err := udp.File()
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	p := newPlay(t, name)
	flod := p.start(t, held)
	sent := make(chan error, 1)
	go func(to string) { sent <- p.send(t.Context(), to) }(flod.Address)
	restarts := 0
	for running := true; running; {
		select {
		case err := <-sent:
			if err != nil {
				t.Fatal(err)
			}
			running = false
		case <-time.After(each):
			flod.Stop(t)
			flod = p.start(t, held)
			restarts++
		}
	}
	if restarts < least {
		t.Fatalf("flod started again %d times while flows came: that is no test", restarts)
	}
	drain(t, flod)
	p.read(t)
	t.Logf("flod started again %d times", restarts)
	return p
}
