package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/secret"
)

// unpacked is a backup in a folder, with the names in it.
func unpacked(t *testing.T, files map[string]string) (dir string, names map[string]string) {
	t.Helper()
	dir, names = t.TempDir(), map[string]string{}
	for name, text := range files {
		to := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(to, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		names[name] = ""
	}
	return dir, names
}

// The server of the backup had PostgreSQL on another port. flo setup wrote that in its settings, or a person did.
func TestABackupGetsThePortOfThisServer(t *testing.T) {
	const usual, other = "19 main 5432 online", "19 main 5433 online"
	for name, c := range map[string]struct{ files, here, want string }{
		"another one there":      {connectionTable("5433"), usual, "port=5432 dbname=flo"},
		"another one here":       {"[time]\nzone = \"Europe/Berlin\"\n", other, "port=5433 dbname=flo"},
		"an address":             {"[postgres]\nconnection = \"postgres:///flo?host=/var/run/postgresql&port=5433\"\n", usual, "&port=5432"},
		"the same":               {connectionTable("5433"), other, "port=5433 dbname=flo"},
		"no port in the line":    {"[postgres]\nconnection = \"host=/var/run/postgresql dbname=flo\"\n", other, "port=5433 host=/var/run/postgresql dbname=flo"},
		"the default everywhere": {"", usual, "host=/var/run/postgresql dbname=flo"},
	} {
		m := newMachine(t)
		m.answers["pg_lsclusters"] = c.here
		dir, names := unpacked(t, map[string]string{"config/config.toml": "", "config/conf.d/50-site.toml": c.files})
		got, err := m.Fit(t.Context(), dir, names)
		if err != nil || !strings.Contains(got.Text("postgres.connection"), c.want) {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
	m := newMachine(t)
	m.answers["pg_lsclusters"] = other
	dir, names := unpacked(t, map[string]string{"config/config.toml": "[postgres]\nconnection = \"postgres:///flo?host=/var/run/postgresql\"\n"})
	if _, err := m.Fit(t.Context(), dir, names); err == nil || !strings.Contains(err.Error(), "5433") {
		t.Errorf("a line that flo cannot change gives %v", err)
	}
	dir, names = unpacked(t, map[string]string{"config/config.toml": "[clickhouse]\naddress = \"192.0.2.1:9000\"\n"})
	if _, err := m.Fit(t.Context(), dir, names); err == nil {
		t.Error("a flow database on another server was taken")
	}
}

func TestAKeyOutsideTheFolder(t *testing.T) {
	private, public, err := secret.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	const text = "[worker]\nsecret_key_file = \"/srv/keys/worker.key\"\npublic_key_file = \"/srv/keys/worker.pub\"\n"
	good := map[string]string{"config/config.toml": text, "keys/worker.secret_key_file": string(private), "keys/worker.public_key_file": string(public)}
	m := newMachine(t)
	dir, names := unpacked(t, good)
	c, err := m.Fit(t.Context(), dir, names)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.PutBack(dir, "/etc/flo", c, names); err != nil || m.text("/srv/keys/worker.key") != string(private) || m.text("/srv/keys/worker.pub") != string(public) {
		t.Errorf("the keys are not back: %v", err)
	}
	if _, err := m.Fit(t.Context(), dir, names); err != nil {
		t.Errorf("a key does not take the place of a key: %v", err)
	}
	m.put("/srv/keys/worker.key", "* * * * * root true\n")
	if _, err := m.Fit(t.Context(), dir, names); err == nil || !strings.Contains(err.Error(), "is no key of flo") {
		t.Errorf("another file would be gone: %v", err)
	}
	for name, change := range map[string]map[string]string{
		"no key":         {"keys/worker.secret_key_file": "* * * * * root true\n"},
		"another option": {"keys/log.level": string(private)},
	} {
		files := map[string]string{"config/config.toml": text}
		for k, v := range change {
			files[k] = v
		}
		dir, names := unpacked(t, files)
		if _, err := newMachine(t).Fit(t.Context(), dir, names); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
}

// What came after the backup is out of force, also config.toml when the backup has none.
func TestSettingsFilesThatTheBackupDoesNotHave(t *testing.T) {
	m := newMachine(t)
	m.put("/etc/flo/config.toml", "[retention]\nminute_days = 3\n")
	m.put("/etc/flo/conf.d/50-site.toml", "[retention]\nhour_days = 3\n")
	m.put("/etc/flo/conf.d/90-later.toml", "[retention]\nflow_days = 3\n")
	dir, names := unpacked(t, map[string]string{"config/conf.d/50-site.toml": "[retention]\nhour_days = 100\n", "settings.dump": "the database"})
	c, err := m.Fit(t.Context(), dir, names)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.PutBack(dir, "/etc/flo", c, names); err != nil {
		t.Fatal(err)
	}
	now, err := config.Load(m.path("/etc/flo"))
	if err != nil || now.Int("retention.flow_days") != 10 || now.Int("retention.minute_days") != 30 || now.Int("retention.hour_days") != 100 {
		t.Errorf("in force are %d, %d and %d days (%v)", now.Int("retention.flow_days"), now.Int("retention.minute_days"), now.Int("retention.hour_days"), err)
	}
	if !strings.Contains(m.text("/etc/flo/conf.d/90-later.toml.old"), "flow_days") || !strings.Contains(strings.Join(m.said, "\n"), "90-later.toml is not in the backup") {
		t.Errorf("nobody says what happened: %q", m.said)
	}
}

func TestAnotherDatabaseInTheConnection(t *testing.T) {
	for from, want := range map[string]string{
		"host=/var/run/postgresql dbname=flo options='-c role=flo'": "host=/var/run/postgresql dbname=flo options='-c role=flo' dbname=x",
		"postgres:///flo?host=/var/run/postgresql":                  "postgres:///x?host=/var/run/postgresql",
	} {
		if got := withDatabase(from, "x"); got != want {
			t.Errorf("%q", got)
		}
	}
}
