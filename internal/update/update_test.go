package update

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func (h *host) update(q Request) Outcome {
	h.t.Helper()
	if q.Channel == "" {
		q.Channel = "prerelease"
	}
	out, err := h.updater().Update(h.t.Context(), q)
	must(h.t, err)
	return out
}

func (h *host) wantVersion(want string) {
	h.t.Helper()
	if h.version != want {
		h.t.Errorf("version %s is installed, want %s", h.version, want)
	}
	for _, name := range units {
		if !h.state[name].up() {
			h.t.Errorf("%s does not run", name)
		}
	}
	if h.state[socket].run != "run-1" {
		h.t.Error("the socket was opened again: flows were lost")
	}
}

// PT-14 with a made-up server: from one release to the next.
func TestUpdate(t *testing.T) {
	h := newHost(t, "1.0.0")
	h.release("1.0.0", "", "")
	h.release("1.1.0-rc.1", "New: a page.\n\nFixed: a word.", "")
	out := h.update(Request{})
	if out.Status != Updated || out.To != "1.1.0-rc.1" || out.Notes != "New: a page.\nFixed: a word." {
		t.Fatalf("%+v", out)
	}
	if !slices.Equal(out.NewOptions, []string{"log.level = info  How much."}) {
		t.Errorf("the new options are %q", out.NewOptions)
	}
	h.wantVersion("1.1.0-rc.1")
	if h.data != "sites: S01, tables of 1.1.0-rc.1" {
		t.Errorf("the settings database has %q", h.data)
	}
	stop, dump, install, tables, start := h.position("systemctl stop"), h.position("pg_dump"), h.position("apt-get"), h.position("flo self-update upgrade-database"), h.position("systemctl start flo-api")
	if stop < 0 || !slices.IsSorted([]int{stop, dump, install, tables, start}) {
		t.Errorf("the steps ran in another order:\n%s", strings.Join(h.ran, "\n"))
	}
	state, err := ReadState(filepath.Join(h.dir, "update"))
	must(t, err)
	if state.Result != Updated || state.From != "1.0.0" || state.Unfinished {
		t.Errorf("the record says %+v", state)
	}
	if again := h.update(Request{}); again.Status != UpToDate {
		t.Errorf("a second update: %+v", again)
	}
}

// Each way in which a new version can fail ends with the old one, its settings, its files and its services.
func TestAnUpdateThatFailsGoesBack(t *testing.T) {
	for _, breaks := range []string{"apt", "version", "settings", "migration", "start", "crash", "health"} {
		t.Run(breaks, func(t *testing.T) {
			h := newHost(t, "1.0.0")
			h.release("1.0.0", "", "")
			h.release("1.1.0", "", breaks)
			changed := []string{"2026-01-02 04:00 UTC Example Admin created site S02"}
			h.changed = changed
			out := h.update(Request{Unattended: true})
			if out.Status != Failed || !strings.Contains(out.Message, "flo 1.0.0 runs again") || len(out.Lost) == 0 || out.Lost[0] != changed[0] {
				t.Fatalf("%+v", out)
			}
			h.wantVersion("1.0.0")
			if h.data != "sites: S01, tables of 1.0.0" {
				t.Errorf("the settings database has %q", h.data)
			}
			if a, b := h.read("published/settings.json"), h.read("collector/settings.json"); a != "version 60" || b != "copy of 60" {
				t.Errorf("the published settings are %q, and the copy of the collector %q", a, b)
			}
			if h.read("collector/templates") != "kept" {
				t.Error("the templates of the collector are gone")
			}
			if _, err := os.Stat(filepath.Join(h.dir, "etc/conf.d")); !os.IsNotExist(err) {
				t.Errorf("a file of the newer release stays in the settings: %v", err)
			}
			info, err := os.Stat(filepath.Join(h.dir, "etc/clickhouse.password"))
			must(t, err)
			if info.Mode().Perm() != 0o440 {
				t.Errorf("the password file has the mode %o", info.Mode().Perm())
			}
			// The old collector first, then the database, its numbers, and only then who uses them.
			back := h.position("pg_restore")
			raise, start := h.position("flo self-update raise-numbers"), h.lastPosition("systemctl start flo-api")
			if apt := h.lastPosition("apt-get"); !slices.IsSorted([]int{apt, back, raise, start}) || start < 0 {
				t.Errorf("the steps ran in another order:\n%s", strings.Join(h.ran, "\n"))
			}
			if again := h.update(Request{Unattended: true}); again.Status != Skipped {
				t.Errorf("the timer tries it again: %+v", again)
			}
			h.release("1.1.1", "", "")
			if next := h.update(Request{Unattended: true}); next.Status != Updated {
				t.Errorf("the timer does not take the next release: %+v", next)
			}
		})
	}
}

// What was critical before the update is no reason to go back.
func TestAHostThatWasNotHealthyBefore(t *testing.T) {
	h := newHost(t, "1.0.0")
	h.release("1.0.0", "", "health")
	h.release("1.1.0", "", "health")
	h.broken = "health"
	if out := h.update(Request{}); out.Status != Updated {
		t.Errorf("%+v", out)
	}
}

func TestNothingIsInstalledWithoutTheSignature(t *testing.T) {
	name := "flo_1.1.0_amd64.deb"
	for what, spoil := range map[string]func(h *host) (key string, spoil func(map[string][]byte)){
		"another key": func(h *host) (string, func(map[string][]byte)) { return h.newKey("stranger"), nil },
		"a changed package": func(h *host) (string, func(map[string][]byte)) {
			return h.key, func(f map[string][]byte) { f[name] = append(f[name], ' ') }
		},
		"a changed list": func(h *host) (string, func(map[string][]byte)) {
			return h.key, func(f map[string][]byte) { f[listFile] = append(f[listFile], '\n') }
		},
		"no signature": func(h *host) (string, func(map[string][]byte)) {
			return h.key, func(f map[string][]byte) { f[signatureFile] = nil }
		},
	} {
		t.Run(what, func(t *testing.T) {
			h := newHost(t, "1.0.0")
			h.release("1.0.0", "", "")
			key, change := spoil(h)
			h.releaseSigned("1.1.0", "", "", key, change)
			if out := h.update(Request{}); out.Status != Refused {
				t.Errorf("%+v", out)
			}
			h.wantVersion("1.0.0")
			if h.starts != len(units) || h.position("apt-get") >= 0 || h.position("pg_dump") >= 0 {
				t.Errorf("something was changed:\n%s", strings.Join(h.ran, "\n"))
			}
			if _, err := os.Stat(filepath.Join(h.dir, "update/packages/1.1.0")); !os.IsNotExist(err) {
				t.Errorf("the package was kept: %v", err)
			}
		})
	}
}

func TestRollbackByHand(t *testing.T) {
	h := newHost(t, "1.0.0")
	h.release("1.0.0", "", "")
	h.release("1.1.0", "", "")
	h.update(Request{})
	changed := []string{"2026-01-02 05:00 UTC Example Admin created site S02", "the file " + filepath.Join(h.dir, "etc/conf.d/new.toml") + " goes"}
	h.data, h.changed, h.asked = "sites: S01, S02", changed[:1], nil
	h.web.Close() // without a network
	out, err := h.updater().Rollback(t.Context())
	must(t, err)
	if out.Status != RolledBack || !slices.Equal(out.Lost, changed) {
		t.Fatalf("%+v", out)
	}
	h.wantVersion("1.0.0")
	if h.data != "sites: S01, tables of 1.0.0" {
		t.Errorf("the settings database has %q", h.data)
	}
	if len(h.asked) != 1 || !strings.Contains(h.asked[0], "created site S02") {
		t.Errorf("the question does not say what goes: %q", h.asked)
	}
	if saved, _ := filepath.Glob(filepath.Join(h.dir, "update/backups/pre-rollback-*/about.json")); len(saved) != 1 {
		t.Errorf("the newer settings were not saved: %v", saved)
	}
	if _, err := h.updater().Rollback(t.Context()); err == nil || !strings.Contains(err.Error(), "no backup") {
		t.Errorf("a second way back: %v", err)
	}
}

// The power goes at any step. Afterward flo self-update refuses an update, and --rollback ends the work.
func TestAnUpdateThatStoppedHalfWay(t *testing.T) {
	for _, step := range []string{"systemctl stop", "pg_dump", "apt-get", "flo self-update upgrade-database", "systemctl start", "pg_restore", "flo self-update raise-numbers"} {
		t.Run(step, func(t *testing.T) {
			h := newHost(t, "1.0.0")
			h.release("1.0.0", "", "")
			h.release("1.1.0", "", "health")
			h.before = func(program string, args []string) error {
				if strings.HasPrefix(strings.Join(append([]string{program}, args...), " "), step) {
					h.half = program == "apt-get"
					panic("the power is gone")
				}
				return nil
			}
			func() {
				defer func() {
					if recover() == nil {
						t.Fatal("the step did not run")
					}
				}()
				h.update(Request{})
			}()
			h.before = nil
			if out := h.update(Request{Unattended: true}); out.Status != Refused || !strings.Contains(out.Message, "--rollback") {
				t.Fatalf("an update after it: %+v", out)
			}
			out, err := h.updater().Rollback(t.Context())
			must(t, err)
			if out.Status != RolledBack {
				t.Fatalf("%+v", out)
			}
			h.wantVersion("1.0.0")
			want := "sites: S01, tables of 1.0.0"
			if step == "systemctl stop" || step == "pg_dump" {
				want = "sites: S01" // nothing had begun
			}
			if h.data != want || h.read("published/settings.json") != "version 60" {
				t.Errorf("the settings database has %q, and the published settings %q", h.data, h.read("published/settings.json"))
			}
			if _, err := os.Stat(filepath.Join(h.dir, "etc/conf.d")); !os.IsNotExist(err) {
				t.Errorf("the settings have a file of the newer release: %v", err)
			}
		})
	}
}

// When the database cannot be put back, the collector goes on, and the older flo-api stays away from the newer database.
func TestAWayBackWithoutTheDatabase(t *testing.T) {
	h := newHost(t, "1.0.0")
	h.release("1.0.0", "", "")
	h.release("1.1.0", "", "health")
	h.before = func(program string, _ []string) error {
		if program == "pg_restore" {
			return exit(1)
		}
		return nil
	}
	if out := h.update(Request{}); out.Status != Failed || !strings.Contains(out.Message, "could not go back") {
		t.Fatalf("%+v", out)
	}
	if !h.state[collector].up() || !h.state[socket].up() || h.version != "1.0.0" || h.read("collector/settings.json") != "copy of 60" {
		t.Errorf("the old collector does not receive: %v, version %s", h.state, h.version)
	}
	if h.state["flo-api.service"].up() || h.state["flo-worker.service"].up() {
		t.Error("the older flo-api runs on the newer database")
	}
	h.before = nil
	out, err := h.updater().Rollback(t.Context())
	must(t, err)
	if out.Status != RolledBack {
		t.Errorf("%+v", out)
	}
	h.wantVersion("1.0.0")
}

func TestInstallFromFiles(t *testing.T) {
	h := newHost(t, "1.0.0")
	h.release("1.0.0", "", "")
	h.release("1.1.0-rc.2", "", "")
	dir := t.TempDir()
	files := Files{filepath.Join(dir, "flo_1.1.0-rc.2_amd64.deb"), filepath.Join(dir, "sums"), filepath.Join(dir, "sig")}
	for path, name := range map[string]string{files.Package: "flo_1.1.0-rc.2_amd64.deb", files.List: listFile, files.Signature: signatureFile} {
		must(t, os.WriteFile(path, h.files["/get/v1.1.0-rc.2/"+name], 0o600))
	}
	h.web.Close()
	// The timer needs a way back, and there is none: the first package came by hand.
	if out, err := h.updater().InstallFiles(t.Context(), Request{Unattended: true}, files); err != nil || out.Status != Refused {
		t.Errorf("%+v, %v", out, err)
	}
	// Nor does anybody read the question after --yes.
	const bring = "sudo flo self-update --file flo_1.0.0_amd64.deb --sums SHA256SUMS --sig SHA256SUMS.sig"
	if out, err := h.updater().InstallFiles(t.Context(), Request{Yes: true}, files); err != nil || out.Status != Refused || !strings.Contains(out.Message, bring) {
		t.Errorf("%+v, %v", out, err)
	}
	out, err := h.updater().InstallFiles(t.Context(), Request{}, files)
	must(t, err)
	if out.Status != Updated || !strings.Contains(h.asked[0], "cannot go back") || !strings.Contains(h.asked[0], bring) || !strings.Contains(out.Message, bring+", and then sudo flo self-update --rollback") {
		t.Errorf("%+v after the question %q", out, h.asked)
	}
	h.wantVersion("1.1.0-rc.2")
}

// The first package came with apt. Once flo has it too, the first update from a file goes back by itself.
func TestTheFirstUpdateFromAFileGoesBack(t *testing.T) {
	h := newHost(t, "1.0.0")
	h.release("1.0.0", "", "")
	h.release("1.1.0", "", "crash")
	h.web.Close()
	give := func(version string) Outcome {
		dir := t.TempDir()
		files := Files{filepath.Join(dir, "flo_"+version+"_amd64.deb"), filepath.Join(dir, listFile), filepath.Join(dir, signatureFile)}
		for _, path := range []string{files.Package, files.List, files.Signature} {
			must(t, os.WriteFile(path, h.files["/get/v"+version+"/"+filepath.Base(path)], 0o600))
		}
		out, err := h.updater().InstallFiles(t.Context(), Request{Yes: true}, files)
		must(t, err)
		return out
	}
	if out := give("1.0.0"); out.Status != Updated {
		t.Fatalf("%+v", out)
	}
	if out := give("1.1.0"); out.Status != Failed || !strings.Contains(out.Message, "flo 1.0.0 runs again") {
		t.Errorf("%+v", out)
	}
	h.wantVersion("1.0.0")
}

// The timer fails at night, and nobody sees it.
func TestTheTimerCannotReachGitHub(t *testing.T) {
	h := newHost(t, "1.0.0")
	h.release("1.0.0", "", "")
	serve := h.web.Config.Handler
	h.web.Config.Handler = http.NotFoundHandler()
	night := func(q Request) State {
		q.Channel = "stable"
		_, _ = h.updater().Update(t.Context(), q)
		return h.record()
	}
	if s := night(Request{}); !s.Unreached.IsZero() {
		t.Errorf("a person saw it: %+v", s)
	}
	first := night(Request{Unattended: true}).Unreached
	if again := night(Request{Unattended: true}).Unreached; first.IsZero() || !again.Equal(first) {
		t.Errorf("since %s, and then since %s", first, again)
	}
	h.web.Config.Handler = serve
	if s := night(Request{Unattended: true}); !s.Unreached.IsZero() {
		t.Errorf("GitHub answers again: %+v", s)
	}
}

func TestOneUpdateAtATime(t *testing.T) {
	h := newHost(t, "1.0.0")
	h.release("1.1.0", "", "")
	unlock, err := h.updater().lock()
	must(t, err)
	if _, err := h.updater().Update(t.Context(), Request{Channel: "prerelease"}); err != errBusy {
		t.Errorf("a second update: %v", err)
	}
	unlock()
	must(t, os.Chmod(filepath.Join(h.dir, "update"), 0o777))
	if _, err := h.updater().Update(t.Context(), Request{Channel: "prerelease"}); err == nil || !strings.Contains(err.Error(), "only root") {
		t.Errorf("a folder that everybody can write to: %v", err)
	}
}

func TestAHalfInstalledPackageStopsTheUpdate(t *testing.T) {
	h := newHost(t, "1.0.0")
	h.release("1.1.0", "", "")
	h.half = true
	if out := h.update(Request{}); out.Status != Refused || !strings.Contains(out.Message, "dpkg --configure -a") {
		t.Errorf("%+v", out)
	}
	h.wantVersion("1.0.0")
}

func TestAMistakeInTheSettingsStopsTheUpdate(t *testing.T) {
	h := newHost(t, "1.0.0")
	h.release("1.0.0", "", "")
	h.release("1.1.0", "", "")
	u := h.updater()
	h.write("etc/conf.d/mine.toml", "[update]\nsetle = \"5s\"\n")
	out, err := u.Update(t.Context(), Request{Channel: "prerelease"})
	if err != nil || out.Status != Refused || !strings.Contains(out.Message, "mine.toml:2") {
		t.Errorf("%+v, %v", out, err)
	}
	h.wantVersion("1.0.0")
}

func TestGitHubCountsTheQuestions(t *testing.T) {
	h := newHost(t, "1.0.0")
	u := h.updater()
	limited := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset", "1767323045")
		w.WriteHeader(http.StatusForbidden)
	}))
	defer limited.Close()
	u.github.api, u.github.http = limited.URL, limited.Client()
	if _, err := u.Check(t.Context(), Request{Channel: "stable"}); err == nil || !strings.Contains(err.Error(), "03:04 UTC") {
		t.Errorf("got %v", err)
	}
}
