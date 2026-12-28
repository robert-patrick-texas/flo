//go:build e2e

package e2e

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/testdb"
	"github.com/robert-patrick-texas/flo/internal/truth"
	"github.com/robert-patrick-texas/flo/tests/rig"
)

const (
	scenarios = rig.Scenarios
	bin       = rig.Bin
)

// played is what is left of a scenario that went through flod into the flow database.
type played struct {
	truth    *model.Truth
	settings *model.Settings
	flows    *chpool.Pool
	query    *query.Querier

	dir, file, database string
	live                bool          // the scenario takes its real time, by the clock of the system
	late                time.Duration // how much later than after a minute a router can report a transfer: contract/query.md
}

var viewer = rig.Viewer

// play sends a scenario from flogen to the program flod, over UDP, and waits until all of it is in the flow database. The flows come as
// fast as the rate allows. Those of a scenario that needs the clock of the system come as they pass.
func play(t *testing.T, name string) *played {
	t.Helper()
	p := newPlay(t, name)
	flod := p.start(t, nil)
	if p.live {
		rig.NextMinute(t)
	}
	if err := p.send(t.Context(), flod.Address); err != nil {
		t.Fatal(err)
	}
	drain(t, flod)
	p.read(t)
	return p
}

// newPlay makes the folders, the settings and the database of a run.
func newPlay(t *testing.T, name string) *played {
	t.Helper()
	p := &played{flows: testdb.ClickHouse(t), dir: t.TempDir(), file: filepath.Join(scenarios, name+".toml")}
	p.database = testdb.Reach(t, p.flows).Database
	scenario, err := flogen.Load(p.file)
	if err != nil {
		t.Fatal(err)
	}
	p.live = scenario.Clock == "system"
	p.late = 15 * time.Second
	for _, x := range scenario.Routers {
		p.late = max(p.late, time.Duration(max(60, x.Active)-60+max(15, x.Inactive))*time.Second)
	}
	if slices.ContainsFunc(scenario.Faults, func(f flogen.Fault) bool { return f.Kind == "same-start" }) {
		p.late += time.Minute // such a router reports with the next full minute after the timeout
	}
	run(t, nil, filepath.Join(bin, "flogen"), "files", p.file, "--out", p.published(), "--loopback")
	return p
}

func (p *played) published() string { return filepath.Join(p.dir, "published") }

// send plays the scenario to an address.
func (p *played) send(ctx context.Context, to string) error {
	args := []string{"send", p.file, "--out", p.published(), "--loopback", "--to", to + "," + to}
	if p.live {
		args = append(args, "--now")
	}
	out, err := exec.CommandContext(ctx, filepath.Join(bin, "flogen"), args...).CombinedOutput()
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
	if p.settings, err = model.ReadSettings(filepath.Join(p.published(), model.SettingsFile)); err != nil {
		t.Fatal(err)
	}
	p.query = rig.Questions(p.flows, p.settings, p.truth)
}

// start runs the program flod, and drain waits until it has stored all that it received.
func (p *played) start(t *testing.T, held *os.File) *rig.Program {
	t.Helper()
	clock := "traffic"
	if p.live {
		clock = "system"
	}
	return rig.Flod{Dir: p.dir, Settings: p.published(), Database: p.database, Clock: clock, Held: held}.Start(t)
}

func drain(t *testing.T, flod *rig.Program) {
	t.Helper()
	flod.Drain(t, 5*time.Minute)
}
