package setup

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

const otherAddresses = "[collector]\nlisten = [\"192.0.2.10:2055\", \"[2001:db8::10]:4739\"]\nreceive_buffer = \"64 MB\"\n"

func TestTheSocketsFollowTheOptions(t *testing.T) {
	t.Parallel()
	m, c := newMachine(t), options(t, otherAddresses)
	if differ, err := m.SocketsDiffer(c); !differ || err != nil || m.Exists(dropIn) {
		t.Errorf("to ask changed something, or found nothing: %v, %v", differ, err)
	}
	if changed, err := m.OpenSockets(t.Context(), c); !changed || err != nil || len(m.commands("start")) > 0 {
		t.Fatalf("%v, %v, %q: the sockets were not open, so nothing starts", changed, err, m.ran)
	}
	text := m.text(dropIn)
	for _, want := range []string{"ListenDatagram=\nListenDatagram=192.0.2.10:2055\n", "ListenDatagram=[2001:db8::10]:4739\n", "ReceiveBuffer=67108864\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is not in\n%s", want, text)
		}
	}
	m.answers["systemctl is-active flo-listen.socket"] = "active"
	if changed, err := m.OpenSockets(t.Context(), c); changed || err != nil || len(m.commands("start")) > 0 {
		t.Errorf("a second time: %v, %v, %q", changed, err, m.ran)
	}
	if changed, err := m.OpenSockets(t.Context(), options(t, "")); !changed || err != nil {
		t.Errorf("%v, %v", changed, err)
	}
	if want := []string{"systemctl start flo-listen.socket", "systemctl start flod.service"}; !slices.Equal(m.commands("systemctl start"), want) || len(m.commands("systemctl stop")) != 1 {
		t.Errorf("other addresses ran %q", m.ran)
	}
}

// Another program has the new port: flows go on to the old one.
func TestTheOldSocketsComeBack(t *testing.T) {
	t.Parallel()
	for _, before := range []string{"", "a file of before"} {
		m := newMachine(t)
		if before != "" {
			m.put(dropIn, before)
		}
		m.answers["systemctl is-active flo-listen.socket"] = "active"
		do, starts := m.Do, 0
		m.Do = func(ctx context.Context, c *exec.Cmd) error {
			if err := do(ctx, c); err != nil || strings.Join(c.Args, " ") != "systemctl start flo-listen.socket" {
				return err
			}
			if starts++; starts == 1 {
				return errors.New("exit status 1")
			}
			return nil
		}
		changed, err := m.OpenSockets(t.Context(), options(t, otherAddresses))
		if changed || err == nil || !strings.Contains(err.Error(), "another program") || !strings.Contains(err.Error(), "are open again") {
			t.Errorf("%v, %v", changed, err)
		}
		if m.text(dropIn) != before || m.Exists(dropIn) != (before != "") || starts != 2 || m.ran[len(m.ran)-1] != "systemctl start flod.service" {
			t.Errorf("the file is %q after %d starts: %q", m.text(dropIn), starts, m.ran)
		}
	}
}

func TestAServiceMayWriteInTheFoldersOfTheOptions(t *testing.T) {
	t.Parallel()
	const unit = "/etc/systemd/system/flod.service.d/flo.conf"
	m := newMachine(t)
	if err := m.Folders(t.Context(), options(t, "")); err != nil || len(m.ran) > 0 || m.Exists(unit) {
		t.Errorf("the folders as shipped need nothing: %v, %q", err, m.ran)
	}
	c := options(t, "[spool]\ndirectory = \"/srv/my 100% spool\"\n[query]\nexport_directory = \"/srv/export\"\n")
	if err := m.Folders(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	if text := m.text(unit); !strings.Contains(text, "[Unit]\nWantsMountsFor=\"/srv/my 100%% spool\"\n[Service]\nReadWritePaths=\"-/srv/my 100%% spool\"\n") || strings.Contains(text, "export") {
		t.Errorf("flod gets\n%s", text)
	}
	if text := m.text("/etc/systemd/system/flo-worker.service.d/flo.conf"); !strings.Contains(text, "/srv/export") || strings.Contains(text, "spool") {
		t.Errorf("flo-worker gets\n%s", text)
	}
	if mode, err := m.Mode("/srv/my 100% spool"); err != nil || mode.Perm() != 0o750 || len(m.commands("daemon-reload")) != 1 {
		t.Errorf("the folder has the mode %v (%v): %q", mode, err, m.ran)
	}
	if err := m.Folders(t.Context(), options(t, "")); err != nil || m.Exists(unit) {
		t.Errorf("the option is gone, and the file stays (%v)", err)
	}
	m.answers["runuser -u flo-collector"] = "fails"
	if err := m.Folders(t.Context(), c); err == nil || !strings.Contains(err.Error(), "sudo chown flo-collector:flo-collector /srv/my 100% spool") || m.Exists(unit) {
		t.Errorf("a folder of somebody else gives %v", err)
	}
}

func TestSettingsThatAServiceCannotRead(t *testing.T) {
	t.Parallel()
	m := newMachine(t)
	m.put("/etc/flo/conf.d/70-x.toml", "")
	m.answers["runuser"] = ""
	if err := m.Readable(t.Context(), "/etc/flo"); err != nil || len(m.commands(" - /etc/flo/conf.d/70-x.toml /etc/flo/config.toml")) != 3 {
		t.Errorf("%v, %q", err, m.ran)
	}
	m.answers["runuser -u flo-worker"] = "/etc/flo/conf.d/70-x.toml"
	if err := m.Readable(t.Context(), "/etc/flo"); err == nil || !strings.Contains(err.Error(), "flo-worker cannot read /etc/flo/conf.d/70-x.toml,") {
		t.Errorf("%v", err)
	}
}

// An option that waits is remembered until each service has started again.
func TestAnOptionThatWaits(t *testing.T) {
	t.Parallel()
	m := newMachine(t)
	started := func(unit string, at time.Time) {
		m.answers["systemctl show -p ActiveEnterTimestamp --timestamp=unix --value "+unit] = fmt.Sprintf("@%d", at.Unix())
	}
	now := time.Now()
	for _, unit := range Services {
		started(unit, now.Add(-time.Hour))
	}
	if got, err := m.Waiting(t.Context()); got != nil || err != nil {
		t.Errorf("nothing waits, and it says %q (%v)", got, err)
	}
	if err := m.SetWaiting([]string{"spool.directory", "node.name"}); err != nil {
		t.Fatal(err)
	}
	for _, unit := range Services {
		if got, err := m.Waiting(t.Context()); !slices.Equal(got, []string{"spool.directory", "node.name"}) || err != nil {
			t.Errorf("%s has not started again, and what waits is %q (%v)", unit, got, err)
		}
		started(unit, now.Add(time.Hour))
	}
	if got, err := m.Waiting(t.Context()); got != nil || err != nil {
		t.Errorf("all have started again, and %q waits (%v)", got, err)
	}
	if err := m.SetWaiting(nil); err != nil || m.Exists(waitingFile) {
		t.Errorf("it is not forgotten: %v", err)
	}
}

func TestAptWaitsForAnotherApt(t *testing.T) { // alone: it changes a variable of the package
	oldWait, oldPause := lockWait, lockPause
	lockWait, lockPause = time.Minute, time.Millisecond
	defer func() { lockWait, lockPause = oldWait, oldPause }()
	m := newMachine(t)
	tries, says := 0, "E: Could not get lock /var/lib/dpkg/lock-frontend. It is held by process 1"
	m.Do = func(_ context.Context, c *exec.Cmd) error {
		if tries++; tries > 3 {
			return nil
		}
		_, _ = c.Stderr.Write([]byte(says))
		return errors.New("exit status 100")
	}
	if err := m.apt(t.Context(), "update"); err != nil || tries != 4 || len(m.said) != 1 {
		t.Errorf("%v after %d tries: %q", err, tries, m.said)
	}
	tries, says = 0, "E: Unable to locate package"
	if err := m.apt(t.Context(), "update"); err == nil || tries != 1 {
		t.Errorf("another error was tried %d times: %v", tries, err)
	}
	tries, says, lockWait = 0, "E: Could not get lock", 0
	if err := m.apt(t.Context(), "update"); err == nil {
		t.Error("it waits for ever")
	}
}

func TestTheProxyOfApt(t *testing.T) {
	t.Parallel()
	const path = "/etc/apt/apt.conf.d/52flo-proxy"
	m := newMachine(t)
	m.installs()
	install := func(text string) {
		t.Helper()
		if err := m.install(t.Context(), options(t, text)); err != nil {
			t.Fatal(err)
		}
	}
	install("[network]\nhttps_proxy = \"http://proxy.example.com:3128\"\nno_proxy = [\"mirror.example.com\", \"192.0.2.0/24\"]\n")
	for _, want := range []string{"\nAcquire::https::Proxy \"http://proxy.example.com:3128\";\n", "\nAcquire::http::Proxy::mirror.example.com \"DIRECT\";\n", "\nAcquire::https::Proxy::mirror.example.com \"DIRECT\";\n", "\n// apt takes only"} {
		if !strings.Contains(m.text(path), want) {
			t.Errorf("%q is not in\n%s", want, m.text(path))
		}
	}
	if strings.Contains(m.text(path), "Proxy::192") {
		t.Errorf("apt knows no prefixes:\n%s", m.text(path))
	}
	if install(""); m.Exists(path) {
		t.Error("the option is gone, and apt goes on to the proxy")
	}
}

// The timers get their time after the databases are installed: a timer that missed its time starts at once, and holds apt.
func TestTheNightlyTimers(t *testing.T) {
	t.Parallel()
	m, c := newMachine(t), options(t, "[time]\nzone = \"Europe/Berlin\"\n")
	m.installs()
	if err := m.Prepare(t.Context(), "/etc/flo", c); err != nil || len(m.commands("timer")) > 0 {
		t.Errorf("Prepare touched the timers (%v): %q", err, m.commands("timer"))
	}
	for range 2 {
		if err := m.Nights(t.Context(), c); err != nil {
			t.Fatal(err)
		}
	}
	for timer, want := range map[string]string{"apt-daily": "02:00 Europe/Berlin\nRandomizedDelaySec=30m\n", "apt-daily-upgrade": "03:00 Europe/Berlin\n", "flo-update": "04:00 Europe/Berlin\n"} {
		if text := m.text("/etc/systemd/system/" + timer + ".timer.d/flo.conf"); !strings.Contains(text, "OnCalendar=\nOnCalendar=*-*-* "+want) {
			t.Errorf("%s:\n%s", timer, text)
		}
	}
	if got := m.commands("timer"); len(got) != 2 || got[1] != "systemctl try-restart flo-update.timer" {
		t.Errorf("two runs ran %q: only a person turns the update of flo on", got)
	}
}
