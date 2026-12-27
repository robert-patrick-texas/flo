package update

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/config"
)

const worker = "flo-worker.service"

func (h *host) rollback() Outcome {
	h.t.Helper()
	out, err := h.updater().Rollback(h.t.Context())
	must(h.t, err)
	return out
}

func (h *host) record() State {
	h.t.Helper()
	s, err := ReadState(filepath.Join(h.dir, "update"))
	must(h.t, err)
	return s
}

// cut runs something, and the power goes at the first command that begins with a text.
func (h *host) cut(step string, do func()) {
	h.t.Helper()
	h.before = func(program string, args []string) error {
		if strings.HasPrefix(strings.Join(append([]string{program}, args...), " "), step) {
			panic("the power is gone")
		}
		return nil
	}
	defer func() {
		h.before = nil
		if recover() == nil {
			h.t.Fatalf("%q did not run", step)
		}
	}()
	do()
}

func (h *host) twoReleases() {
	h.release("1.0.0", "", "")
	h.release("1.1.0", "", "")
}

func (h *host) wantIn(text string, parts ...string) {
	h.t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			h.t.Errorf("%q is not in:\n%s", part, text)
		}
	}
}

// A service that ends again and again waits for its next start most of the time. It is started again after the update and
// after the way back, and its fault is said, and is no reason to go back.
func TestAServiceThatEndsAgainAndAgain(t *testing.T) {
	h := newHost(t, "1.0.0")
	h.twoReleases()
	h.crashes = worker
	out := h.update(Request{})
	if out.Status != Updated || !h.state[worker].up() {
		t.Fatalf("%s is %q after %+v", worker, h.state[worker].state, out)
	}
	h.wantIn(out.Message, worker+" does not run", "before too")
	out = h.rollback()
	if out.Status != RolledBack || !h.state[worker].up() {
		t.Fatalf("%s is %q after %+v", worker, h.state[worker].state, out)
	}
	h.wantIn(out.Message, worker+" does not run")
	h.wantVersion("1.0.0")
	h.health = healthCritical
	h.release("1.2.0", "", "apt")
	h.wantIn(h.update(Request{}).Message, "1.0.0 runs again", "is critical: flo check health says why. It was so before too")

	// A service that ran well before must also run well after.
	h = newHost(t, "1.0.0")
	h.twoReleases()
	h.before = func(program string, _ []string) error {
		if program == "apt-get" {
			h.crashes = map[bool]string{true: worker}[h.version == "1.0.0"]
		}
		return nil
	}
	if out := h.update(Request{}); out.Status != Failed || h.version != "1.0.0" {
		t.Errorf("the new version has the fault: %+v", out)
	}
}

func TestWhatTheHealthCheckSays(t *testing.T) {
	for _, c := range []struct {
		before, after int
		status, says  string
	}{
		{0, 1, Updated, "has a warning"},
		{0, 3, Failed, "gives no answer"},
		{1, 137, Failed, "gives no answer"},
		{0, 2, Failed, "is critical"},
		{2, 2, Updated, "is critical: flo check health says why. It was so before"},
		{2, 3, Failed, "gives no answer"},
		{3, 137, Updated, "gives no answer. It was so before"},
	} {
		h := newHost(t, "1.0.0")
		h.twoReleases()
		h.health = c.before
		h.before = func(program string, _ []string) error {
			if program == "apt-get" {
				h.health = map[bool]int{true: c.after, false: c.before}[h.version == "1.0.0"]
			}
			return nil
		}
		out := h.update(Request{Unattended: true})
		if out.Status != c.status {
			t.Errorf("from %d to %d: %+v", c.before, c.after, out)
		}
		h.wantIn(out.Message, c.says)
		h.wantIn(h.record().Message, c.says)
	}
}

// A person who edits the settings after the update must hear that a way back takes that away.
func TestAWayBackNamesTheFilesThatGo(t *testing.T) {
	h := newHost(t, "1.0.0")
	h.twoReleases()
	h.write("etc/conf.d/gone.toml", "")
	h.update(Request{})
	h.write("etc/conf.d/mine.toml", "[log]\nlevel = \"warn\"\n")
	must(t, os.Chmod(filepath.Join(h.dir, "etc/clickhouse.password"), 0o640))
	h.write("etc/clickhouse.password", "a-newer-one")
	must(t, os.Remove(filepath.Join(h.dir, "etc/conf.d/gone.toml")))
	h.asked = nil
	out := h.rollback()
	etc := filepath.Join(h.dir, "etc") + "/"
	want := []string{etc + "clickhouse.password becomes as it was", etc + "conf.d/gone.toml comes back", etc + "conf.d/mine.toml goes"}
	h.wantIn(h.asked[0], want...)
	h.wantIn(strings.Join(out.Lost, "\n"), want...)
	h.wantIn(h.asked[0]+out.Message, "These changes since then go", "config there")
	if strings.Contains(h.asked[0], "config.toml") || strings.Contains(h.asked[0], "a-newer-one") {
		t.Errorf("a file that is the same, or a password, is in the question: %s", h.asked[0])
	}
}

// The older database does not know what people changed. So the list is on the disk before anything is put back.
func TestTheListOfLostChangesOutlivesAStop(t *testing.T) {
	for _, step := range []string{"apt-get", "pg_restore", "flo self-update upgrade-database", "systemctl start"} {
		h := newHost(t, "1.0.0")
		h.twoReleases()
		h.update(Request{})
		h.changed = []string{"Example Admin created site S02"}
		h.write("etc/conf.d/mine.toml", "")
		h.cut(step, func() { h.rollback() })
		h.changed, h.asked = nil, nil
		out := h.rollback()
		h.wantIn(h.asked[0], "created site S02", "mine.toml goes")
		h.wantIn(strings.Join(out.Lost, "\n"), "created site S02", "mine.toml goes")
		h.wantIn(h.read(strings.TrimPrefix(filepath.Join(h.record().Backup, lostFile), h.dir+"/")), "created site S02")
		h.wantVersion("1.0.0")
	}
}

// A way back by hand that stopped before its own backup makes that first.
func TestAWayBackThatStoppedBeforeItsBackup(t *testing.T) {
	h := newHost(t, "1.0.0")
	h.twoReleases()
	h.update(Request{})
	h.cut("pg_dump", func() { h.rollback() })
	if out := h.rollback(); out.Status != RolledBack || h.record().Newer == "" {
		t.Errorf("%+v, %+v", out, h.record())
	}
	h.wantVersion("1.0.0")
}

func TestTheTimerLeavesWhatAPersonLeft(t *testing.T) {
	h := newHost(t, "1.0.0")
	h.twoReleases()
	h.update(Request{})
	h.wantIn(h.rollback().Message, "does not install 1.1.0 again")
	if out := h.update(Request{Unattended: true}); out.Status != Skipped || h.version != "1.0.0" {
		t.Errorf("the timer that night: %+v", out)
	}
	if out := h.update(Request{}); out.Status != Updated || len(h.record().Failed) != 0 {
		t.Errorf("a person takes it again: %+v, %+v", out, h.record())
	}
}

// Without a package of the version before, flo ends a stopped update forward, also when only the new one is on the disk.
func TestAStoppedUpdateWithoutAWayBack(t *testing.T) {
	for _, step := range []string{"systemctl stop", "pg_dump", "apt-get", "flo self-update upgrade-database", "systemctl start"} {
		h := newHost(t, "1.0.0")
		h.release("1.1.0", "", "")
		h.cut(step, func() { h.update(Request{}) })
		h.web.Close()
		h.wantIn(h.refusedUpdate().Message, "--rollback")
		want := "1.1.0"
		if step == "systemctl stop" || step == "pg_dump" {
			want = "1.0.0"
		}
		out := h.rollback()
		h.wantVersion(want)
		if want == "1.1.0" && (out.Status != Updated || out.From != "1.0.0" || !strings.Contains(h.data, "tables of 1.1.0")) {
			t.Errorf("%s: %+v, and the database has %q", step, out, h.data)
		}
		if s := h.record(); s.Unfinished || len(s.Running) != len(units) {
			t.Errorf("%s: the record says %+v", step, s)
		}
	}
}

// refusedUpdate tries an update from a file: that needs no network.
func (h *host) refusedUpdate() Outcome {
	h.t.Helper()
	out, err := h.updater().InstallFiles(h.t.Context(), Request{}, Files{Package: "flo_1.2.0_amd64.deb"})
	must(h.t, err)
	if out.Status != Refused {
		h.t.Errorf("an update after the stop: %+v", out)
	}
	return out
}

// The first package came by hand, so it is not on the disk. A person brings it, and then goes back without a network.
func TestAPackageThatAPersonBringsForTheWayBack(t *testing.T) {
	h := newHost(t, "1.0.0")
	h.release("1.1.0", "", "")
	h.update(Request{})
	h.release("1.0.0", "", "")
	h.web.Close()
	if _, err := h.updater().Rollback(t.Context()); err == nil || !strings.Contains(err.Error(), "--file") {
		t.Fatalf("without the package: %v", err)
	}
	h.bring("1.0.0")
	if out := h.rollback(); out.Status != RolledBack {
		t.Errorf("%+v", out)
	}
	h.wantVersion("1.0.0")

	// Also for an update that stopped half way.
	h = newHost(t, "1.0.0")
	h.release("1.1.0", "", "")
	h.cut("flo self-update upgrade-database", func() { h.update(Request{}) })
	h.release("1.0.0", "", "")
	h.web.Close()
	h.bring("1.0.0")
	if out := h.rollback(); out.Status != RolledBack {
		t.Errorf("%+v", out)
	}
	h.wantVersion("1.0.0")
}

// bring gives flo the files of a release that it does not install.
func (h *host) bring(version string) {
	h.t.Helper()
	var paths []string
	for _, file := range []string{"flo_" + version + "_amd64.deb", listFile, signatureFile} {
		h.write("brought/"+file, string(h.files["/get/v"+version+"/"+file]))
		paths = append(paths, filepath.Join(h.dir, "brought", file))
	}
	out, err := h.updater().InstallFiles(h.t.Context(), Request{}, Files{paths[0], paths[1], paths[2]})
	if err != nil || out.Status != Refused || !strings.Contains(out.Message, "--rollback") {
		h.t.Fatalf("%+v, %v", out, err)
	}
}

func TestAFailureWithoutAWayBack(t *testing.T) {
	h := newHost(t, "1.0.0")
	h.release("1.1.0", "", "migration")
	out := h.update(Request{})
	h.wantIn(out.Message, "What is installed now stays", "--version 1.1.0")
	if out.Status != Failed || h.record().Unfinished {
		t.Errorf("%+v, %+v", out, h.record())
	}
	h.wantVersion("1.1.0")
}

// The backup cannot be made: nothing changes, everything runs, and the record says what happened.
func TestABackupThatFails(t *testing.T) {
	h := newHost(t, "1.0.0")
	h.twoReleases()
	h.before = func(program string, _ []string) error {
		if program == "pg_dump" {
			return exit(1)
		}
		return nil
	}
	if _, err := h.updater().Update(t.Context(), Request{Channel: "stable"}); err == nil || !strings.Contains(err.Error(), "nothing was changed") {
		t.Errorf("got %v", err)
	}
	h.wantVersion("1.0.0")
	if s := h.record(); s.Unfinished || s.Result != Failed {
		t.Errorf("the record says %+v", s)
	}
}

// Programs of an older release may not know the newer settings. With a backup of its own, --rollback is the way.
func TestAnOlderReleaseByItsVersion(t *testing.T) {
	h := newHost(t, "1.0.0")
	h.twoReleases()
	h.update(Request{})
	v := version(t, "1.0.0")
	if out := h.update(Request{Version: &v}); out.Status != Refused || !strings.Contains(out.Message, "--rollback") || h.version != "1.1.0" {
		t.Errorf("with a backup: %+v", out)
	}

	h = newHost(t, "1.1.0")
	h.twoReleases()
	out := h.update(Request{Version: &v})
	if out.Status != Updated || h.version != "1.0.0" {
		t.Fatalf("without one: %+v", out)
	}
	h.wantIn(h.asked[0], "may not know its settings")
	h.wantIn(out.Message, "may not know its settings", "does not install 1.1.0 again")
	if next := h.update(Request{Unattended: true}); next.Status != Skipped {
		t.Errorf("the timer that night: %+v", next)
	}
	h.web.Close() // the package of the newer one stayed for the way back
	if out := h.rollback(); out.Status != RolledBack {
		t.Errorf("%+v", out)
	}
	h.wantVersion("1.1.0")
}

// The version that refuses the settings is installed, and apt failed once. --rollback goes on from there.
func TestAWayBackFromAReleaseThatRefusesTheSettings(t *testing.T) {
	h := newHost(t, "1.0.0")
	h.release("1.0.0", "", "")
	h.release("1.1.0", "", "settings")
	tries := 0
	h.before = func(program string, _ []string) error {
		if program == "apt-get" {
			if tries++; tries == 2 {
				return exit(100)
			}
		}
		return nil
	}
	if out := h.update(Request{}); out.Status != Failed || !h.record().Unfinished {
		t.Fatalf("%+v", out)
	}
	// The settings of now have a mistake, and name a database elsewhere. The backup knows better.
	u := h.updater()
	h.write("etc/conf.d/mine.toml", "[log]\nnot_known = 1\n[postgres]\nconnection = \"host=db.example.com dbname=flo\"\n")
	u.Config, _ = config.Load(filepath.Join(h.dir, "etc"))
	out, err := u.Rollback(t.Context())
	if err != nil || out.Status != RolledBack {
		t.Fatalf("%+v, %v", out, err)
	}
	h.wantVersion("1.0.0")
	if !slices.Contains(h.record().Failed, "1.1.0") {
		t.Errorf("the record says %+v", h.record())
	}
}
