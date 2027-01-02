package setup

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/config"
)

// machine is a made-up server: files in a folder, and commands that only answer.
type machine struct {
	*Host
	t       *testing.T
	ran     []string
	env     []string
	said    []string
	answers map[string]string // by the first words of a command
}

func newMachine(t *testing.T) *machine {
	t.Helper()
	m := &machine{t: t, answers: map[string]string{"pg_lsclusters": "19 main 5432 online postgres /var/lib/postgresql/19/main /log", "runuser": "1"}}
	m.Host = &Host{Root: t.TempDir(), Out: func(s string) { m.said = append(m.said, s) }, Do: func(_ context.Context, c *exec.Cmd) error {
		line := strings.Join(c.Args, " ")
		m.ran, m.env = append(m.ran, line), c.Env
		longest := ""
		for words := range m.answers {
			if strings.HasPrefix(line, words) && len(words) > len(longest) {
				longest = words
			}
		}
		if m.answers[longest] == "fails" {
			return errors.New("exit status 1")
		}
		_, err := io.WriteString(c.Stdout, m.answers[longest])
		return err
	}}
	for path, text := range map[string]string{Share + "/keys/postgresql.asc": "key P", Share + "/keys/clickhouse.asc": "key C", rmemMax: "134217728\n", "/etc/flo/config.toml": ""} {
		m.put(path, text)
	}
	return m
}

func (m *machine) put(path, text string) {
	m.t.Helper()
	to := filepath.Join(m.Root, path)
	if err := errors.Join(os.MkdirAll(filepath.Dir(to), 0o755), os.WriteFile(to, []byte(text), 0o600)); err != nil {
		m.t.Fatal(err)
	}
}

func (m *machine) text(path string) string {
	m.t.Helper()
	s, err := m.Read(path)
	if err != nil {
		m.t.Fatal(err)
	}
	return s
}

func (m *machine) commands(word string) (out []string) {
	for _, line := range m.ran {
		if strings.Contains(line, word) {
			out = append(out, line)
		}
	}
	return out
}

func options(t *testing.T, text string) *config.Config {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// installed makes dpkg-query say that both databases are there once apt-get has installed them.
func (m *machine) installs() {
	do := m.Do
	m.Do = func(ctx context.Context, c *exec.Cmd) error {
		if slices.Contains(c.Args, "install") {
			m.answers["dpkg-query -W -f=${db:Status-Status} ${Version} clickhouse-server"] = "installed 26.8.77.10"
			m.answers["dpkg-query -W -f=${db:Status-Status} ${Version} postgresql-19"] = "installed 19.0-2"
		}
		return do(ctx, c)
	}
}

func TestASecondRunChangesNothing(t *testing.T) {
	t.Parallel()
	m, c := newMachine(t), options(t, "")
	m.installs()
	if err := m.Prepare(t.Context(), "/etc/flo", c); err != nil {
		t.Fatal(err)
	}
	if len(m.commands("apt-get install")) != 1 || len(m.commands("restart clickhouse-server")) != 1 {
		t.Errorf("the first run ran %q", m.ran)
	}
	password, key := m.text("/etc/flo/clickhouse.password"), m.text("/etc/flo/worker.key")
	if len(password) < 40 || password == m.text("/etc/flo/clickhouse-read.password") || key == "" {
		t.Errorf("the passwords are %q and %q", password, m.text("/etc/flo/clickhouse-read.password"))
	}
	if mode, err := m.Mode("/etc/clickhouse-server/users.d/flo.xml"); err != nil || mode.Perm() != 0o400 {
		t.Errorf("the users of ClickHouse have the mode %v (%v)", mode, err)
	}
	m.ran, m.said = nil, nil
	if err := m.Prepare(t.Context(), "/etc/flo", c); err != nil {
		t.Fatal(err)
	}
	if len(m.said) > 0 || len(m.commands("apt-get")) > 0 || len(m.commands("restart")) > 0 {
		t.Errorf("the second run said %q and ran %q", m.said, m.ran)
	}
	if m.text("/etc/flo/clickhouse.password") != password || m.text("/etc/flo/worker.key") != key {
		t.Error("the second run made new passwords or keys")
	}
}

func TestOneKeyOfThePairIsGone(t *testing.T) {
	t.Parallel()
	m := newMachine(t)
	m.put("/etc/flo/worker.pub", "public")
	if err := m.keys(options(t, "")); err == nil || m.Exists("/etc/flo/worker.key") {
		t.Errorf("a new key was made beside the old one (%v): it opens no stored secret", err)
	}
}

func TestTheRepositoryOfTheSite(t *testing.T) {
	t.Parallel()
	const line = "Types: deb\nURIs: https://mirror.example.com/pg\nSuites: resolute-pgdg\n"
	for name, c := range map[string]struct {
		path, text string
		uses       bool
	}{
		"deb822":      {"/etc/apt/sources.list.d/pgdg.sources", line, true},
		"one line":    {"/etc/apt/sources.list.d/site.list", "deb https://mirror.example.com/pg resolute-pgdg main\n", true},
		"in the list": {"/etc/apt/sources.list", "deb https://mirror.example.com/pg resolute-pgdg main\n", true},
		"disabled":    {"/etc/apt/sources.list.d/pgdg.sources", line + "Enabled: no\n", false},
		"a comment":   {"/etc/apt/sources.list.d/site.list", "# deb https://mirror.example.com/pg resolute-pgdg main\n", false},
		"another one": {"/etc/apt/sources.list.d/site.list", "deb https://mirror.example.com/ubuntu resolute main\n", false},
	} {
		m := newMachine(t)
		m.put(c.path, c.text)
		files, err := m.aptFiles()
		if err != nil {
			t.Fatal(err)
		}
		adds := slices.ContainsFunc(files, func(f file) bool { return f.path == "/etc/apt/sources.list.d/flo-postgresql.sources" })
		if adds == c.uses {
			t.Errorf("%s: flo adds its own line: %v", name, adds)
		}
	}
}

func TestTheSettingsOfClickHouse(t *testing.T) {
	t.Parallel()
	server := clickhouseServer(9100)
	users := clickhouseUsers(options(t, ""), "secret-one", "secret-two")
	for name, text := range map[string]string{"config.d": server, "users.d": users} {
		d := xml.NewDecoder(strings.NewReader(text))
		for {
			if _, err := d.Token(); errors.Is(err, io.EOF) {
				break
			} else if err != nil {
				t.Fatalf("%s: %v\n%s", name, err, text)
			}
		}
	}
	if !strings.Contains(server, "<tcp_port>9100</tcp_port>") || !strings.Contains(users, `<default remove="remove"/>`) || strings.Contains(users, "secret-") {
		t.Errorf("%s\n%s", server, users)
	}
	_, reader, _ := strings.Cut(users, "<flo_read>\n") // the user, and not the profile
	if !strings.Contains(reader, "GRANT SELECT ON flo.*") || strings.Contains(reader, "ALL") || strings.Count(reader, "system.") != 1 || !strings.Contains(reader, "<query>GRANT SELECT ON system.parts</query>") || !strings.Contains(reader, "<profile>flo_read</profile>") {
		t.Errorf("the reader may do more than read:\n%s", reader)
	}
}

func TestACommandHasNoVariablesOfThePerson(t *testing.T) {
	t.Setenv("CLICKHOUSE_USER", "jsmith")
	m := newMachine(t)
	if _, err := m.Run(t.Context(), "apt-get", "update"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(m.env, " "), "CLICKHOUSE") || len(m.env) == 0 {
		t.Errorf("apt gets %q: the package of ClickHouse would give its files to jsmith", m.env)
	}
}

func TestAnErrorSaysWhatTheCommandSaid(t *testing.T) {
	t.Parallel()
	h := &Host{Do: func(_ context.Context, c *exec.Cmd) error {
		_, _ = io.WriteString(c.Stderr, strings.Repeat("a line\n", 50)+"E: no space left\n")
		return errors.New("exit status 100")
	}}
	_, err := h.Run(t.Context(), "apt-get", "update")
	if err == nil || !strings.Contains(err.Error(), "no space left") || strings.Count(err.Error(), "a line") > 7 {
		t.Errorf("%v", err)
	}
}

func TestAnotherPortOfPostgres(t *testing.T) {
	t.Parallel()
	m := newMachine(t)
	m.answers["pg_lsclusters"] = "18 main 5432 online\n19 main 5433 online postgres"
	m.put("/etc/flo/config.toml", "[time]\nzone = \"Europe/Berlin\"\n")
	if err := m.settingsDatabase(t.Context(), "/etc/flo", options(t, "")); err != nil {
		t.Fatal(err)
	}
	c := options(t, m.text("/etc/flo/config.toml"))
	if !strings.Contains(c.Text("postgres.connection"), "port=5433") || c.Text("time.zone") != "Europe/Berlin" {
		t.Errorf("the file is\n%s", m.text("/etc/flo/config.toml"))
	}
	before := m.text("/etc/flo/config.toml")
	if err := m.settingsDatabase(t.Context(), "/etc/flo", c); err != nil || m.text("/etc/flo/config.toml") != before {
		t.Errorf("a second run changed the file (%v):\n%s", err, m.text("/etc/flo/config.toml"))
	}
	own := options(t, "[postgres]\nconnection = \"host=/var/run/postgresql port=5440 dbname=flo\"\n")
	if err := m.settingsDatabase(t.Context(), "/etc/flo", own); err == nil || !strings.Contains(err.Error(), "5433") {
		t.Errorf("a person wrote another port, and the error is %v", err)
	}
}

func TestTheProcessor(t *testing.T) {
	t.Parallel()
	const all = "processor\t: 0\nflags\t\t: fpu avx avx2 bmi1 bmi2 f16c fma movbe\nbugs\t\t: x\n"
	if missing := LacksV3(all); len(missing) > 0 {
		t.Errorf("lacks %q", missing)
	}
	if missing := LacksV3(strings.Replace(all, "avx2 ", "", 1)); !slices.Equal(missing, []string{"avx2"}) {
		t.Errorf("lacks %q, want avx2", missing)
	}
	if missing := LacksV3(""); len(missing) != len(levelV3) {
		t.Errorf("an empty file lacks %q", missing)
	}
}

func TestAProxyAmongTheTrustedSources(t *testing.T) {
	t.Parallel()
	for text, bad := range map[string]bool{
		"": false,
		"trusted_sources = [\"192.0.2.0/24\", \"2001:db8:42::/48\"]": false,
		"trusted_sources = [\"127.0.0.0/8\"]":                        true,
		"trusted_sources = [\"127.0.0.1/32\"]":                       true,
		"trusted_sources = [\"::/0\"]":                               true,
	} {
		if err := TrustedProxies(options(t, "[auth]\n"+text+"\n")); (err != nil) != bad {
			t.Errorf("%s: %v", text, err)
		}
	}
}

func TestPagesThatOthersReachWithoutTLS(t *testing.T) {
	t.Parallel()
	for text, open := range map[string]bool{
		"":                             false,
		"listen = \"[::1]:8480\"":      false,
		"listen = \"0.0.0.0:8480\"":    true,
		"listen = \"[::]:8480\"":       true,
		"listen = \"192.0.2.10:8480\"": true,
		"listen = \"192.0.2.10:8480\"\ntrusted_proxies = [\"192.0.2.20/32\"]": false, // the guide says how
	} {
		if err := OpenPages(options(t, "[api]\n"+text+"\n")); (err != nil) != open {
			t.Errorf("%s: %v", text, err)
		}
	}
}

func TestSetupRepairsAServerWithALittleSpace(t *testing.T) { // alone: it changes a variable of the package
	old := smallestDisk
	smallestDisk = 1 << 62
	defer func() { smallestDisk = old }()
	m, c := newMachine(t), options(t, "[clickhouse]\naddress = \"127.0.0.1:1\"\n")
	m.put("/etc/os-release", "ID=ubuntu\nVERSION_ID=\"26.04\"\n")
	m.put("/proc/cpuinfo", "flags\t: "+strings.Join(levelV3, " ")+"\n")
	m.put("/var/lib/x", "")
	if err := m.Check(t.Context(), c); err == nil || !strings.Contains(err.Error(), "to begin") {
		t.Errorf("a new server with too little space gives %v", err)
	}
	m.installs()
	if _, err := m.Run(t.Context(), "apt-get", "install"); err != nil {
		t.Fatal(err)
	}
	if err := m.Check(t.Context(), c); err != nil && strings.Contains(err.Error(), "to begin") {
		t.Errorf("a server that runs is refused: %v", err)
	}
}

func TestTheBufferIsNeverLowered(t *testing.T) {
	t.Parallel()
	for have, want := range map[string]string{"4194304\n": "134217728", "134217728\n": "134217728", "268435456\n": "268435456"} {
		m := newMachine(t)
		m.put(rmemMax, have)
		if err := m.buffer(t.Context(), options(t, "")); err != nil {
			t.Fatal(err)
		}
		if text := m.text("/etc/sysctl.d/60-flo.conf"); !strings.HasSuffix(text, "= "+want+"\n") {
			t.Errorf("the kernel allows %s, and after the next start it allows\n%s", have, text)
		}
	}
}

// runuser starts a program of its own. A command that is stopped must take it along: else flo waits for the output of both.
func TestAStopReachesTheProgramWithin(t *testing.T) {
	t.Parallel()
	ctx, stop := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer stop()
	begin := time.Now()
	_, err := This(nil).Run(ctx, "sh", "-c", `trap 'kill $!; exit 1' TERM; sleep 20 & wait`)
	if took := time.Since(begin); err == nil || took > 4*time.Second {
		t.Errorf("it ended after %s with %v", took, err)
	}
}
