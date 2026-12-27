package setup

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/secret"
)

// Services are the units that flo runs, in the order in which they start.
var Services = []string{"flod.service", "flo-api.service", "flo-worker.service"}

// Plan is what flo setup is about to do, for the person who says yes.
const Plan = `flo setup does this, and leaves out what is done already:

  1. Adds the package repositories of PostgreSQL and ClickHouse to apt, with their keys.
  2. Pins ClickHouse to the line ` + ClickHouse + `, and lets Ubuntu install the fixes of both each night at 03:00.
  3. Installs PostgreSQL ` + Postgres + ` and ClickHouse ` + ClickHouse + `: about 350 MB to download.
  4. Makes the databases, their users and passwords, and the keys of flo.
  5. Raises the receive buffer of the kernel.
  6. Makes the first admin of flo.
  7. Starts flo.
`

// levelV3 is what ClickHouse needs of the processor (x86-64-v3).
var levelV3 = []string{"avx2", "bmi1", "bmi2", "f16c", "fma", "movbe"}

const smallestDisk = 20 << 30

// Check refuses a server that flo cannot run on, before anything is changed.
func (h *Host) Check(ctx context.Context, c *config.Config) error {
	var errs []error
	if runtime.GOARCH != "amd64" {
		errs = append(errs, fmt.Errorf("this processor is %s, and flo needs amd64", runtime.GOARCH))
	}
	system, err := h.Read("/etc/os-release")
	if err != nil {
		return err
	}
	if !strings.Contains(system, `VERSION_ID="26.04"`) || !strings.Contains(system, "ID=ubuntu") {
		errs = append(errs, errors.New("flo runs on Ubuntu 26.04, and this is another system"))
	}
	cpu, err := h.Read("/proc/cpuinfo")
	if err != nil {
		return err
	}
	if missing := LacksV3(cpu); len(missing) > 0 {
		errs = append(errs, fmt.Errorf("the processor lacks %s, which ClickHouse needs. In a virtual machine, choose the processor type of the host", strings.Join(missing, ", ")))
	}
	var disk syscall.Statfs_t
	if err := syscall.Statfs(h.path("/var/lib"), &disk); err != nil {
		return err
	}
	if free := disk.Bavail * uint64(disk.Bsize); free < smallestDisk {
		errs = append(errs, fmt.Errorf("/var/lib has %d GB free, and flo needs %d GB to begin", free>>30, smallestDisk>>30))
	}
	at, err := local(c)
	if err != nil {
		errs = append(errs, err)
	} else if !h.Active(ctx, "clickhouse-server") && taken(at) {
		errs = append(errs, fmt.Errorf("another program listens on %s, where the flow database belongs: ss -ltnp shows it. Stop it, or give flo another port with flo config edit:\n  [clickhouse]\n  address = \"127.0.0.1:9100\"", at))
	}
	return errors.Join(errs...)
}

// LacksV3 gives what a processor lacks of the level that ClickHouse is built for.
func LacksV3(cpuinfo string) (missing []string) {
	_, flags, _ := strings.Cut(cpuinfo, "\nflags")
	flags, _, _ = strings.Cut(flags, "\n")
	have := strings.Fields(flags)
	for _, f := range levelV3 {
		if !slices.Contains(have, f) {
			missing = append(missing, f)
		}
	}
	return missing
}

func taken(at netip.AddrPort) bool {
	l, err := net.Listen("tcp", at.String())
	if err != nil {
		return true
	}
	_ = l.Close() // nothing came
	return false
}

// TrustedProxies finds a proxy among the sources that never wait: then nobody would ever wait.
func TrustedProxies(c *config.Config) error {
	for _, source := range c.List("auth.trusted_sources") {
		s := netip.MustParsePrefix(source)
		for _, proxy := range c.List("api.trusted_proxies") {
			if s.Overlaps(netip.MustParsePrefix(proxy)) {
				return fmt.Errorf("auth.trusted_sources holds %s, and that is where the proxy %s is (api.trusted_proxies). A sign-in that comes over it with no other address would never wait. Name the networks of your people there, and not the proxy", source, proxy)
			}
		}
	}
	return nil
}

// Prepare does all but the first admin and the start. dir is the folder of config.toml.
func (h *Host) Prepare(ctx context.Context, dir string, c *config.Config) error {
	for _, step := range []func() error{
		func() error { return h.keys(c) },
		func() error { return h.buffer(ctx, c) },
		func() error { return h.install(ctx, c) },
		func() error { return h.Databases(ctx, dir, c) },
		func() error {
			changed, err := h.Sockets(ctx, c)
			if err == nil && changed && h.Active(ctx, "flo-listen.socket") {
				return h.RestartSockets(ctx)
			}
			return err
		},
	} {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

// Databases gives both databases what this configuration says. flo restore calls it too: the passwords can be others.
func (h *Host) Databases(ctx context.Context, dir string, c *config.Config) error {
	return errors.Join(h.settingsDatabase(ctx, dir, c), h.flowDatabase(ctx, c))
}

// keys makes the pair that seals stored secrets, once. A new pair would make every stored secret useless.
func (h *Host) keys(c *config.Config) error {
	private, public := c.Text("worker.secret_key_file"), c.Text("worker.public_key_file")
	switch {
	case private == "" || public == "":
		return errors.New("worker.secret_key_file and worker.public_key_file must name two files")
	case h.Exists(private) && h.Exists(public):
		return nil
	case h.Exists(private) || h.Exists(public):
		return fmt.Errorf("one of %s and %s is gone. Put it back from a backup. If there is none, remove the other one too: flo setup then makes a new pair, and people must type each stored password again", private, public)
	}
	key, pub, err := secret.NewKey()
	if err != nil {
		return err
	}
	for _, f := range []file{{private, string(key), "root:flo-worker", 0o640}, {public, string(pub), "root:flo", 0o640}} {
		if _, err := h.write(f); err != nil {
			return err
		}
	}
	return nil
}

// rmemMax is where the kernel says how large a receive buffer may be.
const rmemMax = "/proc/sys/net/core/rmem_max"

// Buffer says whether the kernel allows the receive buffer of the options, and the command that raises it.
func (h *Host) Buffer(c *config.Config) (ok bool, command string) {
	want := c.Size("collector.receive_buffer")
	text, _ := h.Read(rmemMax)
	var have int64
	_, _ = fmt.Sscan(text, &have) // what cannot be read allows nothing
	return have >= want, fmt.Sprintf("sudo sysctl -w net.core.rmem_max=%d", want)
}

func (h *Host) buffer(ctx context.Context, c *config.Config) error {
	const path = "/etc/sysctl.d/60-flo.conf"
	_, err := h.write(file{path, fmt.Sprintf("# Written by flo setup: what the kernel may hold of the flows while flod restarts (collector.receive_buffer).\nnet.core.rmem_max = %d\n",
		c.Size("collector.receive_buffer")), "root:root", 0o644})
	if err != nil {
		return err
	}
	if ok, _ := h.Buffer(c); ok {
		return nil
	}
	_, _ = h.Run(ctx, "sysctl", "-q", "-p", path) // the next line looks at what it did
	if ok, command := h.Buffer(c); !ok {
		h.Out("NOTE: the kernel refuses a larger receive buffer here, as in a container. Run this on the host of the container, and write it to a file in /etc/sysctl.d there:\n  " + command)
	}
	return nil
}

const dropIn = "/etc/systemd/system/flo-listen.socket.d/flo.conf"

// Sockets brings the unit of the sockets to the options collector.listen and collector.receive_buffer. When it changed, the
// socket must start again, and flod with it.
func (h *Host) Sockets(ctx context.Context, c *config.Config) (changed bool, err error) {
	var b strings.Builder
	b.WriteString("# Written by flo from collector.listen and collector.receive_buffer. Change it with flo config edit.\n[Socket]\nListenDatagram=\n")
	for _, a := range c.List("collector.listen") {
		fmt.Fprintf(&b, "ListenDatagram=%s\n", a)
	}
	fmt.Fprintf(&b, "ReceiveBuffer=%d\n", c.Size("collector.receive_buffer"))
	changed, err = h.write(file{dropIn, b.String(), "root:root", 0o644})
	if err != nil || !changed {
		return changed, err
	}
	_, err = h.Run(ctx, "systemctl", "daemon-reload")
	return true, err
}

// RestartSockets opens the sockets again, for other addresses. Flows that arrive in between are lost, so nothing else does
// this. flod must stop first: systemd refuses to open a socket whose service runs.
func (h *Host) RestartSockets(ctx context.Context) error {
	for _, args := range [][]string{{"stop", "flo-listen.socket", "flod.service"}, {"start", "flo-listen.socket"}, {"start", "flod.service"}} {
		if _, err := h.Run(ctx, "systemctl", args...); err != nil {
			return err
		}
	}
	return nil
}

// Start turns flo on, now and after each start of the server, and waits until each service says that it works.
func (h *Host) Start(ctx context.Context) error {
	units := append([]string{"flo.target", "flo-listen.socket"}, Services...)
	if _, err := h.Run(ctx, "systemctl", append([]string{"enable", "-q"}, units...)...); err != nil {
		return err
	}
	for _, unit := range units[1:] {
		if _, err := h.Run(ctx, "systemctl", "start", unit); err != nil {
			return fmt.Errorf("%s does not start: journalctl -u %s says why: %w", unit, unit, err)
		}
	}
	_, err := h.Run(ctx, "systemctl", "start", "flo.target")
	return err
}

// Root refuses anybody else.
func Root() error {
	if os.Geteuid() != 0 {
		return errors.New("this needs root: put sudo before the command")
	}
	return nil
}

// Wait asks again until check gives nil, or the time is over.
func Wait(ctx context.Context, limit time.Duration, check func() error) error {
	end := time.Now().Add(limit)
	for {
		err := check()
		if err == nil || time.Now().After(end) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}
