package doctor

import (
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
	"slices"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robert-patrick-texas/flo"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/client"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/setup"
)

// flod is a collector that only says how it is.
type flod struct {
	control.Collector
	status control.Status
	err    error
}

func (f *flod) Status(context.Context) (*control.Status, error) { return &f.status, f.err }

// patient is a made-up server that is well. A test breaks one thing of it.
type patient struct {
	*Server
	t       *testing.T
	flod    *flod
	api     apitypes.Status
	demo    bool
	answers map[string]string // by the first words of a command. "fails" is an error
}

func newPatient(t *testing.T) *patient {
	t.Helper()
	p := &patient{t: t, flod: &flod{status: control.Status{Version: flo.Version(), Listen: []string{"[::]:4739", "[::]:2055"},
		Last: model.CollectorMinute{Time: 1, Packets: 100, Records: 2000}, Spool: control.SpoolStatus{Bytes: 1, Limit: 100}}},
		api: apitypes.Status{RoutersReporting: 3, RoutersExpected: 3, Faults: []string{}},
		answers: map[string]string{
			"systemctl show":                     "ActiveState=active\nSubState=running\nResult=success\nUnitFileState=enabled",
			"systemctl is-active":                "active",
			"systemd-detect-virt":                "none",
			"timedatectl":                        "yes",
			"dpkg-query":                         "installed 26.8.77.10",
			"apt-cache policy":                   "Package files:\n 500 https://packages.clickhouse.com/deb stable/main amd64 Packages\n     release o=ClickHouse,n=stable,c=main,b=amd64\n 500 https://apt.postgresql.org/pub/repos/apt resolute-pgdg/main amd64 Packages\n     release o=apt.postgresql.org,a=resolute-pgdg,n=resolute-pgdg,l=x,c=main,b=amd64\n",
			"apt-cache policy clickhouse-server": "clickhouse-server:\n  Installed: 26.8.77.10\n  Candidate: 26.8.77.10\n",
			"apt-config dump":                    "APT::Periodic::Unattended-Upgrade \"1\";\nUnattended-Upgrade::Origins-Pattern:: \"origin=apt.postgresql.org,codename=x-pgdg\";\nUnattended-Upgrade::Origins-Pattern:: \"origin=ClickHouse\";\n",
			"dpkg --verify":                      "",
			"apt-mark showhold":                  "",
		}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.String() == "/api/v1/version" {
			_ = apitypes.Write(w, &apitypes.Version{Demo: p.demo})
			return
		}
		if r.URL.String() != "/api/v1/status?network=own" {
			t.Errorf("doctor asks %s, and the demo could answer", r.URL)
		}
		_ = apitypes.Write(w, &p.api)
	}))
	t.Cleanup(server.Close)
	c, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p.Server = &Server{Host: &setup.Host{Root: t.TempDir(), Out: func(string) {}, Do: p.do}, Dir: "/etc/flo", Config: c, Collector: p.flod,
		API: client.Server(server.URL, ""), Now: time.Date(2026, 12, 27, 3, 0, 0, 0, time.UTC)}
	p.put("/var/lib/dpkg/info/clickhouse-server.list", p.Now.Add(-day))
	p.put("/var/lib/apt/periodic/unattended-upgrades-stamp", p.Now.Add(-day))
	p.put("/etc/apt/apt.conf.d/52flo-unattended-upgrades", p.Now.Add(-90*day))
	for _, f := range []string{"clickhouse.password", "clickhouse-read.password", "worker.key", "worker.pub"} {
		p.put("/etc/flo/"+f, p.Now)
	}
	return p
}

func (p *patient) do(_ context.Context, c *exec.Cmd) error {
	line, longest := strings.Join(c.Args, " "), ""
	for words := range p.answers {
		if strings.HasPrefix(line, words) && len(words) > len(longest) {
			longest = words
		}
	}
	answer := p.answers[longest]
	if answer == "fails" {
		return errors.New("exit status 1")
	}
	_, err := io.WriteString(c.Stdout, answer+"\n")
	if strings.HasPrefix(line, "systemd-detect-virt") && answer == "none" || strings.HasPrefix(line, "dpkg --verify") && answer != "" {
		return errors.New("exit status 1") // as they do, and the answer counts all the same
	}
	return err
}

func (p *patient) put(path string, changed time.Time) {
	p.t.Helper()
	to := filepath.Join(p.Host.Root, path)
	if err := errors.Join(os.MkdirAll(filepath.Dir(to), 0o755), os.WriteFile(to, nil, 0o600), os.Chtimes(to, changed, changed)); err != nil {
		p.t.Fatal(err)
	}
}

func (p *patient) options(text string) {
	p.t.Helper()
	dir := p.t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(text), 0o600); err != nil {
		p.t.Fatal(err)
	}
	p.Config, p.Broken = config.Load(dir)
	if p.Broken != nil {
		p.Config = nil
	}
}

func (p *patient) look() []Finding {
	out := p.Quick(p.t.Context())
	if p.Config != nil {
		out = append(out, p.run(p.t.Context(), secrets, nightlyUpdates)...)
	}
	return out
}

func TestAServerThatIsWell(t *testing.T) {
	for _, f := range newPatient(t).look() {
		if f.State != OK {
			t.Errorf("%+v", f)
		}
	}
}

// causes are what can break, and what doctor must then say.
var causes = map[string]struct {
	breaks func(*patient)
	state  State
	says   string
}{
	"a mistake in the settings": {func(p *patient) { p.options("[spool]\nmax_size = 1\n") }, Fault, "config.toml:2: spool.max_size"},
	"a proxy that is trusted":   {func(p *patient) { p.options("[auth]\ntrusted_sources = [\"127.0.0.1/32\"]\n") }, Fault, "auth.trusted_sources holds"},
	"the clock of tests": {func(p *patient) {
		p.options("[collector]\nclock = \"traffic\"\n")
		p.flod.status.Clock = "traffic"
	}, Fault, "collector.clock"},
	"a service that fails": {func(p *patient) {
		p.answers["systemctl show -p ActiveState,SubState,Result,UnitFileState flod.service"] = "ActiveState=activating\nSubState=auto-restart\nResult=exit-code"
	}, Fault, "flod.service is failing"},
	"a service that was stopped": {func(p *patient) {
		p.answers["systemctl show -p ActiveState,SubState,Result,UnitFileState flo-api.service"] = "ActiveState=inactive"
	}, Fault, "flo-api.service is inactive"},
	"systemd that says nothing":  {func(p *patient) { p.answers["systemctl show"] = "fails" }, Unknown, "systemd does not say"},
	"flod that does not answer":  {func(p *patient) { p.flod.err = errors.New("the collector does not answer") }, Fault, "does not answer"},
	"an older flod that runs on": {func(p *patient) { p.flod.status.Version = "0.0.1" }, Warning, "flod 0.0.1 runs"},
	"a fault that flod names":    {func(p *patient) { p.flod.status.Faults = []string{"the kernel dropped 5 packets"} }, Warning, "dropped 5"},
	"no packets":                 {func(p *patient) { p.flod.status.Last = model.CollectorMinute{Time: 1} }, Warning, "No packet came"},
	"only unknown senders":       {func(p *patient) { p.flod.status.Last = model.CollectorMinute{Time: 1, Unknown: 60} }, Warning, "not registered"},
	"a spool that fills":         {func(p *patient) { p.flod.status.Spool.Bytes = 60 }, Warning, "60% full"},
	"a spool behind a rebuild": {func(p *patient) {
		p.flod.status.Spool.Bytes, p.flod.status.Spool.Hold = 60, &control.Hold{Ends: time.Date(2026, 12, 26, 15, 4, 0, 0, time.UTC)}
	}, Warning, "A correction of stored flows holds the delivery until 15:04 UTC"},
	"a spool that is nearly full": {func(p *patient) { p.flod.status.Spool.Bytes = 95 }, Fault, "new flows are lost"},
	"flows that wait for long":    {func(p *patient) { p.flod.status.Spool.Records, p.flod.status.Spool.Oldest = 5, p.Now.Add(-time.Hour) }, Warning, "holds 5 flows"},
	"an API that is away":         {func(p *patient) { p.API = client.Socket("/nowhere/api.sock") }, Fault, "flo-api does not answer"},
	"a silent router":             {func(p *patient) { p.api.Faults = []string{"s14-wan-r01 is silent"} }, Warning, "s14-wan-r01"},
	"an open alert":               {func(p *patient) { p.api.AlertsOpen = 1 }, Warning, "1 open alert."},
	"no interface with a role":    {func(p *patient) { p.api.RecordsPerSecond, p.api.CoverageHour = 80, new(0.0) }, Warning, "none of the past hour counts"},
	"a disk that fills":           {func(p *patient) { p.api.DiskDaysLeft = new(6.0) }, Warning, "full in 6 days"},
	"a disk that is nearly full":  {func(p *patient) { p.api.DiskDaysLeft = new(0.4) }, Warning, "full in <1 day"},
	"the end of the line": {func(p *patient) {
		p.Now = time.Date(2027, 7, 15, 0, 0, 0, 0, time.UTC)
		p.put("/var/lib/dpkg/info/clickhouse-server.list", p.Now)
		p.put("/var/lib/apt/periodic/unattended-upgrades-stamp", p.Now)
	}, Warning, "no more fixes"},
	"no patch for a month":       {func(p *patient) { p.put("/var/lib/dpkg/info/clickhouse-server.list", p.Now.Add(-31*day)) }, Warning, "No patch of ClickHouse"},
	"a restart that waits":       {func(p *patient) { p.put("/run/reboot-required", p.Now) }, Warning, "waits for a restart"},
	"a clock that nobody sets":   {func(p *patient) { p.answers["timedatectl"] = "no" }, Warning, "not synchronized"},
	"a clock that nobody knows":  {func(p *patient) { p.answers["timedatectl"] = "fails" }, Unknown, "clock"},
	"a key that everybody reads": {func(p *patient) { _ = os.Chmod(filepath.Join(p.Host.Root, "/etc/flo/worker.key"), 0o644) }, Fault, "Everybody"},
	"a password that is gone":    {func(p *patient) { _ = os.Remove(filepath.Join(p.Host.Root, "/etc/flo/clickhouse.password")) }, Fault, "clickhouse.password_file"},
	"a pin that is gone":         {func(p *patient) { p.answers["apt-cache policy clickhouse-server"] = "  Candidate: 26.12.8.12\n" }, Fault, "would install ClickHouse 26.12.8.12"},
	"a repository that is gone":  {func(p *patient) { p.answers["apt-cache policy clickhouse-server"] = "" }, Fault, "(none)"},
	"a mirror with another name": {func(p *patient) {
		p.answers["apt-cache policy"] = strings.ReplaceAll(p.answers["apt-cache policy"], "o=ClickHouse", "o=Mirror")
	}, Fault, "calls itself ClickHouse"},
	"a file that flod cannot read": {func(p *patient) {
		p.put("/etc/flo/config.toml", p.Now)
		p.answers["runuser -u flo-collector"] = "/etc/flo/config.toml"
	}, Fault, "flod cannot read /etc/flo/config.toml"},
	"other addresses than the options": {func(p *patient) { p.flod.status.Listen = []string{"[::]:2055"} }, Fault, "collector.listen says [::]:2055 and [::]:4739"},
	"a proxy password that everybody reads": {func(p *patient) {
		p.options("[network]\nproxy_password_file = \"/etc/flo/proxy.password\"\n")
		p.put("/etc/flo/proxy.password", p.Now)
		_ = os.Chmod(filepath.Join(p.Host.Root, "/etc/flo/proxy.password"), 0o644)
	}, Fault, "can read /etc/flo/proxy.password"},
	"a list without PostgreSQL": {func(p *patient) {
		p.answers["apt-config dump"] = strings.ReplaceAll(p.answers["apt-config dump"], "-pgdg", "")
	}, Fault, "fixes of PostgreSQL"},
	"updates that are off":   {func(p *patient) { p.answers["apt-config dump"] += "APT::Periodic::Enable \"0\";\n" }, Fault, "are off"},
	"restarts by themselves": {func(p *patient) { p.answers["apt-config dump"] += "Unattended-Upgrade::Automatic-Reboot \"true\";\n" }, Warning, "restarts this server by itself"},
	"no night for days":      {func(p *patient) { p.put("/var/lib/apt/periodic/unattended-upgrades-stamp", p.Now.Add(-4*day)) }, Fault, "No nightly update ran since 2026-12-22"},
	"an edit of config.xml":  {func(p *patient) { p.answers["dpkg --verify"] = "??5?????? c /etc/clickhouse-server/config.xml" }, Fault, "edited /etc/clickhouse-server/config.xml"},
	"a package that is held": {func(p *patient) { p.answers["apt-mark showhold"] = "clickhouse-server\nvim" }, Warning, "clickhouse-server is held"},
}

func TestEachThingThatBreaks(t *testing.T) {
	for name, c := range causes {
		p := newPatient(t)
		c.breaks(p)
		found := 0
		for _, f := range p.look() {
			if f.State != OK {
				found++
			}
			if f.State == c.state && strings.Contains(f.Text, c.says) {
				found += 100
			}
		}
		if found < 100 {
			t.Errorf("%s: no %s says %q: %+v", name, c.state, c.says, p.look())
		} else if found > 103 {
			t.Errorf("%s: %d findings for one cause", name, found-100)
		}
	}
}

// A registered router and an unknown sender can send the same number of packets: the flows of the router are kept.
func TestAnUnknownSenderBesideARouter(t *testing.T) {
	p := newPatient(t)
	p.flod.status.Last.Unknown = p.flod.status.Last.Packets
	if f := collector(t.Context(), p.Server); f[0].State != OK || !strings.Contains(f[0].Text, "2,000 flow records came") {
		t.Errorf("%+v", f)
	}
}

// One thing that is wrong stands in the line once.
func TestTheClockOfTestsIsOneFinding(t *testing.T) {
	p := newPatient(t)
	p.options("[collector]\nclock = \"traffic\"\n")
	p.flod.status.Clock = "traffic"
	if n := strings.Count(fmt.Sprint(p.look()), "is \"traffic\""); n != 1 {
		t.Errorf("%d findings: %+v", n, p.look())
	}
}

func TestTheClockOfAContainer(t *testing.T) {
	p := newPatient(t)
	p.answers["systemd-detect-virt"], p.answers["timedatectl"] = "lxc", "no"
	if f := clock(t.Context(), p.Server); f[0].State != OK {
		t.Errorf("a container cannot set its clock, and doctor says %+v", f)
	}
}

func TestTheOptionsAreWrongAndFlowsStillCome(t *testing.T) {
	p := newPatient(t)
	p.options("[spool]\nmax_size = 1\n")
	text, err := json.Marshal(p.All(t.Context()))
	if err != nil || !strings.Contains(string(text), "2,000 flow records came") {
		t.Errorf("nobody says whether flows still come: %s (%v)", text, err)
	}
}

// flo setup makes no new key beside the other one of the pair, so doctor must not send anybody there.
func TestAdviceForALostKey(t *testing.T) {
	p := newPatient(t)
	if err := os.Remove(filepath.Join(p.Host.Root, "/etc/flo/worker.key")); err != nil {
		t.Fatal(err)
	}
	if f := secrets(t.Context(), p.Server); len(f) != 1 || !strings.Contains(f[0].Next, "remove the other file of the pair") {
		t.Errorf("%+v", f)
	}
}

// PostgreSQL that hangs is what people ask the doctor about, so it must not hang too.
func TestASettingsDatabaseThatHangs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &setup.Host{Do: func(ctx context.Context, c *exec.Cmd) error {
			if c.Args[0] == "pg_lsclusters" {
				_, err := io.WriteString(c.Stdout, "19 main 5432 online")
				return err
			}
			<-ctx.Done()
			return ctx.Err()
		}}
		begin := time.Now()
		got := settingsDatabase(t.Context(), &Server{Host: h})
		if took := time.Since(begin); took > 15*time.Second || got[0].State != Fault || !strings.Contains(got[0].Text, "hangs") || strings.Contains(got[0].Next, "setup") {
			t.Errorf("after %s it says %+v", took, got)
		}
	})
}

// One full disk with five folders is one finding, and flo-api says it too. Else it fills the line of flo check health alone.
func TestAFullDiskIsOneFinding(t *testing.T) {
	statfs = func(path string, d *syscall.Statfs_t) error {
		*d = syscall.Statfs_t{Blocks: 100, Bavail: 1}
		if strings.HasSuffix(path, "/postgresql") {
			d.Fsid.X__val[0], d.Bavail = 1, 10
		}
		return nil
	}
	t.Cleanup(func() { statfs = syscall.Statfs })
	p := newPatient(t)
	p.api.Faults = append(FullDisks(p.Config), "s14-wan-r01 is silent.")
	var got []string
	for _, f := range p.Quick(t.Context()) {
		if f.State != OK {
			got = append(got, f.Check+" "+f.Text)
		}
	}
	want := []string{"flo-api s14-wan-r01 is silent.", "disk The disk of /var/lib/flo/spool, /var/lib/clickhouse, /var/lib/flo/published, /var/lib/flo/export is 99% full. Flows can wait, or get lost.", "disk The disk of /var/lib/postgresql is 90% full."}
	if !slices.Equal(got, want) {
		t.Errorf("doctor says %q", got)
	}
}

// Flows do not use the disk of PostgreSQL.
func TestTheFullDiskOfPostgreSQL(t *testing.T) {
	statfs = func(path string, d *syscall.Statfs_t) error {
		*d = syscall.Statfs_t{Blocks: 100, Bavail: 50}
		if strings.HasSuffix(path, "/postgresql") {
			d.Fsid.X__val[0], d.Bavail = 1, 0
		}
		return nil
	}
	t.Cleanup(func() { statfs = syscall.Statfs })
	if got := FullDisks(newPatient(t).Config); len(got) != 1 || !strings.Contains(got[0], "/var/lib/postgresql is 100% full. No change") || strings.Contains(got[0], "Flows") {
		t.Errorf("%q", got)
	}
}

// Before flo setup has ended, no service is turned on: to start each one by hand would leave the rest undone.
func TestASetupThatDidNotEnd(t *testing.T) {
	p := newPatient(t)
	p.answers["systemctl show"] = "ActiveState=inactive\nUnitFileState=disabled"
	if f := services(t.Context(), p.Server); f[0].Next != "sudo flo setup" {
		t.Errorf("%+v", f[0])
	}
}

func TestNoCredentialForSNMP(t *testing.T) {
	p := newPatient(t)
	p.answers["pg_lsclusters"] = "19 main 5432 online"
	for answer, want := range map[string]int{"0": 0, "3": 1, "fails": 0} {
		p.answers["runuser -u postgres"] = answer
		if f := credential(t.Context(), p.Server); len(f) != want {
			t.Errorf("%s routers: %+v", answer, f)
		}
	}
}

func TestTheDemoIsNamed(t *testing.T) {
	p := newPatient(t)
	p.answers["pg_lsclusters"], p.answers["runuser -u postgres"] = "19 main 5432 online", "0"
	if f := demoNetwork(t.Context(), p.Server); f != nil {
		t.Errorf("without a demo: %+v", f)
	}
	p.answers["runuser -u postgres"] = "1"
	if f := demoNetwork(t.Context(), p.Server); len(f) != 1 || !strings.Contains(f[0].Next, "flo demo remove") {
		t.Errorf("one that nobody sees: %+v", f)
	}
	p.demo = true
	if f := demoNetwork(t.Context(), p.Server); len(f) != 1 || f[0].Next != "sudo flo demo off" {
		t.Errorf("one that everybody sees: %+v", f)
	}
}

func TestPagesWithoutTLS(t *testing.T) {
	p := newPatient(t)
	if f := pages(t.Context(), p.Server); f[0].State != OK {
		t.Errorf("%+v", f)
	}
	p.options("[api]\nlisten = \"0.0.0.0:8480\"\n")
	if f := pages(t.Context(), p.Server); f[0].State != Warning {
		t.Errorf("%+v", f)
	}
}

// The page Admin marks a disk from 85% on.
func TestAFullDisk(t *testing.T) {
	for percent, want := range map[uint64]State{84: OK, 85: Warning, 96: Warning, 97: Fault} {
		if got := diskState(percent); got != want {
			t.Errorf("%d%% is %s, want %s", percent, got, want)
		}
	}
}
