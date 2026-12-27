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
	p := newPlay(t, "hour")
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
		case <-time.After(4 * time.Second):
			flod.Stop(t)
			flod = p.start(t, held)
			restarts++
		}
	}
	if restarts < 2 {
		t.Fatalf("flod started again %d times while flows came: that is no test", restarts)
	}
	drain(t, flod)
	p.read(t)
	p.equal(t)
	p.complete(t)
	t.Logf("flod started again %d times", restarts)
}
