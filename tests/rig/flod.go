// Package rig runs the program flod for the tests that need the whole of flo: tests/e2e and tests/load.
package rig

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/control"
)

// Scenarios is where the made-up networks are, and Bin where make build puts the programs. Both are seen from a folder of tests.
const (
	Scenarios = "../../testdata/scenarios"
	Bin       = "../../bin"
)

// Flod says how to run flod.
type Flod struct {
	Dir      string   // for its options, its state and its spool. A second start in it goes on where the first one stopped
	Settings string   // the folder with the published settings
	Database string   // in the ClickHouse of FLO_TEST_CLICKHOUSE
	Clock    string   // "traffic", or "system" for flows that come as they pass
	Held     *os.File // a socket that stays open between two runs, as systemd holds it. nil: flod opens its own
}

// Program is a running flod.
type Program struct {
	Address string // where it listens for flows
	Control control.Collector
	Process *os.Process

	log   *output
	cmd   *exec.Cmd
	live  bool // it has the clock of the system
	ended bool
}

// NextMinute waits for the begin of a minute. flogen begins with the minute that runs, and flod says only of a minute which it saw whole
// that nothing is missing. So flows that come as they pass begin with a new one, after the start of flod.
func NextMinute(t *testing.T) time.Time {
	t.Helper()
	begin := time.Now().Truncate(time.Minute).Add(time.Minute)
	select {
	case <-t.Context().Done():
		t.Fatal(t.Context().Err())
	case <-time.After(time.Until(begin)):
	}
	return begin
}

var listensOn = regexp.MustCompile(`flod collects" listen=\[(127\.0\.0\.1:\d+)\]`)

// Start runs flod, and waits until it listens. It ends with the test.
func (f Flod) Start(t *testing.T) *Program {
	t.Helper()
	options := fmt.Sprintf("[collector]\nlisten = [\"127.0.0.1:0\"]\nclock = %q\ndirectory = %q\n[settings]\ndirectory = %q\n[spool]\ndirectory = %q\n[clickhouse]\naddress = %q\ndatabase = %q\nuser = \"default\"\npassword_file = \"\"\n",
		f.Clock, filepath.Join(f.Dir, "collector"), f.Settings, filepath.Join(f.Dir, "spool"), os.Getenv("FLO_TEST_CLICKHOUSE"), f.Database)
	if err := os.WriteFile(filepath.Join(f.Dir, "config.toml"), []byte(options), 0o600); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(f.Dir, "control.sock")
	p := &Program{Control: control.Dial(socket), log: new(output), live: f.Clock == "system"}
	args := []string{filepath.Join(Bin, "flod"), "-config", f.Dir, "-control", socket}
	if f.Held == nil {
		p.cmd = exec.CommandContext(t.Context(), args[0], args[1:]...)
	} else {
		p.cmd = exec.CommandContext(t.Context(), "sh", append([]string{"-c", `LISTEN_PID=$$ exec "$0" "$@"`}, args...)...)
		p.cmd.Env, p.cmd.ExtraFiles = append(os.Environ(), "LISTEN_FDS=1"), []*os.File{f.Held}
	}
	p.cmd.Cancel = func() error { return p.cmd.Process.Signal(syscall.SIGTERM) }
	p.cmd.Stderr = p.log
	if err := p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	p.Process = p.cmd.Process
	t.Cleanup(func() {
		p.end(t)
		if t.Failed() {
			t.Logf("flod says:\n%s", p.log)
		}
	})
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if m := listensOn.FindStringSubmatch(p.log.String()); m != nil {
			p.Address = m[1]
			return p
		}
		if time.Now().After(deadline) {
			t.Fatal("flod does not listen after 30 seconds")
		}
	}
}

// Stop ends flod as systemd does.
func (p *Program) Stop(t *testing.T) {
	t.Helper()
	if err := p.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	p.end(t)
}

func (p *Program) end(t *testing.T) {
	t.Helper()
	if p.ended {
		return
	}
	p.ended = true
	if err := p.cmd.Wait(); err != nil && p.cmd.ProcessState.ExitCode() != 0 {
		t.Errorf("flod did not end cleanly: %v", err)
	}
}

// Drain waits until flod has stored all that it received, up to a limit. It listens no more then.
func (p *Program) Drain(t *testing.T, limit time.Duration) {
	t.Helper()
	if p.live {
		p.closeMinute(t)
	}
	if err := p.Control.Drain(t.Context(), limit); err != nil {
		t.Fatal(err)
	}
	s, err := p.Control.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if s.Spool.Records > 0 {
		t.Errorf("%d flows still wait after the drain", s.Spool.Records)
	}
	for _, d := range s.Spool.Databases {
		if d.Error != "" {
			t.Errorf("the feed of %s: %s", d.Name, d.Error)
		}
	}
	t.Logf("flod %s stored batch %d. Its faults: %q", s.Version, s.Spool.Batch, s.Faults)
}

// closeMinute waits until flod has closed the minute that runs now: what it measured in an open one is not in the database.
func (p *Program) closeMinute(t *testing.T) {
	t.Helper()
	now := time.Now().Truncate(time.Minute).Unix()
	for deadline := time.Now().Add(90 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		s, err := p.Control.Status(t.Context())
		if err == nil && s.Last.Time >= now {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("flod closed no minute in 90 seconds: %v", err)
		}
	}
}

// output keeps what a program writes, for several goroutines.
type output struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (o *output) Write(b []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.text.Write(b)
}

func (o *output) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return strings.TrimSpace(o.text.String())
}

// Database is the name of the flow database behind a pool of testdb.
func Database(t *testing.T, p *chpool.Pool) (name string) {
	t.Helper()
	var n proto.ColStr
	err := p.Do(t.Context(), ch.Query{Body: "SELECT currentDatabase() AS n", Result: proto.Results{{Name: "n", Data: &n}}, OnResult: func(context.Context, proto.Block) error {
		if n.Rows() > 0 {
			name = n.Row(0)
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	return name
}
