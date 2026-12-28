package update

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// host is a made-up server: its packages, its services and its settings database. The folders, the web server with the
// releases and the signatures are real.
type host struct {
	t       *testing.T
	dir     string
	version string          // of the installed package
	state   map[string]unit // of the services
	starts  int
	data    string   // what is in the settings database
	changed []string // what the audit says since the backup
	ran     []string
	asked   []string
	before  func(program string, args []string) error // to break a command
	broken  string                                    // what the installed version does wrong
	half    bool                                      // dpkg was stopped in the middle
	locked  int                                       // so many times another program has the lock of dpkg
	edited  bool                                      // a file of the package was changed by hand
	crashes string                                    // this service ends again and again
	health  int                                       // what flo check health of a good version gives

	key, signers string
	releases     []map[string]any
	files        map[string][]byte
	web          *httptest.Server
}

// content is what a made-up package holds.
type content struct{ Version, Breaks string }

type exit int

func (e exit) Error() string { return fmt.Sprintf("exit status %d", int(e)) }
func (e exit) ExitCode() int { return int(e) }

func newHost(t *testing.T, version string) *host {
	h := &host{t: t, dir: t.TempDir(), version: version, state: map[string]unit{}, data: "sites: S01", files: map[string][]byte{}}
	h.key, h.signers = h.newKey("release"), filepath.Join(h.dir, "signers")
	public, err := os.ReadFile(h.key + ".pub")
	must(t, err)
	h.write("signers", "# made for this test\nflo-release namespaces=\"flo-release\" "+string(public))
	h.write("etc/config.toml", fmt.Sprintf("[settings]\ndirectory = %q\n[collector]\ndirectory = %q\n[update]\nsettle = \"0s\"\n[time]\nzone = \"UTC\"\n",
		filepath.Join(h.dir, "published"), filepath.Join(h.dir, "collector")))
	h.write("etc/clickhouse.password", "not-a-real-one")
	h.write("published/settings.json", "version 60")
	h.write("collector/settings.json", "copy of 60")
	h.write("collector/templates", "kept")
	must(t, os.Chmod(filepath.Join(h.dir, "etc/clickhouse.password"), 0o440))
	for _, name := range units {
		h.start(name)
	}
	h.web = httptest.NewTLSServer(http.HandlerFunc(h.serve))
	t.Cleanup(h.web.Close)
	return h
}

var must = testdb.Must

func (h *host) write(name, text string) {
	h.t.Helper()
	path := filepath.Join(h.dir, name)
	must(h.t, os.MkdirAll(filepath.Dir(path), 0o755))
	must(h.t, os.WriteFile(path, []byte(text), 0o644))
}

func (h *host) read(name string) string {
	h.t.Helper()
	data, err := os.ReadFile(filepath.Join(h.dir, name))
	must(h.t, err)
	return string(data)
}

func (h *host) newKey(name string) string {
	h.t.Helper()
	path := filepath.Join(h.dir, name)
	out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "test", "-f", path).CombinedOutput()
	if err != nil {
		h.t.Fatalf("%v: %s", err, out)
	}
	return path
}

// release puts a signed release on the web server.
func (h *host) release(version, notes string, breaks string) {
	h.t.Helper()
	h.releaseSigned(version, notes, breaks, h.key, nil)
}

func (h *host) releaseSigned(version, notes, breaks, key string, spoil func(files map[string][]byte)) {
	h.t.Helper()
	v, err := ParseVersion(version)
	must(h.t, err)
	pkg, err := json.Marshal(content{version, breaks})
	must(h.t, err)
	list := filepath.Join(h.t.TempDir(), listFile)
	files := map[string][]byte{packageName(v): pkg}
	must(h.t, os.WriteFile(filepath.Join(filepath.Dir(list), "p"), pkg, 0o600))
	sum, err := checksum(filepath.Join(filepath.Dir(list), "p"))
	must(h.t, err)
	files[listFile] = fmt.Appendf(nil, "%s  %s\n", sum, packageName(v))
	must(h.t, os.WriteFile(list, files[listFile], 0o600))
	if out, err := exec.Command("ssh-keygen", "-q", "-Y", "sign", "-f", key, "-n", signer, list).CombinedOutput(); err != nil {
		h.t.Fatalf("%v: %s", err, out)
	}
	files[signatureFile], err = os.ReadFile(list + ".sig")
	must(h.t, err)
	if spoil != nil {
		spoil(files)
	}
	var assets []map[string]string
	for name, data := range files {
		served := regexp.MustCompile(`[^A-Za-z0-9._-]`).ReplaceAllString(name, ".") // as GitHub names it
		h.files["/get/"+v.Tag()+"/"+served] = data
		assets = append(assets, map[string]string{"name": served, "browser_download_url": h.web.URL + "/get/" + v.Tag() + "/" + served})
	}
	h.releases = append(h.releases, map[string]any{"tag_name": v.Tag(), "body": notes, "prerelease": v.candidate > 0, "assets": assets})
}

func (h *host) serve(w http.ResponseWriter, r *http.Request) {
	const base = "/repos/robert-patrick-texas/flo/releases"
	if data, ok := h.files[r.URL.Path]; ok {
		_, _ = w.Write(data)
		return
	}
	var answer any
	if r.URL.Path == base {
		answer = h.releases
	}
	for _, one := range h.releases {
		if r.URL.Path == base+"/tags/"+one["tag_name"].(string) {
			answer = one
		}
	}
	if answer == nil {
		http.NotFound(w, r)
		return
	}
	_ = json.NewEncoder(w).Encode(answer)
}

// updater is what a new start of the command gets.
func (h *host) updater() *Updater {
	h.t.Helper()
	c, err := config.Load(filepath.Join(h.dir, "etc"))
	must(h.t, err)
	u, err := New(c, filepath.Join(h.dir, "etc"), h.version, h.web.Client())
	must(h.t, err)
	u.Folder, u.Program, u.Signers, u.Run = filepath.Join(h.dir, "update"), "/opt/flo/bin/flo", h.signers, h.run
	u.Say = func(line string) { h.t.Log(line) }
	u.Confirm = func(question string) (bool, error) { h.asked = append(h.asked, question); return true, nil }
	u.github.api = h.web.URL
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	u.Now = func() time.Time { now = now.Add(time.Second); return now.Add(time.Duration(len(h.ran)) * time.Minute) }
	return u
}

func (h *host) start(name string) {
	h.starts++
	h.state[name] = unit{"active", fmt.Sprint("run-", h.starts)}
}

// run stands in for Exec.
func (h *host) run(ctx context.Context, c Command) (string, error) {
	args := c.Args
	if args[0] == "runuser" {
		args = args[4:]
	}
	program := filepath.Base(args[0])
	line := strings.Join(append([]string{program}, args[1:]...), " ")
	h.ran = append(h.ran, line)
	if h.before != nil {
		if err := h.before(program, args[1:]); err != nil {
			return "", err
		}
	}
	switch program {
	case "ssh-keygen":
		return Exec(ctx, c)
	case "systemctl":
		return h.systemctl(args[1:])
	case "apt-get":
		if h.half || h.edited && !slices.Contains(args, "Dpkg::Options::=--force-confold") {
			return "", exit(100)
		}
		return "", h.apt(args[len(args)-1])
	case "dpkg":
		return h.dpkg(args[1:])
	case "pg_dump":
		_, err := io.WriteString(c.Out, h.data)
		return "", err
	case "pg_restore":
		data, err := io.ReadAll(c.In)
		h.data, h.changed = string(data), nil // the older database has nothing in its audit since then
		return "", err
	case "psql":
		if data, err := io.ReadAll(c.In); err != nil || strings.Contains(string(data), "FROM audit") {
			return strings.Join(h.changed, "\n"), err
		}
		return "", nil
	case "flo":
		return h.flo(strings.Join(args[1:], " "))
	}
	h.t.Errorf("an update runs %q", line)
	return "", errors.New("no such program")
}

func (h *host) systemctl(args []string) (string, error) {
	var out strings.Builder
	for _, name := range args[1:] {
		switch args[0] {
		case "show":
			if strings.HasPrefix(name, "--") {
				continue
			}
			state := cmp.Or(h.state[name].state, "inactive")
			if name == h.crashes && state == "active" {
				state = "activating" // it waits for its next start
			}
			fmt.Fprintf(&out, "Id=%s\nActiveState=%s\nInvocationID=%s\n\n", name, state, h.state[name].run)
		case "stop":
			h.state[name] = unit{}
		case "start", "restart":
			if h.broken == "start" && name == collector {
				return "", exit(1)
			}
			h.start(name)
		}
	}
	if args[0] == "show" && h.broken == "crash" { // it begins again and again
		h.start("flo-api.service")
	}
	return out.String(), nil
}

// apt puts a package in place, and its script restarts flod.
func (h *host) apt(file string) error {
	var c content
	data, err := os.ReadFile(file)
	if err == nil {
		err = json.Unmarshal(data, &c)
	}
	if err != nil {
		return err
	}
	if c.Breaks == "apt" {
		return exit(100)
	}
	h.version, h.broken = c.Version, c.Breaks
	if h.state[collector].up() && h.broken != "start" {
		h.start(collector)
	} else {
		h.state[collector] = unit{}
	}
	if c.Version == "1.0.0" {
		if strings.Contains(h.data, "tables of 1.1") { // its script publishes what the settings database says
			h.write("published/settings.json", "version 61, from the newer database")
		}
		return nil
	}
	// The new release writes what the older one cannot read.
	h.write("published/settings.json", "version 61, by "+c.Version)
	h.write("collector/settings.json", "copy of 61, by "+c.Version)
	h.write("etc/conf.d/new.toml", "# by "+c.Version)
	return nil
}

// dpkg says that a package is half installed, or ends that work with the script of the newer package.
func (h *host) dpkg(do []string) (string, error) {
	if !h.half {
		return "", nil
	}
	if slices.Contains(do, "--configure") {
		if h.locked > 0 {
			h.locked--
			return "", fmt.Errorf("dpkg: %w\n  dpkg: error: dpkg frontend lock was locked by another process with pid 7", exit(2))
		}
		if h.edited && !slices.Contains(do, "--force-confold") {
			return "", exit(1)
		}
		h.half = false
		h.write("etc/conf.d/new.toml", "# by the script of the newer package")
		return "", nil
	}
	return "flo is half installed", nil
}

func (h *host) flo(command string) (string, error) {
	fails := map[string]int{}
	switch h.broken {
	case "version":
		return "flo 9.9.9 (no commit, go)", nil
	case "settings":
		fails["config validate"] = 1
	case "migration":
		fails["self-update upgrade-database"] = 1
	case "health":
		fails["check health"] = 2
	}
	for begin, code := range fails {
		if strings.HasPrefix(command, begin) {
			return "", exit(code)
		}
	}
	if strings.HasPrefix(command, "check health") && h.health != 0 {
		return "", exit(h.health)
	}
	if command == "--version" {
		return "flo " + h.version + " (no commit, go)", nil
	}
	if command == "config new-options --since 1.0.0 --output jsonl" {
		return `{"option":"log.level","default":"info","since":"1.1.0","meaning":"How much."}` + "\n", nil
	}
	if strings.HasPrefix(command, "self-update upgrade-database") {
		h.data += ", tables of " + h.version
	}
	return "", nil
}

// position gives where the first command with a beginning stands in the list of all, or -1.
func (h *host) position(begin string) int {
	return slices.IndexFunc(h.ran, func(line string) bool { return strings.HasPrefix(line, begin) })
}

func (h *host) lastPosition(begin string) int {
	for i, line := range slices.Backward(h.ran) {
		if strings.HasPrefix(line, begin) {
			return i
		}
	}
	return -1
}
