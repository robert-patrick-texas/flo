// Package setup prepares a clean Ubuntu 26.04 for flo: both databases from the repositories of their makers, with
// their pins and nightly updates, the passwords and keys, and the sockets. Each step looks at what is there, so it may
// run again. It also checks and edits the files in /etc/flo.
//
// Host is how doctor, backup and the health check look at the server too.
package setup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// Share is what the package brings beside its programs.
const Share = "/opt/flo/share"

// Host is this server. A test has its own files and answers for the commands.
type Host struct {
	Root string // before each path. "" on a server
	Do   func(context.Context, *exec.Cmd) error
	Out  func(string) // what happens, for a person
}

// This is the server that flo runs on.
func This(out func(string)) *Host {
	return &Host{Out: out, Do: func(_ context.Context, c *exec.Cmd) error { return c.Run() }}
}

// longest is far more than any one command takes. A download of 350 MB is the slowest.
const longest = time.Hour

// Command starts a command with an environment of its own. With CLICKHOUSE_USER from the shell of a person, the package of
// ClickHouse would give its files to that user, and the server would not start.
func (h *Host) Command(ctx context.Context, input string, name string, args ...string) (string, error) {
	ctx, stop := context.WithTimeout(ctx, longest)
	defer stop()
	return h.start(ctx, name, args, func(c *exec.Cmd) { c.Stdin = strings.NewReader(input) })
}

func (h *Host) start(ctx context.Context, name string, args []string, set func(*exec.Cmd)) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "HOME=/", "LC_ALL=C.UTF-8", "DEBIAN_FRONTEND=noninteractive"}
	cmd.Dir = "/"
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	// runuser passes this signal on to the program that it started. A killed one would leave it, and Wait would go on.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
	set(cmd)
	err := h.Do(ctx, cmd)
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil // it ended well, and something that it started goes on and holds its output
	}
	if err != nil {
		return strings.TrimSpace(out.String()), fmt.Errorf("%s: %w%s", filepath.Base(name), err, lastLines(errOut.String()+out.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

// Run is Command without input.
func (h *Host) Run(ctx context.Context, name string, args ...string) (string, error) {
	return h.Command(ctx, "", name, args...)
}

// As runs a command as another user: PostgreSQL asks the kernel who connects.
func (h *Host) As(ctx context.Context, who, input string, args ...string) (string, error) {
	return h.Command(ctx, input, "runuser", append([]string{"-u", who, "--"}, args...)...)
}

// lastLines keeps what a person needs of the output of a command that failed.
func lastLines(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if lines[0] == "" {
		return ""
	}
	return ":\n  " + strings.Join(lines[max(0, len(lines)-8):], "\n  ")
}

func (h *Host) path(p string) string { return filepath.Join(h.Root, p) }

// Read gives a file, or "" when it is not there.
func (h *Host) Read(path string) (string, error) {
	data, err := os.ReadFile(h.path(path))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return string(data), err
}

// Exists says whether a path is there.
func (h *Host) Exists(path string) bool {
	_, err := os.Stat(h.path(path))
	return err == nil
}

// Glob lists the paths that fit a pattern.
func (h *Host) Glob(pattern string) []string {
	found, _ := filepath.Glob(h.path(pattern)) // the patterns are ours
	for i, f := range found {
		found[i] = strings.TrimPrefix(f, h.Root)
	}
	return found
}

// file is a file that flo writes. owner is user:group.
type file struct {
	path, text, owner string
	mode              fs.FileMode
}

// write puts a file in place when it differs, and says whether it did.
func (h *Host) write(f file) (bool, error) {
	old, err := h.Read(f.path)
	if err != nil {
		return false, err
	}
	if old == f.text && h.Exists(f.path) {
		return false, h.own(f)
	}
	if err := os.MkdirAll(filepath.Dir(h.path(f.path)), 0o755); err != nil {
		return false, err
	}
	if err := model.WriteFile(h.path(f.path), []byte(f.text), 0o600); err != nil { // open to nobody until it has its owner
		return false, err
	}
	h.Out("wrote " + f.path)
	return true, h.own(f)
}

// place writes a file, or removes the one that flo wrote before.
func (h *Host) place(f file, wanted bool) (changed bool, err error) {
	if wanted {
		return h.write(f)
	}
	err = os.Remove(h.path(f.path))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err == nil {
		h.Out("removed " + f.path)
	}
	return err == nil, err
}

func (h *Host) own(f file) error {
	if h.Root == "" {
		uid, gid, err := owner(f.owner)
		if err != nil {
			return err
		}
		if err := os.Chown(f.path, uid, gid); err != nil {
			return err
		}
	}
	return os.Chmod(h.path(f.path), f.mode)
}

func owner(text string) (uid, gid int, err error) {
	name, group, _ := strings.Cut(text, ":")
	u, err := user.Lookup(name)
	if err != nil {
		return 0, 0, err
	}
	g, err := user.LookupGroup(group)
	if err != nil {
		return 0, 0, err
	}
	uid, err1 := strconv.Atoi(u.Uid)
	gid, err2 := strconv.Atoi(g.Gid)
	return uid, gid, errors.Join(err1, err2)
}

// Package gives the version of a package that is installed, or "".
func (h *Host) Package(ctx context.Context, name string) string {
	out, err := h.Run(ctx, "dpkg-query", "-W", "-f=${db:Status-Status} ${Version}", name)
	version, installed := strings.CutPrefix(out, "installed ")
	if err != nil || !installed {
		return ""
	}
	return version
}

// Active says whether systemd runs a unit.
func (h *Host) Active(ctx context.Context, unit string) bool {
	return h.State(ctx, unit) == "active"
}

// State is what systemd says of a unit: active, inactive, activating, failed.
func (h *Host) State(ctx context.Context, unit string) string {
	out, _ := h.Run(ctx, "systemctl", "is-active", unit) // for all but active it ends with an error too
	return out
}

// Runs also counts a unit that fails and that systemd tries again: it runs as soon as its cause is gone.
func (h *Host) Runs(ctx context.Context, unit string) bool {
	return slices.Contains([]string{"active", "activating", "reloading"}, h.State(ctx, unit))
}

// Mode gives the rights of a file.
func (h *Host) Mode(path string) (fs.FileMode, error) {
	info, err := os.Stat(h.path(path))
	if err != nil {
		return 0, err
	}
	return info.Mode(), nil
}

// Time says when a file was changed last.
func (h *Host) Time(path string) (time.Time, error) {
	info, err := os.Stat(h.path(path))
	if err != nil {
		return time.Time{}, err
	}
	return info.ModTime(), nil
}
