package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/service"
)

// These tests run this test program again as flod, with a socket that the test holds as systemd does. FLO_TEST_FLOD is
// the folder of the options.
func TestMain(m *testing.M) {
	if dir := os.Getenv("FLO_TEST_FLOD"); dir != "" {
		if err := child(dir); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func child(dir string) error {
	c, err := config.Load(dir)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stop()
	p := place{dir: dir, socket: dir + "/run/control.sock", journal: dir + "/journal"}
	return collect(ctx, &service.Env{Config: func() *config.Config { return c }, Log: slog.New(slog.NewTextHandler(os.Stderr, nil)), Ready: func() {}}, p.socket, p.parts)
}

// held is a flod in a process of its own, with a socket that outlives it.
type held struct {
	place
	conn *net.UDPConn
	cmd  *exec.Cmd
}

func newHeld(t *testing.T, routers, bufferMB int) *held {
	t.Helper()
	c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if err := c.SetReadBuffer(bufferMB << 20); err != nil {
		t.Fatal(err)
	}
	return &held{place: newPlace(t, c.LocalAddr().String(), routers, bufferMB), conn: c}
}

func (h *held) run(t *testing.T) {
	t.Helper()
	file, err := h.conn.File()
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	h.cmd = exec.Command("sh", "-c", `LISTEN_PID=$$ exec "$0"`, os.Args[0])
	h.cmd.Env = append(os.Environ(), "LISTEN_FDS=1", "FLO_TEST_FLOD="+h.dir)
	h.cmd.ExtraFiles, h.cmd.Stderr = []*os.File{file}, t.Output()
	if err := h.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.cmd.Process.Kill() })
}

func (h *held) end(t *testing.T, how os.Signal) {
	t.Helper()
	if err := h.cmd.Process.Signal(how); err != nil {
		t.Fatal(err)
	}
	if err := h.cmd.Wait(); err != nil && how != os.Kill {
		t.Errorf("flod ended with %v", err)
	}
}

// load sends records at a rate from several routers, until stop. The templates go out once, at the start: so a flod that
// did not keep them would read nothing after its restart.
func load(t *testing.T, to string, routers, rate int) (stop func() (records, bytes uint64)) {
	t.Helper()
	sources := make([]*source, routers)
	for i := range sources {
		sources[i] = newSource(t, i, to)
		sources[i].template(t)
	}
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		begin, sent := time.Now(), 0
		for ctx.Err() == nil {
			for due := int(time.Since(begin).Seconds() * float64(rate)); sent < due; sent += perPacket {
				sources[sent/perPacket%routers].flows(t)
			}
			time.Sleep(200 * time.Microsecond)
		}
	}()
	return func() (records, bytes uint64) {
		cancel()
		<-ended
		for _, s := range sources {
			records, bytes = records+s.records, bytes+s.bytes
		}
		return records, bytes
	}
}

// seconds makes the runs longer: FLO_TEST_SECONDS=20 go test -run TestRates ./cmd/flod.
func seconds() time.Duration {
	if n, err := strconv.Atoi(os.Getenv("FLO_TEST_SECONDS")); err == nil {
		return time.Duration(n) * time.Second
	}
	return time.Second
}

// told gives what all runs together said. The open minute was not sent yet: it stands in the counters file.
func (h *held) told(t *testing.T) told {
	t.Helper()
	out := readJournal(t, h.journal)
	for _, r := range openMinutes(t, h.dir) {
		out.rows[[3]int64{int64(r.Router), int64(r.Domain), r.Time}] = r
	}
	return out
}

// settle waits until no new flows come.
func (h *held) settle(t *testing.T) {
	t.Helper()
	last, since := uint64(0), time.Now()
	waitFor(t, "an end of the flows", func() bool {
		if n := readJournal(t, h.journal).flows; n != last {
			last, since = n, time.Now()
		}
		return time.Since(since) > 500*time.Millisecond
	})
}

// TestRates is step 1 of docs/PHASE-0.md: the records sent are the records read.
func TestRates(t *testing.T) {
	for _, rate := range []int{50_000, 100_000, 250_000} {
		t.Run(fmt.Sprint(rate), func(t *testing.T) {
			h := newHeld(t, 20, 64)
			h.run(t)
			stop := load(t, h.conn.LocalAddr().String(), 20, rate)
			time.Sleep(seconds())
			records, bytes := stop()
			waitFor(t, "all flows", func() bool { return readJournal(t, h.journal).flows >= records })
			h.end(t, syscall.SIGTERM)
			got := h.told(t)
			sum := got.sum()
			if got.flows != records || got.bytes != bytes || sum.Records != records || sum.LostRecords+sum.NoTemplate+sum.Broken+sum.Copies+sum.Late != 0 {
				t.Errorf("sent %d records with %d bytes, stored %d with %d, and the measures say %+v", records, bytes, got.flows, got.bytes, sum)
			}
			t.Logf("%d records sent, read and stored, %.0f a second", records, float64(records)/seconds().Seconds())
		})
	}
}

// TestRestartUnderLoad is PT-04: what a restart loses is known. A clean one loses nothing while the buffer holds. After a
// kill, flo may call more lost than was, and never less. With a small buffer the kernel drops packets, and the sequence
// numbers show how many records.
func TestRestartUnderLoad(t *testing.T) {
	for _, c := range []struct {
		name    string
		how     os.Signal
		routers int
		buffer  int // MB
		gap     time.Duration
	}{
		{"clean", syscall.SIGTERM, 10, 64, 100 * time.Millisecond},
		{"clean, and one router sends everything", syscall.SIGTERM, 1, 64, 4 * time.Second},
		{"clean, with a small buffer", syscall.SIGTERM, 10, 1, time.Second},
		{"killed", os.Kill, 10, 64, 100 * time.Millisecond},
	} {
		t.Run(c.name, func(t *testing.T) {
			// Four loads at once are more than a small machine reads, and then the buffer overflows without any restart.
			if runtime.GOMAXPROCS(0) >= 8 {
				t.Parallel()
			}
			h := newHeld(t, c.routers, c.buffer)
			h.run(t)
			stop := load(t, h.conn.LocalAddr().String(), c.routers, 50_000)
			waitFor(t, "the first flows", func() bool {
				_, err := os.Stat(h.journal)
				return err == nil && readJournal(t, h.journal).flows > 20_000
			})
			waitFor(t, "the first state on disk", func() bool { _, err := os.Stat(h.dir + "/collector/counters.json"); return err == nil })
			h.end(t, c.how)
			time.Sleep(c.gap)
			h.run(t)
			before := readJournal(t, h.journal).flows
			waitFor(t, "flows after the restart", func() bool { return readJournal(t, h.journal).flows > before+20_000 })
			time.Sleep(seconds() / 2)
			records, _ := stop()
			h.settle(t)
			h.end(t, syscall.SIGTERM)
			got := h.told(t)
			lost, sum := records-got.flows, got.sum()
			t.Logf("sent %d records, stored %d, lost %d, and flo says %d lost and %d without a template", records, got.flows, lost, sum.LostRecords, sum.NoTemplate)
			if sum.NoTemplate+sum.Broken != 0 {
				t.Errorf("the templates did not live through the restart: %+v", sum)
			}
			switch {
			case c.how == os.Kill:
				if sum.LostRecords < lost || sum.LostRecords > lost+3*50_000 {
					t.Errorf("flo says %d lost after a kill, and it was %d", sum.LostRecords, lost)
				}
			case c.buffer == 1 && lost == 0:
				t.Error("the small buffer held everything: this case tests nothing")
			case c.buffer > 1 && lost != 0:
				t.Errorf("a clean restart lost %d records", lost)
			case sum.LostRecords < lost*99/100 || sum.LostRecords > lost*101/100+uint64(c.routers):
				t.Errorf("flo says %d lost, and it was %d", sum.LostRecords, lost)
			}
		})
	}
}
