package setup

import (
	"context"
	"fmt"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/config"
)

// The databases that this release was tested with. A new line of either one is a planned step, and never an update that
// comes by itself.
const (
	Postgres       = "19"
	ClickHouse     = "26.8"
	ClickHouseEnds = "2027-08-31" // about: its makers support a long-term line for a year
	release        = "resolute"   // Ubuntu 26.04
)

// source is a repository, and the word that finds a line of the site for it.
type source struct {
	name, mark, text string
}

var sources = []source{
	{"postgresql", "-pgdg", "https://apt.postgresql.org/pub/repos/apt\nSuites: " + release + "-pgdg"},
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

const nightly = `// Written by flo setup. Ubuntu updates only the repositories that are on this list. No host name stands here, so a mirror
// works too.
Unattended-Upgrade::Origins-Pattern {
        "origin=apt.postgresql.org,codename=${distro_codename}-pgdg";
        "origin=ClickHouse,codename=lts";
};
`

// aptFiles are the settings of apt. A repository that the server has already, such as a mirror, stays as it is: a second
// line for it with another key file stops all of apt.
func (h *Host) aptFiles(c *config.Config) ([]file, error) {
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
	zone := c.Text("time.zone")
	// The lists come first, and then the updates, after flo has asked the routers for their interfaces.
	for timer, when := range map[string]string{"apt-daily": "02:00 " + zone + "\nRandomizedDelaySec=30m", "apt-daily-upgrade": "03:00 " + zone + "\nRandomizedDelaySec=0"} {
		files = append(files, file{"/etc/systemd/system/" + timer + ".timer.d/flo.conf",
			"# Written by flo setup: the databases take their updates at a quiet time.\n[Timer]\nOnCalendar=\nOnCalendar=*-*-* " + when + "\n", "root:root", 0o644})
	}
	if proxy := c.Text("network.https_proxy"); proxy != "" && c.Text("network.proxy_password_file") == "" {
		files = append(files, file{"/etc/apt/apt.conf.d/52flo-proxy", fmt.Sprintf("// Written by flo setup, from network.https_proxy.\nAcquire::http::Proxy %q;\nAcquire::https::Proxy %q;\n", proxy, proxy), "root:root", 0o644})
	}
	return files, nil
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

// install brings both databases. They are installed by name and are no dependency of flo: so "apt autoremove" after flo
// was removed does not take them.
func (h *Host) install(ctx context.Context, c *config.Config) error {
	files, err := h.aptFiles(c)
	if err != nil {
		return err
	}
	changed := false
	for _, f := range files {
		did, err := h.write(f)
		if err != nil {
			return err
		}
		changed = changed || did
	}
	if changed {
		if _, err := h.Run(ctx, "systemctl", "daemon-reload"); err != nil {
			return err
		}
		if _, err := h.Run(ctx, "systemctl", "restart", "apt-daily.timer", "apt-daily-upgrade.timer"); err != nil {
			return err
		}
	}
	if h.Package(ctx, "postgresql-"+Postgres) != "" && h.Package(ctx, "clickhouse-server") != "" {
		return nil
	}
	h.Out("asks the repositories for their lists")
	if _, err := h.Run(ctx, "apt-get", "-q", "--error-on=any", "update"); err != nil {
		return fmt.Errorf("the repositories do not answer as they should. A server without the Internet needs a mirror: docs/operations/install.md says how: %w", err)
	}
	h.Out("installs PostgreSQL " + Postgres + " and ClickHouse " + ClickHouse + ". This takes a few minutes")
	_, err = h.Run(ctx, "apt-get", "install", "-y", "-q", "--no-install-recommends", "-o", "Dpkg::Options::=--force-confdef", "-o", "Dpkg::Options::=--force-confold",
		"postgresql-"+Postgres, "logrotate", "clickhouse-server", "clickhouse-client")
	if err != nil {
		return fmt.Errorf("the databases cannot be installed: %w", err)
	}
	if v := h.Package(ctx, "clickhouse-server"); !strings.HasPrefix(v, ClickHouse+".") {
		return fmt.Errorf("ClickHouse %s is installed, and this release of flo needs %s: apt-cache policy clickhouse-server shows why", v, ClickHouse)
	}
	return nil
}
