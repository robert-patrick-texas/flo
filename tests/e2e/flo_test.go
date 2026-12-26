//go:build e2e

package e2e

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
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/ranges"
	"github.com/robert-patrick-texas/flo/internal/testdb"
	"github.com/robert-patrick-texas/flo/internal/truth"
)

// scenarios is where the made-up networks are, and bin where make build puts the programs.
const (
	scenarios = "../../testdata/scenarios"
	bin       = "../../bin"
)

// played is what is left of a scenario that went through flod into the flow database.
type played struct {
	truth    *model.Truth
	settings *model.Settings
	flows    *chpool.Pool
	query    *query.Querier
}

var viewer = model.Viewer{Key: "account:1", Account: 1, Name: "Example Admin", Role: model.Admin}

// play sends a scenario from flogen to the program flod, over UDP and as fast as the rate allows, and waits until all of it is
// in the flow database.
func play(t *testing.T, name string) *played {
	t.Helper()
	p := &played{flows: testdb.ClickHouse(t)}
	dir, file := t.TempDir(), filepath.Join(scenarios, name+".toml")
	published := filepath.Join(dir, "published")
	run(t, nil, filepath.Join(bin, "flogen"), "files", file, "--out", published, "--loopback")
	flod := startFlod(t, dir, published, databaseName(t, p.flows))
	run(t, nil, filepath.Join(bin, "flogen"), "send", file, "--out", published, "--loopback", "--to", flod.address+","+flod.address)
	flod.drain(t)
	var err error
	if p.truth, err = truth.Read(filepath.Join(published, "truth.json")); err != nil {
		t.Fatal(err)
	}
	if p.settings, err = model.ReadSettings(filepath.Join(published, "settings.json")); err != nil {
		t.Fatal(err)
	}
	clock := new(model.TestClock)
	clock.Set(p.truth.To.Add(time.Hour))
	p.query = query.New(query.Options{Pool: p.flows, Settings: fixed{p.settings}, Explain: ranges.ExplainRange, Clock: clock, Limits: func() query.Limits {
		return query.Limits{Timeout: time.Minute, Memory: 16 << 30, ReadRecords: 1e10, AtOnce: 8, PerAccount: 8, Cores: 8, ExportRows: 1e6, ExportSize: 1 << 30}
	}})
	return p
}

type fixed struct{ s *model.Settings }

func (f fixed) Current() *model.Settings { return f.s }

func databaseName(t *testing.T, p *chpool.Pool) (name string) {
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

// program is a running flod.
type program struct {
	address string // where it listens for flows
	socket  string
	log     *output
	cmd     *exec.Cmd
}

var listensOn = regexp.MustCompile(`flod collects" listen=\[(127\.0\.0\.1:\d+)\]`)

// startFlod runs the program with a folder of its own, and the clock of the traffic. It ends with the test.
func startFlod(t *testing.T, dir, published, database string) *program {
	t.Helper()
	options := fmt.Sprintf("[collector]\nlisten = [\"127.0.0.1:0\"]\nclock = \"traffic\"\ndirectory = %q\n[settings]\ndirectory = %q\n[spool]\ndirectory = %q\n[clickhouse]\naddress = %q\ndatabase = %q\nuser = \"default\"\npassword_file = \"\"\n",
		filepath.Join(dir, "collector"), published, filepath.Join(dir, "spool"), os.Getenv("FLO_TEST_CLICKHOUSE"), database)
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(options), 0o600); err != nil {
		t.Fatal(err)
	}
	p := &program{socket: filepath.Join(dir, "control.sock"), log: new(output)}
	p.cmd = exec.CommandContext(t.Context(), filepath.Join(bin, "flod"), "-config", dir, "-control", p.socket)
	p.cmd.Cancel = func() error { return p.cmd.Process.Signal(syscall.SIGTERM) }
	p.cmd.Stderr = p.log
	if err := p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := p.cmd.Wait(); err != nil && p.cmd.ProcessState.ExitCode() != 0 {
			t.Errorf("flod did not end cleanly: %v", err)
		}
		if t.Failed() {
			t.Logf("flod says:\n%s", p.log)
		}
	})
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if m := listensOn.FindStringSubmatch(p.log.String()); m != nil {
			p.address = m[1]
			return p
		}
		if time.Now().After(deadline) {
			t.Fatal("flod does not listen after 30 seconds")
		}
	}
}

// drain waits until flod has stored all that it received. It listens no more then.
func (p *program) drain(t *testing.T) {
	t.Helper()
	flod := control.Dial(p.socket)
	if err := flod.Drain(t.Context(), 5*time.Minute); err != nil {
		t.Fatal(err)
	}
	s, err := flod.Status(t.Context())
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
