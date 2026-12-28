//go:build load

package load

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/testdb"
	"github.com/robert-patrick-texas/flo/internal/truth"
	"github.com/robert-patrick-texas/flo/tests/rig"
)

// traffic is one run of flogen into flod.
type traffic struct {
	flows    *chpool.Pool
	database string
	settings *model.Settings
	truth    *model.Truth
	watch    *watch

	ended time.Time // the last packet left
	late  float64   // seconds: the most that a packet left after its second was over
	empty float64   // seconds from ended until the spool held nothing
}

// scenario writes a file of testdata with another size.
func scenario(t *testing.T, dir, name string, change map[string]string) string {
	t.Helper()
	text, err := os.ReadFile(filepath.Join(rig.Scenarios, name+".toml"))
	if err != nil {
		t.Fatal(err)
	}
	for pattern, line := range change {
		at := regexp.MustCompile("(?m)^" + pattern + "$")
		if len(at.FindAll(text, -1)) != 1 {
			t.Fatalf("%s.toml has no single line %s", name, pattern)
		}
		text = at.ReplaceAll(text, []byte(line))
	}
	file := filepath.Join(dir, name+".toml")
	if err := os.WriteFile(file, text, 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

// send plays a scenario as it passes, by the clock of the system, through a flod of its own into a database of its own. It returns
// when all of it is stored.
func send(t *testing.T, dir, file string) *traffic {
	t.Helper()
	r := &traffic{flows: testdb.ClickHouse(t)}
	r.database = rig.Database(t, r.flows)
	published := filepath.Join(dir, "published")
	r.settings = settingsOf(t, file, published)
	flod := rig.Flod{Dir: dir, Settings: published, Database: r.database, Clock: "system"}.Start(t)

	t.Logf("the flows begin at %s", rig.NextMinute(t).Format(time.TimeOnly))
	var out bytes.Buffer
	flogen := exec.CommandContext(t.Context(), filepath.Join(rig.Bin, "flogen"), "send", file, "--now", "--loopback", "--out", published, "--to", flod.Address)
	flogen.Env = append(os.Environ(), "GOGC=400") // it holds 40 GB, and to look through them for what is free takes it out of step at the full rate
	flogen.Stdout, flogen.Stderr = &out, &out
	if err := flogen.Start(); err != nil {
		t.Fatal(err)
	}
	r.watch = watches(t, flod, flogen.Process.Pid, r.flows)
	err := flogen.Wait()
	r.ended = time.Now()
	t.Logf("flogen: %s", bytes.TrimSpace(out.Bytes()))
	if err != nil {
		t.Fatalf("flogen: %v", err)
	}
	m := regexp.MustCompile(`at most ([\d.]+) s late`).FindSubmatch(out.Bytes())
	if m == nil {
		t.Fatal("flogen does not say how late it was")
	}
	r.late, _ = strconv.ParseFloat(string(m[1]), 64)

	r.empty = r.watch.empty(t, r.ended)
	flod.Drain(t, 30*time.Minute)
	r.watch.end()
	flod.Stop(t)
	if r.truth, err = truth.Read(filepath.Join(published, "truth.json")); err != nil {
		t.Fatal(err)
	}
	return r
}

// settingsOf writes the settings of a scenario for flod.
func settingsOf(t *testing.T, file, folder string) *model.Settings {
	t.Helper()
	s, err := flogen.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	r := &flogen.Run{Scenario: s, Loopback: true}
	if err := r.Prepare(); err != nil {
		t.Fatal(err)
	}
	if err := r.Network.WriteFiles(folder); err != nil {
		t.Fatal(err)
	}
	return r.Network.Settings
}
