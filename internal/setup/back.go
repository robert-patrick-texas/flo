package setup

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/secret"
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

// The parts of a backup, by the first word of a name in it.
const (
	ConfigPart    = "config"    // the folder of config.toml
	PublishedPart = "published" // settings.directory
	KeptPart      = "collector" // collector.directory
	KeysPart      = "keys"      // a key that an option names outside the folder of config.toml. Its name is the option
)

// KeyOptions name the pair of keys. Without it every stored secret must be typed again. A password of the flow database is not
// here: flo restore makes a new one where there is none.
var KeyOptions = []string{"worker.secret_key_file", "worker.public_key_file"}

// keyOf checks that a file holds the key of an option.
func keyOf(option, path string) (err error) {
	if option == "worker.secret_key_file" {
		_, err = secret.NewOpener(path)
	} else {
		_, err = secret.NewSealer(path)
	}
	return err
}

// Fit brings the settings of a backup, in the folder from, to this server before anything changes, and gives their options.
// PostgreSQL may have another port here. What cannot work here is refused.
func (h *Host) Fit(ctx context.Context, from string, names map[string]string) (*config.Config, error) {
	dir := filepath.Join(from, ConfigPart)
	c, err := config.Load(dir)
	if err != nil {
		return nil, fmt.Errorf("this release refuses the settings in the backup: %w", err)
	}
	at, err := local(c)
	if err != nil {
		return nil, err
	}
	if now, err := h.Read(clickhouseFile); err != nil || !strings.Contains(now, tcpPort(at.Port())) && taken(at) {
		return nil, fmt.Errorf("the backup has clickhouse.address = %q, and another program listens there: ss -ltnp shows it (%v)", at, err)
	}
	for name := range names {
		option, isKey := strings.CutPrefix(name, KeysPart+"/")
		if !isKey {
			continue
		}
		if !slices.Contains(KeyOptions, option) {
			return nil, fmt.Errorf("the backup holds a key for %q, which is no option for one", option)
		}
		if err := keyOf(option, filepath.Join(from, name)); err != nil {
			return nil, fmt.Errorf("the backup holds a file for %s that is no key: %w", option, err)
		}
		// The option can name any place on this server. So a key takes the place of a key only.
		if to := c.Text(option); h.Exists(to) && keyOf(option, h.path(to)) != nil {
			return nil, fmt.Errorf("%s (%s) is there already, and is no key of flo. Move it away first", to, option)
		}
	}
	return h.fitPort(ctx, dir, c)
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
		ConfigPart:    {dir, "root:flo"},
		PublishedPart: {c.Text("settings.directory"), "flo-worker:flo"},
		KeptPart:      {c.Text("collector.directory"), "flo-collector:flo-collector"},
	}
	for name := range names {
		part, rest, _ := strings.Cut(name, "/")
		place, ok := places[part]
		to := filepath.Join(place.dir, rest)
		if part == KeysPart {
			to, place.owner = c.Text(rest), "root:flo"
		} else if !ok || part != ConfigPart && h.Exists(to) {
			continue // the database, or newer settings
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
	return h.setAside(dir, names)
}

// setAside takes the settings files that came after the backup out of force. They would win over those of the backup.
func (h *Host) setAside(dir string, names map[string]string) error {
	for _, path := range append(h.Glob(dir+"/conf.d/*.toml"), dir+"/config.toml") {
		if _, kept := names[ConfigPart+strings.TrimPrefix(path, dir)]; kept || !h.Exists(path) {
			continue
		}
		if err := os.Rename(h.path(path), h.path(path+".old")); err != nil {
			return err
		}
		h.Out(path + " is not in the backup, so it is no more in force. It is " + path + ".old now")
	}
	return nil
}

var release = regexp.MustCompile(`^v?([0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?)$`)

// Release reads the version of a release as a person types it: 1.2.0, 1.2.0-rc.1, or with the v of the tags on GitHub.
func Release(text string) (version string, ok bool) {
	m := release.FindStringSubmatch(text)
	if m == nil {
		return "", false
	}
	return m[1], true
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
