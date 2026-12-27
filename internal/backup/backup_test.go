package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/setup"
)

// saved makes a backup of a made-up server, whose PostgreSQL says "the dump".
func saved(t *testing.T) (path string) {
	t.Helper()
	dir := t.TempDir()
	put := func(name, text string) {
		to := filepath.Join(dir, name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(to), 0o700), os.WriteFile(to, []byte(text), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	put("etc/config.toml", "[settings]\ndirectory = \""+dir+"/published\"\n[collector]\ndirectory = \""+dir+"/collector\"\n")
	put("etc/conf.d/50-site.toml", "")
	put("etc/worker.key", "the key")
	put("published/settings.json", `{"format": 1, "version": 7}`)
	put("published/.settings.json.new", "half of it")
	put("collector/settings.json", `{"format": 1, "version": 7}`)
	put("collector/templates.bin", "what the routers said")
	c, err := config.Load(filepath.Join(dir, "etc"))
	if err != nil {
		t.Fatal(err)
	}
	h := &setup.Host{Out: func(string) {}, Do: func(_ context.Context, cmd *exec.Cmd) error {
		answer := "the dump"
		if cmd.Args[0] == "pg_lsclusters" {
			answer = "19 main 5432 online"
		}
		_, err := io.WriteString(cmd.Stdout, answer)
		return err
	}}
	into := filepath.Join(dir, "backups")
	path, err = Create(t.Context(), h, filepath.Join(dir, "etc"), c, into, "flo")
	if err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(into); len(left) != 1 {
		t.Errorf("%d files are in the folder, and one is the backup", len(left))
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the backup has the mode %v (%v): it holds passwords", info.Mode(), err)
	}
	return path
}

func TestABackupComesBackWhole(t *testing.T) {
	into := t.TempDir()
	m, err := Open(saved(t), into)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for name := range m.Files {
		names = append(names, name)
	}
	slices.Sort(names)
	if want := []string{"collector/settings.json", "config/conf.d/50-site.toml", "config/config.toml", "config/worker.key", "published/settings.json", "settings.dump"}; !slices.Equal(names, want) || m.Settings != 7 {
		t.Errorf("version %d of the settings with %q, want %q", m.Settings, names, want)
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

func TestPruneKeepsTheNewest(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"flo-20260101T000000Z.tar.gz", "flo-20260103T000000Z.tar.gz", "flo-20260102T000000Z.tar.gz", "before-restore-20250101T000000Z.tar.gz", "flo-notes.tar.gz"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	removed, err := Prune(dir, "flo", 2)
	if err != nil || len(removed) != 1 || filepath.Base(removed[0]) != "flo-20260101T000000Z.tar.gz" {
		t.Errorf("removed %q, %v", removed, err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 4 {
		t.Errorf("%d files stay, want 4", len(left))
	}
}
