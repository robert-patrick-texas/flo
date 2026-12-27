package setup

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/config"
)

// ToFile runs a command and keeps what it writes in a new file that only root opens.
func (h *Host) ToFile(ctx context.Context, path, name string, args ...string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := h.pipe(ctx, nil, f, name, args...); err != nil {
		return err
	}
	return f.Sync()
}

// FromFile runs a command that reads a file.
func (h *Host) FromFile(ctx context.Context, path, name string, args ...string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return h.pipe(ctx, f, nil, name, args...)
}

// pipe is for what is too large for the memory.
func (h *Host) pipe(ctx context.Context, in io.Reader, out io.Writer, name string, args ...string) error {
	ctx, stop := context.WithTimeout(ctx, longest)
	defer stop()
	_, err := h.start(ctx, name, args, func(c *exec.Cmd) {
		if in != nil {
			c.Stdin = in
		}
		if out != nil {
			c.Stdout = out
		}
	})
	return err
}

// PutBack writes the files of a backup to their places, each with the owner that setup gives it. names are those of the
// backup. The published settings and the last good ones of the collector go back only where there are none: those that are
// there are newer, and flod runs on them.
func (h *Host) PutBack(from, dir string, c *config.Config, names map[string]string) error {
	owners := map[string]string{
		c.Text("clickhouse.password_file"):      "root:flo-collector",
		c.Text("clickhouse.read_password_file"): "root:flo-api",
		c.Text("worker.secret_key_file"):        "root:flo-worker",
	}
	places := map[string]struct{ dir, owner string }{
		"config":    {dir, "root:flo"},
		"published": {c.Text("settings.directory"), "flo-worker:flo"},
		"collector": {c.Text("collector.directory"), "flo-collector:flo-collector"},
	}
	for name := range names {
		part, rest, inside := strings.Cut(name, "/")
		place, ok := places[part]
		if !inside || !ok {
			continue // the database
		}
		to := filepath.Join(place.dir, rest)
		if part != "config" && h.Exists(to) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(from, name))
		if err != nil {
			return err
		}
		owner := place.owner
		if o, special := owners[to]; special {
			owner = o
		}
		if _, err := h.write(file{to, string(data), owner, 0o640}); err != nil {
			return err
		}
	}
	return nil
}

// Newer says whether version a is later than b. A preview such as 1.2.0-rc.1 comes before 1.2.0.
func Newer(a, b string) bool {
	x, y := versionKey(a), versionKey(b)
	for i := range x {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	return false
}

// versionKey gives the numbers of a version, and last the number of its preview, or a large one for a release.
func versionKey(v string) (key [4]int) {
	key[3] = 1 << 30
	core, preview, isPreview := strings.Cut(v, "-rc.")
	for i, part := range strings.SplitN(core, ".", 3) {
		key[i], _ = strconv.Atoi(part) // the versions are ours
	}
	if isPreview {
		key[3], _ = strconv.Atoi(preview)
	}
	return key
}
