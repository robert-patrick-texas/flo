package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func dir(t *testing.T, files map[string]string) string {
	t.Helper()
	d := t.TempDir()
	if err := os.Mkdir(filepath.Join(d, "conf.d"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(d, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

func TestDefaults(t *testing.T) {
	c, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if c.Size("collector.receive_buffer") != 128<<20 || c.Duration("auth.lifetime") != 12*time.Hour || c.Zone().String() != "America/New_York" ||
		len(c.List("collector.listen")) != 2 || !c.Bool("worker.reverse_dns") || c.Int("retention.flow_days") != 10 {
		t.Error("a default has another value than options.toml")
	}
	for _, o := range Options() {
		if o.Description == "" || o.Since == "" || (o.Reload != "live" && o.Reload != "restart") {
			t.Errorf("%s needs a description, since, and reload", o.Key)
		}
		if (o.Type == "size" || o.Type == "duration") && o.Max == nil {
			t.Errorf("%s needs a max: amount cuts a value that is too large for a number", o.Key)
		}
	}
}

func TestALaterFileWins(t *testing.T) {
	d := dir(t, map[string]string{
		"config.toml":      "[retention]\nflow_days = 15\nhour_days = 100\n",
		"conf.d/10-a.toml": "retention.flow_days = 20\n",
		"conf.d/20-b.toml": "[retention]\n# a comment\nflow_days = 30\n",
	})
	c, err := Load(d)
	if err != nil {
		t.Fatal(err)
	}
	if c.Int("retention.flow_days") != 30 || c.Int("retention.hour_days") != 100 {
		t.Errorf("got %d and %d", c.Int("retention.flow_days"), c.Int("retention.hour_days"))
	}
	if want := filepath.Join(d, "conf.d/20-b.toml") + ":3"; c.From("retention.flow_days") != want {
		t.Errorf("from %s, want %s", c.From("retention.flow_days"), want)
	}
}

func TestAMistakeNamesTheFileAndTheLine(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{"[retention]\n\nflow_days = 0\n", "config.toml:3: retention.flow_days must be at least 1"},
		{"[retention]\nflow_days = \"10\"\n", ":2: retention.flow_days must be a whole number"},
		{"[retention]\nflow_day = 10\n", ":2: retention.flow_day is not an option"},
		{"[collector]\nflow_days = 10\n", "Did you mean retention.flow_days?"},
		{"[time]\nzone = \"Mars/Base\"\n", ":2: time.zone \"Mars/Base\" must be the name of a time zone"},
		{"[node]\nrole = \"king\"\n", ":2: node.role must be one of: primary, backup"},
		{"[collector]\nlisten = [\n \"[::]:2055\",\n \"port 4739\"]\n", ":2: collector.listen \"port 4739\" must be an address and a port"},
		{"[spool]\nmax_size = \"lots\"\n", ":2: spool.max_size must be a size"},
		{"[spool]\nmax_size = \"16777217 TB\"\n", ":2: spool.max_size must be at most 100 TB"}, // 2^64 bytes and 1 TB
		{"[capture]\nmax_size = \"999999999 TB\"\n", ":2: capture.max_size must be at most 100 GB"},
		{"[auth]\nlifetime = \"213504d\"\n", ":2: auth.lifetime must be at most 7d"},
		{"[spool\n", ":1: is not TOML"},
		{"[api]\nlisten = \"\"\n", ":2: api.listen must not be empty"},
	} {
		_, err := Load(dir(t, map[string]string{"config.toml": c.text}))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q gave %v, want %q", c.text, err, c.want)
		}
	}
}

func TestADurationOfTheCommandLine(t *testing.T) {
	for in, want := range map[string]time.Duration{"90s": 90 * time.Second, "15m": 15 * time.Minute, "2h": 2 * time.Hour, "1d": 24 * time.Hour} {
		if got, err := ParseDuration(in); got != want || err != nil {
			t.Errorf("%s gave %s, %v", in, got, err)
		}
	}
	for in, want := range map[string]string{"": "such as", "1x": `such as "90s", "15m", "12h" or "30d"`, "-5m": "such as", "0s": "at least 1s", "999999999d": "at most 3660d"} {
		if got, err := ParseDuration(in); got != 0 || err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q gave %s, %v, want %q", in, got, err, want)
		}
	}
}

// A password in the wrong place stops the start, and the message does not repeat it.
func TestNoOptionHoldsAPassword(t *testing.T) {
	for _, text := range []string{
		"[network]\nhttps_proxy = \"http://user:made-up@proxy.example.com:3128\"\n",
		"[network]\nhttps_proxy = \"http://user:made-up %zz@proxy.example.com\"\n",
		"[postgres]\nconnection = \"host=db.example.com password=made-up\"\n",
		"[postgres]\nconnection = \"host=db.example.com PassWord = made-up\"\n",
		"[postgres]\nconnection = \"postgres://flo:made-up@db.example.com/flo\"\n",
		"[clickhouse]\npassword_file = \"made-up\"\n",
		"[clickhouse]\nread_password_file = \"made-up\"\n",
		"[clickhouse]\npassword_file = made-up\n",
		"[network]\nproxy_password_file = \"made-up\"\n",
	} {
		_, err := Load(dir(t, map[string]string{"config.toml": text}))
		if err == nil || strings.Contains(err.Error(), "made-up") {
			t.Errorf("%q gave %v", text, err)
		}
	}
	good := "[network]\nhttps_proxy = \"http://user@proxy.example.com:3128\"\n[postgres]\nconnection = \"postgres://flo@db.example.com/flo\"\n"
	if _, err := Load(dir(t, map[string]string{"config.toml": good})); err != nil {
		t.Error(err)
	}
}

func TestAReloadKeepsWhatNeedsARestart(t *testing.T) {
	old, err := Load(dir(t, map[string]string{"config.toml": "[node]\ncollector = 1\n[retention]\nflow_days = 10\n"}))
	if err != nil {
		t.Fatal(err)
	}
	next, err := Load(dir(t, map[string]string{"config.toml": "[node]\ncollector = 2\n[retention]\nflow_days = 15\n[collector]\nlisten = [\"[::]:2055\"]\n"}))
	if err != nil {
		t.Fatal(err)
	}
	waiting := next.Keep(old)
	if next.Int("node.collector") != 1 || next.Int("retention.flow_days") != 15 || len(next.List("collector.listen")) != 2 {
		t.Errorf("got collector %d, %d days, %v", next.Int("node.collector"), next.Int("retention.flow_days"), next.List("collector.listen"))
	}
	if want := []string{"node.collector", "collector.listen"}; !slices.Equal(waiting, want) {
		t.Errorf("%v wait for a restart, want %v", waiting, want)
	}
}

func TestAllMistakesShowAtOnce(t *testing.T) {
	_, err := Load(dir(t, map[string]string{"config.toml": "[retention]\nflow_days = 0\n[log]\nlevel = \"loud\"\n"}))
	if err == nil || !strings.Contains(err.Error(), "flow_days") || !strings.Contains(err.Error(), "log.level") {
		t.Errorf("got %v", err)
	}
}

func TestThePageIsNew(t *testing.T) {
	page, err := os.ReadFile("../../docs/operations/configuration.md")
	if err != nil {
		t.Fatal(err)
	}
	if string(page) != Markdown() {
		t.Error("docs/operations/configuration.md is old: run make config-docs")
	}
}

func TestAnOptionIsShownAsTheFileHasIt(t *testing.T) {
	for n, want := range map[int64]string{0: "0 B", 1000: "1000 B", 1024: "1 KB", 1536 << 20: "1536 MB", 1 << 40: "1 TB"} {
		if got := inUnits(n, sizes, " "); got != want {
			t.Errorf("%d is %q, want %q", n, got, want)
		}
	}
	for d, want := range map[time.Duration]string{0: "0s", 90 * time.Second: "90s", 15 * time.Minute: "15m", 36 * time.Hour: "36h", 48 * time.Hour: "2d"} {
		if got := inUnits(int64(d), durations, ""); got != want {
			t.Errorf("%v is %q, want %q", d, got, want)
		}
	}
	c, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range Options() {
		if c.Shown(o) != o.ShownDefault() {
			t.Errorf("%s is %q, and its default is %q", o.Key, c.Shown(o), o.ShownDefault())
		}
	}
}
