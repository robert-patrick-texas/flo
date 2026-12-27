package setup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/robert-patrick-texas/flo/contract"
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

// smallestDisk is what the databases and the first days of flows need. A test asks for more than there is.
var smallestDisk uint64 = 20 << 30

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
	if h.Package(ctx, "clickhouse-server") == "" { // later the flows fill it, and setup must still repair the server
		if err := h.space(); err != nil {
			errs = append(errs, err)
		}
	}
	at, err := local(c)
	if err != nil {
		errs = append(errs, err)
	} else if !h.Active(ctx, "clickhouse-server") && taken(at) {
		errs = append(errs, fmt.Errorf("another program listens on %s, where the flow database belongs: ss -ltnp shows it. Stop it, or give flo another port with flo config edit:\n  [clickhouse]\n  address = \"127.0.0.1:9100\"", at))
	}
	return errors.Join(errs...)
}

// space looks at the disk where the flow database will be: it may have one of its own already.
func (h *Host) space() error {
	dir := "/var/lib/clickhouse"
	if !h.Exists(dir) {
		dir = "/var/lib"
	}
	var disk syscall.Statfs_t
	if err := syscall.Statfs(h.path(dir), &disk); err != nil {
		return err
	}
	if free := disk.Bavail * uint64(disk.Bsize); free < smallestDisk {
		return fmt.Errorf("%s has %d GB free, and flo needs %d GB to begin", dir, free>>30, smallestDisk>>30)
	}
	return nil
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

// NotHere finds an address for flows that this server does not have. The sockets open all the same (FreeBind), and no flow can come.
func NotHere(c *config.Config) error {
	for _, listen := range c.List("collector.listen") {
		at := netip.MustParseAddrPort(listen).Addr()
		socket, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.AddrPortFrom(at, 0))) // the kernel knows its routes too
		if errors.Is(err, syscall.EADDRNOTAVAIL) {
			return fmt.Errorf("collector.listen has %s, and this server does not have the address %s: no flow can arrive there", listen, at)
		}
		if err == nil {
			_ = socket.Close() // nothing was sent
		}
	}
	return nil
}

// Behind says that a newer flo has changed the settings database, and an older one was installed over it. changes is how many are in it.
func Behind(changes string) string {
	files, _ := fs.Glob(contract.Postgres, "postgres/*.sql") // the pattern is right
	if n, err := strconv.Atoi(changes); err != nil || n <= len(files) {
		return ""
	}
	return fmt.Sprintf("This flo is older than its settings database, which has %s changes of the tables. This release knows %d.", changes, len(files))
}

// GoBack is what to do then.
const GoBack = "Put back the backup from before the newer release: sudo flo restore FILE. Or install the newer release again."

// OpenPages finds pages that other computers reach without TLS. Whoever names a proxy on another server knows it: the guide says how.
func OpenPages(c *config.Config) error {
	address := c.Text("api.listen")
	for _, proxy := range c.List("api.trusted_proxies") {
		if !netip.MustParsePrefix(proxy).Addr().IsLoopback() {
			return nil
		}
	}
	if netip.MustParseAddrPort(address).Addr().IsLoopback() {
		return nil
	}
	return fmt.Errorf("api.listen is %s, so other computers reach the pages without TLS, and everyone on the way can read the passwords. Take 127.0.0.1, with a proxy for TLS on this server. For a proxy on another server, name it in api.trusted_proxies, and let only the proxy reach this port", address)
}

// Prepare does all but the first admin and the start. dir is the folder of config.toml.
func (h *Host) Prepare(ctx context.Context, dir string, c *config.Config) error {
	for _, step := range []func() error{
		func() error { return h.keys(c) },
		func() error { return h.buffer(ctx, c) },
		func() error { return h.install(ctx, c) },
		func() error { return h.Databases(ctx, dir, c) },
		func() error { return h.Folders(ctx, c) },
		func() error { _, err := h.OpenSockets(ctx, c); return err },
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
	return h.allowed() >= want, fmt.Sprintf("sudo sysctl -w net.core.rmem_max=%d", want)
}

// allowed is the largest buffer that the kernel gives now. What cannot be read allows nothing.
func (h *Host) allowed() (n int64) {
	text, _ := h.Read(rmemMax)
	_, _ = fmt.Sscan(text, &n)
	return n
}

func (h *Host) buffer(ctx context.Context, c *config.Config) error {
	const path = "/etc/sysctl.d/60-flo.conf"
	// Never less than now: this file may win over another one that asks for more.
	_, err := h.write(file{path, fmt.Sprintf("# Written by flo setup: what the kernel may hold of the flows while flod restarts (collector.receive_buffer).\nnet.core.rmem_max = %d\n",
		max(c.Size("collector.receive_buffer"), h.allowed())), "root:root", 0o644})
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
