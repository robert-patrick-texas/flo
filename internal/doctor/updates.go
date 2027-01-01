package doctor

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/setup"
)

const day = 24 * time.Hour

func (s *Server) date(t time.Time) string { return t.In(s.Config.Zone()).Format(time.DateOnly) }

// lines says when patches stop to come. Nothing else on the server would say so: apt simply finds no new one.
func lines(_ context.Context, s *Server) []Finding {
	const name = "database updates"
	ends, err := time.Parse(time.DateOnly, setup.ClickHouseEnds)
	if err != nil {
		return one(name, Unknown, err.Error(), "")
	}
	if left := ends.Sub(s.Now); left < 60*day {
		return one(name, Warning, fmt.Sprintf("ClickHouse %s gets no more fixes from about %s on.", setup.ClickHouse, setup.ClickHouseEnds), "Update flo to a release that names the next line, and follow its notes.")
	}
	if at, err := s.Host.Time("/var/lib/dpkg/info/clickhouse-server.list"); err == nil && s.Now.Sub(at) > 30*day {
		return one(name, Warning, fmt.Sprintf("No patch of ClickHouse was installed since %s. They come almost daily.", s.date(at)), "sudo flo doctor finds what holds them back.")
	}
	return one(name, OK, "Patches of ClickHouse "+setup.ClickHouse+" come.", "")
}

// restartWaits: a kernel fix is in force only after a restart of the server, and flo does not restart it by itself.
func restartWaits(_ context.Context, s *Server) []Finding {
	if s.Host.Exists("/run/reboot-required") {
		return one("restart", Warning, "Ubuntu waits for a restart of this server, for a new kernel or library.", "Choose a quiet time: flows that arrive during the restart are lost.")
	}
	return one("restart", OK, "Ubuntu waits for no restart.", "")
}

// clock: flows are stored by the time of this server.
func clock(ctx context.Context, s *Server) []Finding {
	const name = "clock"
	if kind, _ := s.Host.Run(ctx, "systemd-detect-virt", "--container"); kind != "none" && kind != "" {
		return one(name, OK, "The host of this container sets the clock.", "")
	}
	text, err := s.Host.Run(ctx, "timedatectl", "show", "-p", "NTPSynchronized", "--value")
	switch {
	case err != nil:
		return one(name, Unknown, "Nobody says whether the clock is right: "+err.Error(), "")
	case text != "yes":
		return one(name, Warning, "The clock is not synchronized. flo would show flows at a wrong time.", "timedatectl status shows the time service.")
	}
	return one(name, OK, "The clock is synchronized.", "")
}

// nightlyUpdates follows the whole chain by which a fix of a database comes to this server. Each link fails without a word.
func nightlyUpdates(ctx context.Context, s *Server) (out []Finding) {
	const name = "database updates"
	add := func(state State, text, next string) { out = append(out, Finding{name, state, text, next}) }
	for _, p := range []string{"unattended-upgrades", "needrestart"} {
		if s.Host.Package(ctx, p) == "" {
			add(Fault, "The package "+p+" is gone, and fixes of the databases need it.", "sudo apt-get install "+p)
		}
	}
	policy, err := s.Host.Run(ctx, "apt-cache", "policy", "clickhouse-server")
	if err != nil {
		add(Unknown, "apt does not say which ClickHouse it would install: "+err.Error(), "")
	} else if c := candidate(policy); !strings.HasPrefix(c, setup.ClickHouse+".") {
		add(Fault, fmt.Sprintf("apt would install ClickHouse %s, and flo needs %s: the pin or the repository is not in force.", c, setup.ClickHouse), "sudo flo setup")
	}
	list, err := s.Host.Run(ctx, "apt-config", "dump")
	if err != nil {
		add(Unknown, "apt does not show its settings: "+err.Error(), "")
	}
	for _, x := range []struct{ word, who string }{{"origin=ClickHouse", "ClickHouse"}, {"-pgdg", "PostgreSQL"}} {
		if err == nil && !strings.Contains(origins(list), x.word) {
			add(Fault, "Ubuntu does not install the fixes of "+x.who+": it is not on the list of Unattended-Upgrade::Origins-Pattern.", "sudo flo setup")
		}
	}
	out = append(out, repositories(ctx, s)...)
	if err == nil && (strings.Contains(list, `APT::Periodic::Unattended-Upgrade "0"`) || !strings.Contains(list, "APT::Periodic::Unattended-Upgrade ") || strings.Contains(list, `APT::Periodic::Enable "0"`)) {
		add(Fault, "The nightly updates of Ubuntu are off.", "sudo dpkg-reconfigure -plow unattended-upgrades")
	}
	if strings.Contains(list, `Unattended-Upgrade::Automatic-Reboot "true"`) {
		add(Warning, "Ubuntu restarts this server by itself after some updates. Flows that arrive during a restart are lost.", `Set Unattended-Upgrade::Automatic-Reboot "false", and restart at a quiet time.`)
	}
	out = append(out, lastNight(ctx, s)...)
	out = append(out, heldBack(ctx, s)...)
	if len(out) == 0 {
		add(OK, "Fixes of both databases install by themselves each night.", "")
	}
	return out
}

// repositories: Ubuntu knows a repository by what its signed list says of itself, and not by its address. A mirror that says
// something else gives flo its databases, and never a fix.
func repositories(ctx context.Context, s *Server) (out []Finding) {
	const name = "database updates"
	all, err := s.Host.Run(ctx, "apt-cache", "policy")
	if err != nil {
		return one(name, Unknown, "apt does not say which repositories it has: "+err.Error(), "")
	}
	for _, x := range []struct{ who, origin, codename string }{{"ClickHouse", "ClickHouse", ""}, {"PostgreSQL", "apt.postgresql.org", setup.Codename + "-pgdg"}} {
		found := false
		for line := range strings.Lines(all) {
			_, fields, isRelease := strings.Cut(line, "release ")
			has := strings.Split(strings.TrimSpace(fields), ",")
			found = found || isRelease && slices.Contains(has, "o="+x.origin) && (x.codename == "" || slices.Contains(has, "n="+x.codename))
		}
		if !found {
			out = append(out, Finding{name, Fault, fmt.Sprintf("No repository on this server calls itself %s, so Ubuntu installs no fix of %s.", strings.TrimSpace(x.origin+" "+x.codename), x.who),
				"A mirror must keep the signed lists of the maker. Without a mirror: sudo flo setup"})
		}
	}
	return out
}

func candidate(policy string) string {
	for line := range strings.Lines(policy) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "Candidate: "); ok {
			return v
		}
	}
	return "(none)"
}

func origins(dump string) string {
	var b strings.Builder
	for line := range strings.Lines(dump) {
		if strings.HasPrefix(line, "Unattended-Upgrade::Origins-Pattern") || strings.HasPrefix(line, "Unattended-Upgrade::Allowed-Origins") {
			b.WriteString(line)
		}
	}
	return b.String()
}

// lastNight says when no night ran for three days. A new server has some time.
func lastNight(ctx context.Context, s *Server) []Finding {
	since, err := s.Host.Time("/etc/apt/apt.conf.d/52flo-unattended-upgrades")
	if at, err2 := s.Host.Time("/var/lib/apt/periodic/unattended-upgrades-stamp"); err2 == nil && (err != nil || at.After(since)) {
		since = at
	}
	if !since.IsZero() && s.Now.Sub(since) > 3*day { // without the list of flo there is another finding
		return one("database updates", Fault, fmt.Sprintf("No nightly update ran since %s.", s.date(since)), "systemctl status apt-daily-upgrade.timer, and the log in /var/log/unattended-upgrades")
	}
	if !s.Host.Active(ctx, "apt-daily-upgrade.timer") || !s.Host.Active(ctx, "apt-daily.timer") {
		return one("database updates", Fault, "A timer of apt is off, so no nightly update runs.", "sudo systemctl enable --now apt-daily.timer apt-daily-upgrade.timer")
	}
	return nil
}

// heldBack finds what makes unattended upgrades leave a database out, and end with success all the same.
func heldBack(ctx context.Context, s *Server) (out []Finding) {
	const name = "database updates"
	edited, _ := s.Host.Run(ctx, "dpkg", "--verify", "clickhouse-server") // it ends with an error when it finds something
	for line := range strings.Lines(edited) {
		if _, path, ok := strings.Cut(line, " c "); ok {
			path = strings.TrimSpace(path)
			out = append(out, Finding{name, Fault, "Somebody edited " + path + ". So ClickHouse takes no patch that changes this file too, and nothing says so.",
				"Put the change in a file of its own in config.d or users.d. Then take the file of the package back: sudo apt-get install --reinstall -o Dpkg::Options::=--force-confnew clickhouse-server"})
		}
	}
	held, err := s.Host.Run(ctx, "apt-mark", "showhold")
	if err != nil {
		return append(out, Finding{name, Unknown, "apt does not say which packages are held: " + err.Error(), ""})
	}
	for p := range strings.FieldsSeq(held) {
		if strings.HasPrefix(p, "clickhouse") || strings.HasPrefix(p, "postgresql") {
			out = append(out, Finding{name, Warning, "The package " + p + " is held, so it gets no fixes.", "When the reason is gone: sudo apt-mark unhold " + p})
		}
	}
	return out
}
