package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/setup"
)

// place is a made-up server, whose PostgreSQL says "the dump".
type place struct {
	*setup.Host
	t    *testing.T
	dir  string // etc, published, collector and backups are in it
	said []string
	on   func(command string) // before each answer
}

func newPlace(t *testing.T) *place {
	t.Helper()
	p := &place{t: t, dir: t.TempDir(), on: func(string) {}}
	p.Host = &setup.Host{Out: func(s string) { p.said = append(p.said, s) }, Do: func(_ context.Context, cmd *exec.Cmd) error {
		p.on(strings.Join(cmd.Args, " "))
		answer := "the dump"
		if cmd.Args[0] == "pg_lsclusters" {
			answer = "19 main 5432 online"
		}
		_, err := io.WriteString(cmd.Stdout, answer)
		return err
	}}
	p.put("etc/config.toml", "[settings]\ndirectory = \""+p.dir+"/published\"\n[collector]\ndirectory = \""+p.dir+"/collector\"\n[worker]\nsecret_key_file = \""+p.dir+"/etc/worker.key\"\npublic_key_file = \""+p.dir+"/etc/worker.pub\"\n")
	p.put("etc/conf.d/50-site.toml", "")
	p.put("etc/worker.key", "the key")
	p.put("etc/worker.pub", "the public key")
	p.put("published/settings.json", `{"format": 1, "version": 7}`)
	p.put("published/.settings.json.new", "half of it")
	p.put("published/as-data-0a1b.csv", "prefix,as\n")
	p.put("collector/settings.json", `{"format": 1, "version": 7}`)
	p.put("collector/templates.bin", "what the routers said")
	return p
}

func (p *place) put(name, text string) {
	p.t.Helper()
	to := filepath.Join(p.dir, name)
	if err := errors.Join(os.MkdirAll(filepath.Dir(to), 0o700), os.WriteFile(to, []byte(text), 0o600)); err != nil {
		p.t.Fatal(err)
	}
}

func (p *place) save() (string, error) {
	p.t.Helper()
	etc := filepath.Join(p.dir, "etc")
	c, err := config.Load(etc)
	if err != nil {
		p.t.Fatal(err)
	}
	into := filepath.Join(p.dir, "backups")
	if err := os.MkdirAll(into, 0o700); err != nil {
		p.t.Fatal(err)
	}
	return Create(p.t.Context(), p.Host, etc, c, into, Asked)
}

// A share that is not mounted is a folder that is not there. A backup on the disk of the server would look well each night.
func TestAFolderThatIsNotThere(t *testing.T) {
	into := filepath.Join(t.TempDir(), "share", "flo")
	if _, err := Create(t.Context(), nil, "", nil, into, Asked); err == nil || !strings.Contains(err.Error(), "Mount its share") {
		t.Errorf("%v", err)
	}
	if _, err := os.Stat(filepath.Dir(into)); err == nil {
		t.Error("it made the folder")
	}
}

// names gives what a backup holds, after Open has checked all of it.
func names(t *testing.T, path string) []string {
	t.Helper()
	m, err := Open(path, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return slices.Sorted(maps.Keys(m.Files))
}

func saved(t *testing.T) (path string) {
	t.Helper()
	p := newPlace(t)
	path, err := p.save()
	if err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(filepath.Join(p.dir, "backups")); len(left) != 1 {
		t.Errorf("%d files are in the folder, and one is the backup", len(left))
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the backup has the mode %v (%v): it holds passwords", info.Mode(), err)
	}
	return path
}

// flo-worker publishes at any time, also between the checksum of a file and its way into the backup.
func TestSettingsArePublishedMeanwhile(t *testing.T) {
	p := newPlace(t)
	file := filepath.Join(p.dir, "published/settings.json")
	stop, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		for i := 8; ; i++ {
			select {
			case <-stop:
				return
			default:
				_ = model.WriteFile(file, fmt.Appendf(nil, `{"format": 1, "version": %d, "x": %q}`, i, strings.Repeat("x", i%100)), 0o600)
			}
		}
	}()
	for range 20 {
		path, err := p.save()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Open(path, t.TempDir()); err != nil {
			t.Fatalf("a backup was saved, and cannot be opened: %v", err)
		}
	}
	close(stop)
	<-ended
}

func TestABackupIsNeverReplaced(t *testing.T) {
	p := newPlace(t)
	var wait sync.WaitGroup
	paths := make([]string, 8)
	for i := range paths {
		wait.Go(func() {
			var err error
			if paths[i], err = p.save(); err != nil {
				t.Error(err)
			}
		})
	}
	wait.Wait()
	for range 2 { // in the same second as one that is ready
		path, err := p.save()
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	if slices.Sort(paths); len(slices.Compact(slices.Clone(paths))) != 10 {
		t.Errorf("10 backups in a second are %q", paths)
	}
	host, err := os.Hostname()
	if err != nil || !strings.HasPrefix(filepath.Base(paths[7]), "flo-"+host+"-") {
		t.Errorf("the name %q does not say which server made it (%v)", paths[7], err)
	}
}

func TestLinksAndFilesElsewhere(t *testing.T) {
	p := newPlace(t)
	link := func(to, name string) {
		t.Helper()
		if err := os.Symlink(filepath.Join(p.dir, to), filepath.Join(p.dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	p.put("elsewhere/site.toml", "[retention]\nflow_days = 30\n[worker]\nsecret_key_file = \""+p.dir+"/elsewhere/worker.key\"\n[network]\nca_file = \""+p.dir+"/elsewhere/ca.pem\"\n")
	p.put("elsewhere/worker.key", "a key")
	p.put("elsewhere/ca.pem", "a certificate")
	link("elsewhere/site.toml", "etc/conf.d/60-link.toml")
	path, err := p.save()
	if err != nil {
		t.Fatal(err)
	}
	if got := names(t, path); !slices.Contains(got, "config/conf.d/60-link.toml") || !slices.Contains(got, "keys/worker.secret_key_file") {
		t.Errorf("the backup has only %q", got)
	}
	if said := strings.Join(p.said, "\n"); !strings.Contains(said, "network.ca_file") || strings.Contains(said, "worker") {
		t.Errorf("it says %q", said)
	}
	link("elsewhere", "etc/more")
	if _, err := p.save(); err == nil || !strings.Contains(err.Error(), "etc/more") {
		t.Errorf("a link to a folder gives %v", err)
	}
	if err := os.Remove(filepath.Join(p.dir, "etc/more")); err != nil {
		t.Fatal(err)
	}
	link("nowhere", "etc/gone.key")
	if _, err := p.save(); err == nil || !strings.Contains(err.Error(), "etc/gone.key") {
		t.Errorf("a link to nothing gives %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(p.dir, "backups/.making-*")); len(left) > 0 {
		t.Errorf("a failed backup leaves %q", left)
	}
}

func TestTheNamesInABackup(t *testing.T) {
	for name, right := range map[string]bool{
		"settings.dump": true, "config/config.toml": true, "config/conf.d/50-site.toml": true, "published/settings.json": true, "published/as-data-0a1b.csv": true,
		"collector/as-data.csv": true, "keys/worker.secret_key_file": true, "config/../cron.d/evil": false, "config//x": false, "config/": false, "./config/x": false,
		"/etc/x": false, "../x": false, "published/evil.sh": false, "collector/../x": false, "keys/log.level": false, "other/x": false, "x": false, "": false,
	} {
		if rightName(name) != right {
			t.Errorf("%q is %v", name, !right)
		}
	}
}

func TestABackupComesBackWhole(t *testing.T) {
	into := t.TempDir()
	m, err := Open(saved(t), into)
	if err != nil {
		t.Fatal(err)
	}
	got := slices.Sorted(maps.Keys(m.Files))
	if want := []string{"collector/settings.json", "config/conf.d/50-site.toml", "config/config.toml", "config/worker.key", "config/worker.pub", "published/as-data-0a1b.csv", "published/settings.json", "settings.dump"}; !slices.Equal(got, want) || m.Settings != 7 {
		t.Errorf("version %d of the settings with %q, want %q", m.Settings, got, want)
	}
	for name, want := range map[string]string{"settings.dump": "the dump", "config/worker.key": "the key"} {
		if got, err := os.ReadFile(filepath.Join(into, name)); err != nil || string(got) != want {
			t.Errorf("%s is %q (%v)", name, got, err)
		}
	}
}

// entry is a file in a backup that somebody else made.
type entry struct{ name, text string }

func rewrite(t *testing.T, path string, change func(*Manifest, []entry) []entry) string {
	t.Helper()
	in, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	zip, err := gzip.NewReader(in)
	if err != nil {
		t.Fatal(err)
	}
	var entries []entry
	for r := tar.NewReader(zip); ; {
		head, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		text, err2 := io.ReadAll(r)
		if err := errors.Join(err, err2); err != nil {
			t.Fatal(err)
		}
		entries = append(entries, entry{head.Name, string(text)})
	}
	var m Manifest
	if err := json.Unmarshal([]byte(entries[0].text), &m); err != nil {
		t.Fatal(err)
	}
	entries = change(&m, entries[1:])
	head, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(t.TempDir(), "other.tar.gz")
	out, err := os.Create(to)
	if err != nil {
		t.Fatal(err)
	}
	z := gzip.NewWriter(out)
	w := tar.NewWriter(z)
	for _, e := range append([]entry{{manifestName, string(head)}}, entries...) {
		if err := w.WriteHeader(&tar.Header{Name: e.name, Mode: 0o600, Size: int64(len(e.text))}); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, e.text); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(w.Close(), z.Close(), out.Close()); err != nil {
		t.Fatal(err)
	}
	return to
}

func TestAFileThatIsNoBackup(t *testing.T) {
	good := saved(t)
	same := func(_ *Manifest, e []entry) []entry { return e }
	if _, err := Open(rewrite(t, good, same), t.TempDir()); err != nil {
		t.Fatalf("the same content is refused: %v", err)
	}
	for name, c := range map[string]struct {
		change func(*Manifest, []entry) []entry
		says   string
	}{
		"changed":      {func(_ *Manifest, e []entry) []entry { e[0].text += "x"; return e }, "checksum"},
		"one missing":  {func(_ *Manifest, e []entry) []entry { return e[1:] }, "cut short"},
		"one too many": {func(_ *Manifest, e []entry) []entry { return append(e, entry{"config/more.toml", ""}) }, "does not name"},
		"twice":        {func(_ *Manifest, e []entry) []entry { return append(e, e[0]) }, "does not name"},
		"another flo":  {func(m *Manifest, e []entry) []entry { m.Version = "98.0.0"; return e }, "Update first"},
		"another form": {func(m *Manifest, e []entry) []entry { m.Format = 2; return e }, "format 2"},
		"out of folder": {func(m *Manifest, e []entry) []entry {
			m.Files["../x"] = m.Files[e[0].name]
			e[0].name = "../x"
			return e
		}, "../x"},
		"out of folder later": {func(m *Manifest, e []entry) []entry {
			m.Files["config/../cron.d/x"] = m.Files[e[0].name]
			return append(e, entry{"config/../cron.d/x", e[0].text})
		}, "do not trust"},
	} {
		into := t.TempDir()
		_, err := Open(rewrite(t, good, c.change), into)
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, want %q", name, err, c.says)
		}
		if _, err := os.Stat(filepath.Join(into, "../x")); err == nil {
			t.Errorf("%s: a file outside the folder was written", name)
		}
	}
	data, err := os.ReadFile(good)
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string][]byte{"half": data[:len(data)/2], "empty": nil, "text": []byte("no backup")} {
		path := filepath.Join(t.TempDir(), "x")
		if err := os.WriteFile(path, text, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(path, t.TempDir()); err == nil {
			t.Errorf("%s: taken as a backup", name)
		}
	}
}

// A run that is killed leaves the dump and the keys. The folder can be a share: another server may be at work there.
func TestABackupRemovesWhatAKilledRunLeft(t *testing.T) {
	p := newPlace(t)
	const at = "-20260101T000000Z"
	old := time.Now().Add(-25 * time.Hour)
	for name, stays := range map[string]bool{".making-flo-" + server() + at: false, ".making-before-restore-" + server() + at: false, ".restore-123": false,
		".making-flo-another-" + server() + at: true, ".making-flo-another.example.com" + at: true, "flo-" + server() + at + ending: true, ".making-flo-" + server() + "-20260101T000001Z": true, ".restore-124": true} {
		p.put("backups/"+name+"/worker.key", "the key")
		folder := filepath.Join(p.dir, "backups", name)
		if !strings.HasSuffix(name, "1Z") && name != ".restore-124" { // these two are at work
			if err := os.Chtimes(folder, old, old); err != nil {
				t.Fatal(err)
			}
		}
		defer func() {
			if _, err := os.Stat(folder); (err == nil) != stays {
				t.Errorf("%s stays: %v, want %v", name, err == nil, stays)
			}
		}()
	}
	if _, err := p.save(); err != nil || len(p.said) > 0 {
		t.Errorf("%v, and it says %q", err, p.said)
	}
}

func TestPruneKeepsTheNewest(t *testing.T) {
	dir := t.TempDir()
	mine := Asked + "-" + server() + "-"
	for _, name := range []string{mine + "20260101T000000Z", mine + "20260103T000000Z", mine + "20260102T000000Z", BeforeRestore + "-" + server() + "-20250101T000000Z",
		"flo-another.example.com-20250101T000000Z", mine + "2-20250101T000000Z", "flo-notes"} {
		if err := os.WriteFile(filepath.Join(dir, name+ending), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	removed, err := Prune(filepath.Join(dir, mine+"20260103T000000Z"+ending), Asked, 2)
	if err != nil || len(removed) != 1 || filepath.Base(removed[0]) != mine+"20260101T000000Z"+ending {
		t.Errorf("removed %q, %v", removed, err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 6 {
		t.Errorf("%d files stay, want 6", len(left))
	}
	// The clock was ahead when the other two were made: the one of now stays all the same.
	now := filepath.Join(dir, mine+"20251227T030000Z"+ending)
	if err := os.WriteFile(now, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if removed, err = Prune(now, Asked, 1); err != nil || len(removed) != 2 || slices.Contains(removed, now) {
		t.Errorf("removed %q, %v, and %s was made now", removed, err, now)
	}
}

// A service writes the folder of the published settings, and root reads it. A link there must not bring a file of root into a backup:
// flo restore would give it to the group of the service.
func TestALinkOfAServiceLeadsNowhere(t *testing.T) {
	for _, folder := range []string{"published", "collector"} {
		p := newPlace(t)
		p.put("root-only/shadow", "made-up text of root")
		if err := os.Symlink(filepath.Join(p.dir, "root-only/shadow"), filepath.Join(p.dir, folder, "as-data-link.csv")); err != nil {
			t.Fatal(err)
		}
		if path, err := p.save(); err == nil || !strings.Contains(err.Error(), folder+"/as-data-link.csv cannot be saved") {
			t.Errorf("%s: a backup took in what a link leads to: %q, %v", folder, path, err)
		}
	}
}
