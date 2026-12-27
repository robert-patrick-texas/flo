package setup

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/config"
)

// The databases that this release was tested with. A new line of either one is a planned step, and never an update that
// comes by itself.
const (
	Postgres       = "19"
	ClickHouse     = "26.8"
	ClickHouseEnds = "2027-08-31" // about: its makers support a long-term line for a year
	Codename       = "resolute"   // Ubuntu 26.04
)

// source is a repository, and the word that finds a line of the site for it.
type source struct {
	name, mark, text string
}

var sources = []source{
	{"postgresql", "-pgdg", "https://apt.postgresql.org/pub/repos/apt\nSuites: " + Codename + "-pgdg"},
	{"clickhouse", "clickhouse", "https://packages.clickhouse.com/deb\nSuites: lts"},
}

const pin = `# Written by flo setup. flo was tested with ClickHouse ` + ClickHouse + `, a long-term line. The next line comes to the same
# repository: only a person takes it.
Package: clickhouse-*
Pin: version ` + ClickHouse + `.*
Pin-Priority: 990

Package: clickhouse-*
Pin: release o=ClickHouse
Pin-Priority: -1
`

// The line of ClickHouse has no codename: a site may use the suite "stable" and not "lts". The pin keeps it in its line.
const nightly = `// Written by flo setup. Ubuntu updates only the repositories that are on this list. No host name stands here, so a mirror
// works too.
Unattended-Upgrade::Origins-Pattern {
        "origin=apt.postgresql.org,codename=${distro_codename}-pgdg";
        "origin=ClickHouse";
};
`

// aptFiles are the settings of apt. A repository that the server has already, such as a mirror, stays as it is: a second
// line for it with another key file stops all of apt.
func (h *Host) aptFiles() ([]file, error) {
	files := []file{
		{"/etc/apt/preferences.d/flo-clickhouse", pin, "root:root", 0o644},
		{"/etc/apt/apt.conf.d/52flo-unattended-upgrades", nightly, "root:root", 0o644},
	}
	for _, s := range sources {
		path := "/etc/apt/sources.list.d/flo-" + s.name + ".sources"
		if there := h.sourceOf(s.mark, path); there != "" {
			h.Out(fmt.Sprintf("uses the repository of %s in %s", s.name, there))
			continue
		}
		key, err := h.Read(Share + "/keys/" + s.name + ".asc")
		if err != nil || key == "" {
			return nil, fmt.Errorf("the key of the repository of %s is not in %s/keys. Install the package of flo again (%v)", s.name, Share, err)
		}
		keyFile := "/etc/apt/keyrings/flo-" + s.name + ".asc"
		files = append(files, file{keyFile, key, "root:root", 0o644}, file{path,
			"# Written by flo setup.\nTypes: deb\nURIs: " + s.text + "\nComponents: main\nArchitectures: amd64\nSigned-By: " + keyFile + "\n", "root:root", 0o644})
	}
	return files, nil
}

// proxyName is what apt can leave out by its name: it knows no prefixes, and no address of IPv6.
var proxyName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// proxyFile gives apt the proxy of the options. wanted is false when apt needs none, or when flo cannot give it one: apt would
// need the password in a file that everybody reads.
func proxyFile(c *config.Config) (f file, wanted bool) {
	proxy := c.Text("network.https_proxy")
	var b strings.Builder
	fmt.Fprintf(&b, "// Written by flo setup, from network.https_proxy and network.no_proxy.\nAcquire::http::Proxy %q;\nAcquire::https::Proxy %q;\n", proxy, proxy)
	for _, name := range c.List("network.no_proxy") {
		if proxyName.MatchString(name) {
			fmt.Fprintf(&b, "Acquire::http::Proxy::%s \"DIRECT\";\nAcquire::https::Proxy::%[1]s \"DIRECT\";\n", name)
		} else {
			fmt.Fprintf(&b, "// apt takes only names and addresses of IPv4 here, so it uses the proxy for %q too.\n", name)
		}
	}
	return file{"/etc/apt/apt.conf.d/52flo-proxy", b.String(), "root:root", 0o644}, proxy != "" && c.Text("network.proxy_password_file") == ""
}

// Nights gives the timers their time in the zone of the options: the lists, then the databases, after flo has asked the
// routers for their interfaces, and then flo. It comes last in flo setup. A timer that missed its time runs at once, and would
// hold apt.
func (h *Host) Nights(ctx context.Context, c *config.Config) error {
	zone := c.Text("time.zone")
	changed := false
	for _, t := range []struct{ timer, when string }{
		{"apt-daily", "02:00 " + zone + "\nRandomizedDelaySec=30m"},
		{"apt-daily-upgrade", "03:00 " + zone + "\nRandomizedDelaySec=0"},
		{"flo-update", "04:00 " + zone},
	} {
		did, err := h.write(file{"/etc/systemd/system/" + t.timer + ".timer.d/flo.conf",
			"# Written by flo setup, from time.zone: updates come at a quiet time.\n[Timer]\nOnCalendar=\nOnCalendar=*-*-* " + t.when + "\n", "root:root", 0o644})
		if err != nil {
			return err
		}
		changed = changed || did
	}
	if !changed {
		return nil
	}
	for _, args := range [][]string{{"daemon-reload"}, {"restart", "apt-daily.timer", "apt-daily-upgrade.timer"}, {"try-restart", "flo-update.timer"}} {
		if _, err := h.Run(ctx, "systemctl", args...); err != nil {
			return err
		}
	}
	return nil
}

// sourceOf finds a file of the site that names a repository already.
func (h *Host) sourceOf(mark, ours string) string {
	for _, path := range append(append(h.Glob("/etc/apt/sources.list.d/*.sources"), h.Glob("/etc/apt/sources.list.d/*.list")...), "/etc/apt/sources.list") {
		text, err := h.Read(path)
		if err != nil || path == ours || strings.Contains(strings.ToLower(text), "\nenabled: no") {
			continue
		}
		for line := range strings.Lines(text) {
			if line = strings.ToLower(strings.TrimSpace(line)); !strings.HasPrefix(line, "#") && strings.Contains(line, mark) {
				return path
			}
		}
	}
	return ""
}

// How long flo setup waits for another apt, and how often it looks. A night with both databases takes some minutes.
var lockWait, lockPause = 20 * time.Minute, 3 * time.Second

// apt waits while another apt works, such as the nightly update of Ubuntu.
func (h *Host) apt(ctx context.Context, args ...string) error {
	end := time.Now().Add(lockWait)
	for said := false; ; said = true {
		_, err := h.Run(ctx, "apt-get", args...)
		if err == nil || !strings.Contains(err.Error(), "Could not get lock") || time.Now().After(end) {
			return err
		}
		if !said {
			h.Out("waits for another apt, such as the nightly update of Ubuntu")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(lockPause):
		}
	}
}

// install brings both databases. They are installed by name and are no dependency of flo: so "apt autoremove" after flo
// was removed does not take them.
func (h *Host) install(ctx context.Context, c *config.Config) error {
	files, err := h.aptFiles()
	if err != nil {
		return err
	}
	for _, f := range files {
		if _, err := h.write(f); err != nil {
			return err
		}
	}
	if _, err := h.place(proxyFile(c)); err != nil {
		return err
	}
	if h.Package(ctx, "postgresql-"+Postgres) != "" && h.Package(ctx, "clickhouse-server") != "" {
		return nil
	}
	h.Out("asks the repositories for their lists")
	if err := h.apt(ctx, "-q", "--error-on=any", "update"); err != nil {
		return fmt.Errorf("the repositories do not answer as they should. Behind a proxy, set network.https_proxy with sudo flo config edit. A server without the Internet needs a mirror: https://github.com/robert-patrick-texas/flo/blob/main/docs/operations/install.md says how: %w", err)
	}
	h.Out("installs PostgreSQL " + Postgres + " and ClickHouse " + ClickHouse + ". This takes a few minutes")
	err = h.apt(ctx, "install", "-y", "-q", "--no-install-recommends", "-o", "Dpkg::Options::=--force-confdef", "-o", "Dpkg::Options::=--force-confold",
		"postgresql-"+Postgres, "logrotate", "clickhouse-server", "clickhouse-client")
	if err != nil {
		return fmt.Errorf("the databases cannot be installed: %w", err)
	}
	if v := h.Package(ctx, "clickhouse-server"); !strings.HasPrefix(v, ClickHouse+".") {
		return fmt.Errorf("ClickHouse %s is installed, and this release of flo needs %s: apt-cache policy clickhouse-server shows why", v, ClickHouse)
	}
	return nil
}
