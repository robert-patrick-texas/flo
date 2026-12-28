package update

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Ctrl-C after the question does not stop an update half way.
func TestCtrlCDoesNotStopAnUpdate(t *testing.T) {
	h := newHost(t, "1.0.0")
	h.twoReleases()
	ctx, stop := context.WithCancel(t.Context())
	u := h.updater()
	u.Confirm = func(string) (bool, error) { stop(); return true, nil }
	u.Run = func(ctx context.Context, c Command) (string, error) {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return h.run(ctx, c)
	}
	if out, err := u.Update(ctx, Request{Channel: "stable"}); err != nil || out.Status != Updated {
		t.Errorf("%+v, %v", out, err)
	}
	h.wantVersion("1.1.0")
}

// What GitHub sends has a limit: the answer, a list and a package.
func TestWhatGitHubSendsHasALimit(t *testing.T) {
	big := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("[" + strings.Repeat(" ", maxAnswer) + "]"))
	}))
	defer big.Close()
	h := newHost(t, "1.0.0")
	u := h.updater()
	u.github.api, u.github.http = big.URL, big.Client()
	if _, err := u.github.recent(t.Context()); err == nil || !strings.Contains(err.Error(), "larger than 8 MB") {
		t.Errorf("a large answer: %v", err)
	}
	for size, fits := range map[int]bool{10: true, 11: false} {
		err := writeNew(filepath.Join(t.TempDir(), "file"), strings.NewReader(strings.Repeat("x", size)), 10)
		if (err == nil) != fits {
			t.Errorf("a file of %d bytes, with a limit of 10: %v", size, err)
		}
	}
	h.write("list", strings.Repeat("x", maxList+1))
	if _, err := readSmall(filepath.Join(h.dir, "list")); err == nil || !strings.Contains(err.Error(), "larger than 1 MB") {
		t.Errorf("a large list: %v", err)
	}
	h.releaseSigned("1.1.0", "", "", h.key, func(files map[string][]byte) { files[listFile] = make([]byte, maxList+1) })
	if _, err := h.updater().Update(t.Context(), Request{Channel: "stable"}); err == nil || !strings.Contains(err.Error(), "larger than 1 MB") {
		t.Errorf("a large list from GitHub: %v", err)
	}
}

// Old packages and backups go. The version that was replaced stays, also when it is the newer one or an old one.
func TestOldPackagesAndBackupsGo(t *testing.T) {
	h := newHost(t, "1.0.0")
	h.release("1.0.0", "", "")
	for minor := 1; minor <= keepBackups+2; minor++ {
		h.release(fmt.Sprintf("1.%d.0", minor), "", "")
		h.update(Request{})
	}
	on := func(pattern string) (names []string) {
		found, _ := filepath.Glob(filepath.Join(h.dir, "update", pattern))
		for _, path := range found {
			names = append(names, filepath.Base(path))
		}
		return names
	}
	if got := on("packages/*"); !slices.Equal(got, []string{"1.5.0", "1.6.0", "1.7.0"}) {
		t.Errorf("the packages %v are kept", got)
	}
	if got := on("backups/pre-update-*"); len(got) != keepBackups {
		t.Errorf("%d backups are kept", len(got))
	}
	v := version(t, "1.2.0")
	h.update(Request{Version: &v})
	if got := on("packages/*"); !slices.Equal(got, []string{"1.2.0", "1.7.0"}) {
		t.Errorf("after an older release the packages %v are kept", got)
	}
	h.write("update/packages/1.0.0/x", "")
	h.write("update/packages/1.1.0/x", "")
	must(t, h.updater().prunePackages(version(t, "1.3.0"), version(t, "1.0.0")))
	if got := on("packages/*"); !slices.Equal(got, []string{"1.0.0", "1.2.0"}) {
		t.Errorf("after an update from 1.0.0 the packages %v are kept", got)
	}
}

// The timer never goes past the hold, not even to a version that somebody named.
func TestTheHoldBindsTheTimer(t *testing.T) {
	hold := version(t, "1.1.5")
	target, current := version(t, "1.2.0"), version(t, "1.1.0")
	if status, why := (Request{Unattended: true, Hold: &hold}).skip(target, current, true, nil, nil); status != Skipped {
		t.Errorf("the timer: %q %s", status, why)
	}
	if status, why := (Request{Hold: &hold}).skip(target, current, true, nil, nil); status != "" {
		t.Errorf("a person: %q %s", status, why)
	}
}

// Nothing to install is not the same as nothing newer.
func TestCheckNamesWhatIsKeptBack(t *testing.T) {
	h := newHost(t, "1.1.0")
	h.release("1.0.0", "", "")
	h.release("1.1.0", "", "")
	h.release("1.2.0", "", "")
	h.release("1.3.0-rc.1", "", "")
	hold, low, old := version(t, "1.1.5"), version(t, "0.9.0"), version(t, "1.0.0")
	for _, c := range []struct {
		q     Request
		parts []string
	}{
		{Request{Channel: "stable", Hold: &hold}, []string{"newest release that the options allow is 1.1.0", "1.3.0-rc.1 is there, and update.hold_version 1.1.5 keeps"}},
		{Request{Channel: "stable", Hold: &low}, []string{"no release in the channel stable", "update.hold_version 0.9.0 keeps"}},
		{Request{Channel: "stable", Version: &old, IfNewer: true}, []string{"1.1.0 is installed, and 1.0.0 is not newer"}},
	} {
		out, err := h.updater().Check(t.Context(), c.q)
		must(t, err)
		if out.Status != UpToDate {
			t.Errorf("%+v", out)
		}
		h.wantIn(out.Message, c.parts...)
	}
	h.version = "1.2.0"
	out, err := h.updater().Check(t.Context(), Request{Channel: "stable"})
	must(t, err)
	h.wantIn(out.Message, "allow is 1.2.0", "1.3.0-rc.1 is there for a trial, and the channel stable leaves it out")
}

// A service that the package left on its old run is started anew: else the old program goes on. A closed socket opens.
func TestWhatThePackageLeavesIsRepaired(t *testing.T) {
	h := newHost(t, "1.0.0")
	u := h.updater()
	before, err := u.units(t.Context())
	must(t, err)
	state := State{Running: units}
	h.start("flo-api.service")
	h.state["flo-worker.service"] = unit{}
	was := maps.Clone(h.state)
	must(t, u.startAgain(t.Context(), state, before))
	if h.state[collector].run == was[collector].run {
		t.Error("flod is still the run of before")
	}
	if h.state["flo-api.service"].run != was["flo-api.service"].run {
		t.Error("flo-api runs anew already, and was started once more")
	}
	h.state[socket] = unit{}
	h.ran = nil
	must(t, u.startAgain(t.Context(), state, map[string]unit{}))
	stop, open, start := h.position("systemctl stop flod"), h.position("systemctl start flo-listen.socket"), h.position("systemctl start flod")
	if stop < 0 || !slices.IsSorted([]int{stop, open, start}) {
		t.Errorf("the socket opens only while flod is away:\n%s", strings.Join(h.ran, "\n"))
	}
}

// A file of the package that an admin has edited stays, and dpkg asks nobody.
func TestAnEditedFileOfThePackage(t *testing.T) {
	h := newHost(t, "1.0.0")
	h.twoReleases()
	h.edited = true
	if out := h.update(Request{}); out.Status != Updated {
		t.Fatalf("%+v", out)
	}
	// Also after a loss of power, and --reinstall puts the files back when the version is the right one already.
	h.release("1.2.0", "", "")
	h.half = true
	h.cutAtApt()
	if out := h.rollback(); out.Status != RolledBack || !strings.Contains(h.ran[h.lastPosition("apt-get")], " --reinstall ") {
		t.Errorf("%+v", out)
	}
	h.wantVersion("1.1.0")
}

func (h *host) cutAtApt() {
	h.t.Helper()
	h.half = false
	h.cut("apt-get", func() { h.update(Request{}) })
	h.half = true
}

// After a loss of power another program can have the lock of dpkg, which does not wait for it as apt does. flo waits, but not
// for ever, and then says why it did not go back.
func TestAWayBackWaitsForDpkg(t *testing.T) {
	for wait, want := range map[time.Duration]string{time.Minute: RolledBack, 0: Failed} {
		h := newHost(t, "1.0.0")
		h.twoReleases()
		h.cutAtApt()
		h.locked = 3
		u, said := h.updater(), []string{}
		u.lockWait, u.Say = wait, func(line string) { said = append(said, line) }
		out, err := u.Rollback(t.Context())
		must(t, err)
		if text := strings.Join(said, "\n"); out.Status != want || (want == Failed) != strings.Contains(text, "lock was locked by") || strings.Count(text, "Waiting for it") > 1 {
			t.Errorf("with %s to wait: %+v\n%s", wait, out, text)
		}
	}
}

// A damaged package on the disk is downloaded again. Without a network the message names both faults.
func TestADamagedPackageOnTheDisk(t *testing.T) {
	h := newHost(t, "1.0.0")
	h.twoReleases()
	h.update(Request{})
	h.release("1.2.0", "", "")
	const file = "update/packages/1.1.0/flo_1.1.0_amd64.deb"
	h.write(file, "damaged")
	if out := h.update(Request{Unattended: true}); out.Status != Updated || h.read(file) == "damaged" {
		t.Errorf("%+v", out)
	}
	h.write(file, "damaged")
	h.web.Close()
	if _, err := h.updater().Rollback(t.Context()); err == nil || !strings.Contains(err.Error(), "is damaged") || !strings.Contains(err.Error(), "cannot be reached") {
		t.Errorf("without a network: %v", err)
	}
}

func TestWhichFilesOfARelease(t *testing.T) {
	i := item{Tag: "v1.0.0"}
	i.Assets = append(i.Assets, struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	}{"flo.deb", "http://example.com/flo.deb"})
	if r, ok := i.release(); !ok || len(r.files) != 0 {
		t.Errorf("an address without TLS is taken: %v", r.files)
	}
	i.Draft = true
	if _, ok := i.release(); ok {
		t.Error("a draft is taken")
	}
}

func TestDifferences(t *testing.T) {
	h := &host{t: t, dir: t.TempDir()}
	for _, side := range []string{"now/", "older/"} {
		h.write(side+"same", "1")
		h.write(side+"deep/mode", "2")
		must(t, os.Symlink(side+"x", filepath.Join(h.dir, side, "link")))
	}
	must(t, os.Chmod(filepath.Join(h.dir, "now/deep/mode"), 0o600))
	got, err := differences(filepath.Join(h.dir, "now"), filepath.Join(h.dir, "older"))
	want := []string{"deep/mode becomes as it was", "link becomes as it was"}
	if err != nil || len(got) != len(want) || !strings.HasSuffix(got[0], want[0]) || !strings.HasSuffix(got[1], want[1]) {
		t.Errorf("got %q, %v", got, err)
	}
	if _, err := differences(filepath.Join(h.dir, "now"), filepath.Join(h.dir, "nothing")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a folder that is not there: %v", err)
	}
}
