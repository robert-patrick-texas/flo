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

	dir, file string
}

var viewer = model.Viewer{Key: "account:1", Account: 1, Name: "Example Admin", Role: model.Admin}

// play sends a scenario from flogen to the program flod, over UDP and as fast as the rate allows, and waits until all of it is
// in the flow database.
func play(t *testing.T, name string) *played {
	t.Helper()
	p := newPlay(t, name)
	flod := p.start(t, nil)
	if err := p.send(t.Context(), flod.address); err != nil {
		t.Fatal(err)
	}
	flod.drain(t)
	p.read(t)
	return p
}

// newPlay makes the folders, the settings and the database of a run.
func newPlay(t *testing.T, name string) *played {
	t.Helper()
	p := &played{flows: testdb.ClickHouse(t), dir: t.TempDir(), file: filepath.Join(scenarios, name+".toml")}
	run(t, nil, filepath.Join(bin, "flogen"), "files", p.file, "--out", p.published(), "--loopback")
	return p
}

func (p *played) published() string { return filepath.Join(p.dir, "published") }

// send plays the scenario to an address.
func (p *played) send(ctx context.Context, to string) error {
	out, err := exec.CommandContext(ctx, filepath.Join(bin, "flogen"), "send", p.file, "--out", p.published(), "--loopback", "--to", to+","+to).CombinedOutput()
	if err != nil {
		return fmt.Errorf("flogen: %w\n%s", err, out)
	}
	return nil
}

// read takes the truth of the run, and makes the query layer.
func (p *played) read(t *testing.T) {
	t.Helper()
	var err error
	if p.truth, err = truth.Read(filepath.Join(p.published(), "truth.json")); err != nil {
		t.Fatal(err)
	}
	if p.settings, err = model.ReadSettings(filepath.Join(p.published(), "settings.json")); err != nil {
		t.Fatal(err)
	}
	clock := new(model.TestClock)
	clock.Set(p.truth.To.Add(time.Hour))
	p.query = query.New(query.Options{Pool: p.flows, Settings: fixed{p.settings}, Explain: ranges.Explain, Clock: clock, Limits: func() query.Limits {
		return query.Limits{Timeout: time.Minute, Memory: 16 << 30, ReadRecords: 1e10, AtOnce: 8, PerAccount: 8, Cores: 8, ExportRows: 1e6, ExportSize: 1 << 30}
	}})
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
	ended   bool
}

var listensOn = regexp.MustCompile(`flod collects" listen=\[(127\.0\.0\.1:\d+)\]`)

// start runs the program flod with the clock of the traffic. It ends with the test. held is a socket that stays open between
// two runs, as systemd holds it. nil: flod opens its own.
func (p *played) start(t *testing.T, held *os.File) *program {
	t.Helper()
	options := fmt.Sprintf("[collector]\nlisten = [\"127.0.0.1:0\"]\nclock = \"traffic\"\ndirectory = %q\n[settings]\ndirectory = %q\n[spool]\ndirectory = %q\n[clickhouse]\naddress = %q\ndatabase = %q\nuser = \"default\"\npassword_file = \"\"\n",
		filepath.Join(p.dir, "collector"), p.published(), filepath.Join(p.dir, "spool"), os.Getenv("FLO_TEST_CLICKHOUSE"), databaseName(t, p.flows))
	if err := os.WriteFile(filepath.Join(p.dir, "config.toml"), []byte(options), 0o600); err != nil {
		t.Fatal(err)
	}
	f := &program{socket: filepath.Join(p.dir, "control.sock"), log: new(output)}
	flod := []string{filepath.Join(bin, "flod"), "-config", p.dir, "-control", f.socket}
	if held == nil {
		f.cmd = exec.CommandContext(t.Context(), flod[0], flod[1:]...)
	} else {
		f.cmd = exec.CommandContext(t.Context(), "sh", append([]string{"-c", `LISTEN_PID=$$ exec "$0" "$@"`}, flod...)...)
		f.cmd.Env, f.cmd.ExtraFiles = append(os.Environ(), "LISTEN_FDS=1"), []*os.File{held}
	}
	f.cmd.Cancel = func() error { return f.cmd.Process.Signal(syscall.SIGTERM) }
	f.cmd.Stderr = f.log
	if err := f.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		f.end(t)
		if t.Failed() {
			t.Logf("flod says:\n%s", f.log)
		}
	})
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if m := listensOn.FindStringSubmatch(f.log.String()); m != nil {
			f.address = m[1]
			return f
		}
		if time.Now().After(deadline) {
			t.Fatal("flod does not listen after 30 seconds")
		}
	}
}

// stop ends flod as systemd does, and end waits for it.
func (p *program) stop(t *testing.T) {
	t.Helper()
	if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	p.end(t)
}

func (p *program) end(t *testing.T) {
	t.Helper()
	if p.ended {
		return
	}
	p.ended = true
	if err := p.cmd.Wait(); err != nil && p.cmd.ProcessState.ExitCode() != 0 {
		t.Errorf("flod did not end cleanly: %v", err)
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
