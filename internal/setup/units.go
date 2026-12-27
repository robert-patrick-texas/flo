package setup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/config"
)

const (
	socketUnit = "flo-listen.socket"
	dropIn     = "/etc/systemd/system/" + socketUnit + ".d/flo.conf"
)

func socketFile(c *config.Config) file {
	var b strings.Builder
	b.WriteString("# Written by flo from collector.listen and collector.receive_buffer. Change it with flo config edit.\n[Socket]\nListenDatagram=\n")
	for _, a := range c.List("collector.listen") {
		fmt.Fprintf(&b, "ListenDatagram=%s\n", a)
	}
	fmt.Fprintf(&b, "ReceiveBuffer=%d\n", c.Size("collector.receive_buffer"))
	return file{dropIn, b.String(), "root:root", 0o644}
}

// SocketsDiffer says whether the options name other addresses or another buffer than the sockets that systemd holds. The file
// for systemd is written only when they open again, so it says what is open. Written before that, the next "daemon-reload" of
// any package would make systemd close its sockets.
func (h *Host) SocketsDiffer(c *config.Config) (bool, error) {
	have, err := h.Read(dropIn)
	return have != socketFile(c).text, err
}

// On says that flo is turned on, which is the last step of flo setup. Before that, nothing of flo runs.
func (h *Host) On(ctx context.Context) bool {
	_, err := h.Run(ctx, "systemctl", "is-enabled", "-q", "flo.target")
	return err == nil
}

// OpenSockets brings the sockets of flows to the options. Flows that arrive in the second between are lost, so it does nothing
// when they are right. When the new ones do not open, the old ones come back.
func (h *Host) OpenSockets(ctx context.Context, c *config.Config) (changed bool, err error) {
	old, err := h.Read(dropIn)
	f := socketFile(c)
	if err != nil || old == f.text {
		return false, err
	}
	state := h.State(ctx, socketUnit)
	if err := h.socketUnit(ctx, f, true); err != nil {
		return false, err
	}
	if state != "active" && state != "failed" { // the next start opens them
		return true, nil
	}
	opened, err := h.restartSockets(ctx)
	if opened || err == nil {
		return true, err
	}
	err = fmt.Errorf("flo cannot receive flows on %s: another program may have the port. sudo ss -lunp shows it: %w", strings.Join(c.List("collector.listen"), " and "), err)
	back := h.socketUnit(ctx, file{dropIn, old, "root:root", 0o644}, old != "")
	if back == nil {
		_, back = h.restartSockets(ctx)
	}
	if back != nil {
		return false, errors.Join(err, fmt.Errorf("NO FLOW IS RECEIVED, because the sockets of before do not open either: %w", back))
	}
	return false, fmt.Errorf("%w\nThe addresses of before are open again, and flows arrive there. Correct collector.listen with flo config edit", err)
}

func (h *Host) socketUnit(ctx context.Context, f file, wanted bool) error {
	if _, err := h.place(f, wanted); err != nil {
		return err
	}
	_, err := h.Run(ctx, "systemctl", "daemon-reload")
	return err
}

// restartSockets says whether the sockets are open, also when flod then does not start. flod must stop first: systemd refuses
// to open a socket whose service runs.
func (h *Host) restartSockets(ctx context.Context) (opened bool, err error) {
	if _, err := h.Run(ctx, "systemctl", "stop", socketUnit, "flod.service"); err != nil {
		return false, err
	}
	if _, err := h.Run(ctx, "systemctl", "start", socketUnit); err != nil {
		return false, err
	}
	if _, err := h.Run(ctx, "systemctl", "start", "flod.service"); err != nil {
		return true, fmt.Errorf("flod does not start: journalctl -u flod says why: %w", err)
	}
	return true, nil
}

// folders are the options that name a folder, with the services that write there and its rights when flo makes it.
var folders = []struct {
	option   string
	services []string
	owner    string
	mode     fs.FileMode
}{
	{"collector.directory", []string{"flod"}, "flo-collector:flo-collector", 0o750},
	{"spool.directory", []string{"flod"}, "flo-collector:flo-collector", 0o750},
	{"capture.directory", []string{"flod"}, "flo-collector:flo-collector", 0o750},
	{"settings.directory", []string{"flo-api", "flo-worker"}, "root:flo", fs.ModeSetgid | 0o770},
	{"query.export_directory", []string{"flo-api", "flo-worker"}, "flo-worker:flo-api", fs.ModeSetgid | 0o770},
}

// users says as whom each service runs.
var users = map[string]string{"flod": "flo-collector", "flo-api": "flo-api", "flo-worker": "flo-worker"}

// Folders lets each service write in the folders of the options: its unit names only those that flo has as shipped. A folder
// that is not there is made. One that is there keeps its owner, and is refused when the service cannot write in it.
func (h *Host) Folders(ctx context.Context, c *config.Config) error {
	paths := map[string][]string{}
	for _, f := range folders {
		dir := c.Text(f.option)
		if c.From(f.option) == "default" {
			continue
		}
		if !h.Exists(dir) {
			if err := os.MkdirAll(h.path(dir), 0o755); err != nil {
				return err
			}
			if err := h.own(file{path: dir, owner: f.owner, mode: f.mode}); err != nil {
				return err
			}
			h.Out("made the folder " + dir)
		}
		for _, service := range f.services {
			if _, err := h.As(ctx, users[service], "", "bash", "-c", `[ -d "$1" ] && [ -w "$1" ] && [ -x "$1" ]`, "-", dir); err != nil {
				return fmt.Errorf("%s cannot write in %s (%s). Give it the folder: sudo chown %s %s", users[service], dir, f.option, f.owner, dir)
			}
			paths[service] = append(paths[service], dir)
		}
	}
	changed := false
	for service := range users {
		did, err := h.place(folderFile(service, paths[service]), len(paths[service]) > 0)
		if err != nil {
			return err
		}
		changed = changed || did
	}
	if !changed {
		return nil
	}
	_, err := h.Run(ctx, "systemctl", "daemon-reload")
	return err
}

func folderFile(service string, paths []string) file {
	var mounts, writes strings.Builder
	for _, p := range paths {
		p = strings.ReplaceAll(p, "%", "%%")
		fmt.Fprintf(&mounts, "WantsMountsFor=%q\n", p)
		fmt.Fprintf(&writes, "ReadWritePaths=%q\n", "-"+p)
	}
	return file{"/etc/systemd/system/" + service + ".service.d/flo.conf",
		"# Written by flo from the options that name a folder. Change them with flo config edit.\n[Unit]\n" + mounts.String() + "[Service]\n" + writes.String(), "root:root", 0o644}
}

// Readable says whether the services can read each settings file. Root can read them all, so nothing else would notice.
func (h *Host) Readable(ctx context.Context, dir string) error {
	files := slices.DeleteFunc(append(h.Glob(dir+"/conf.d/*.toml"), dir+"/config.toml"), func(p string) bool { return !h.Exists(p) })
	if len(files) == 0 {
		return nil
	}
	for _, service := range []string{"flod", "flo-api", "flo-worker"} {
		out, err := h.As(ctx, users[service], "", append([]string{"bash", "-c", `for f; do { : <"$f"; } 2>/dev/null || echo "$f"; done`, "-"}, files...)...)
		if err != nil {
			return err
		}
		if closed := strings.ReplaceAll(out, "\n", " "); closed != "" {
			return fmt.Errorf("%s cannot read %s, so it would not start again. Give it to the group flo: sudo chgrp flo %[2]s, and sudo chmod 640 %[2]s", service, closed)
		}
	}
	return nil
}

// waitingFile holds the options that a person saved without a restart. A restart of the server empties /run, and starts each
// service with all options.
const waitingFile = "/run/flo-config-waiting"

// Waiting are the options that were saved earlier, and that a service still does not have.
func (h *Host) Waiting(ctx context.Context) ([]string, error) {
	text, err := h.Read(waitingFile)
	if err != nil || text == "" {
		return nil, err
	}
	saved, err := h.Time(waitingFile)
	if err != nil {
		return nil, err
	}
	for _, unit := range Services {
		out, err := h.Run(ctx, "systemctl", "show", "-p", "ActiveEnterTimestamp", "--timestamp=unix", "--value", unit)
		if err != nil {
			return nil, err
		}
		started, err := strconv.ParseInt(strings.TrimPrefix(out, "@"), 10, 64)
		if err == nil && started > 0 && time.Unix(started, 0).Before(saved) { // not a number: it does not run
			return strings.Split(strings.TrimSpace(text), "\n"), nil
		}
	}
	return nil, nil
}

// SetWaiting keeps them, or forgets them all.
func (h *Host) SetWaiting(options []string) error {
	if err := os.Remove(h.path(waitingFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if len(options) == 0 {
		return nil
	}
	if err := os.MkdirAll(h.path("/run"), 0o755); err != nil {
		return err
	}
	return os.WriteFile(h.path(waitingFile), []byte(strings.Join(options, "\n")+"\n"), 0o644)
}
