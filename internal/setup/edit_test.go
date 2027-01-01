package setup

import (
	"strings"
	"testing"
)

func TestSave(t *testing.T) {
	t.Parallel()
	m := newMachine(t)
	const dir, path = "/etc/flo", "/etc/flo/config.toml"
	const first, second = "[time]\nzone = \"Europe/Berlin\"\n", "[time]\nzone = \"Europe/Paris\"\n"
	m.put(path, first)
	err := m.Save(dir, "config.toml", first, "[time]\nzone = \"Mars/Base\"\n")
	if err == nil || !strings.Contains(err.Error(), path+":2: time.zone") || m.text(path) != first {
		t.Errorf("a mistake gives %v, and the file is %q", err, m.text(path))
	}
	if err := m.Save(dir, "config.toml", "what the editor began with", second); err == nil || m.text(path) != first {
		t.Errorf("the change of somebody else is gone (%v)", err)
	}
	for _, name := range []string{"../passwd", "conf.d/../../x.toml", "conf.d/x.txt", "worker.key"} {
		if err := m.Save(dir, name, "", first); err == nil {
			t.Errorf("%s was saved", name)
		}
	}
	m.put("/etc/flo/conf.d/50-site.toml", "[spool]\nmax_size = 1\n")
	if err := m.Save(dir, "config.toml", first, second); err == nil || !strings.Contains(err.Error(), "50-site.toml:2") {
		t.Errorf("another file has a mistake, and saving gives %v", err)
	}
	m.put("/etc/flo/conf.d/50-site.toml", "")
	if err := m.Save(dir, "config.toml", first, second); err != nil || m.text(path) != second || m.text(path+".old") != first {
		t.Errorf("a right file gives %v, %q and %q", err, m.text(path), m.text(path+".old"))
	}
}

func TestUpgradeGivesNewNames(t *testing.T) {
	t.Parallel()
	m := newMachine(t)
	const text = "# ours\n[time]\n  timezone = \"Europe/Berlin\"   # Berlin\n\n[node]\ntimezone = 1\n"
	m.put("/etc/flo/config.toml", "[time]\nzone = \"Europe/Paris\"\n")
	m.put("/etc/flo/conf.d/50-site.toml", strings.Replace(text, "[node]\ntimezone = 1\n", "", 1))
	renames := []Rename{{"time.timezone", "time.zone"}}
	did, err := m.Upgrade("/etc/flo", renames)
	if err != nil || len(did) != 1 || !strings.Contains(did[0], "conf.d/50-site.toml") {
		t.Fatalf("%q, %v", did, err)
	}
	if got := m.text("/etc/flo/conf.d/50-site.toml"); got != "# ours\n[time]\n  zone = \"Europe/Berlin\"   # Berlin\n\n" {
		t.Errorf("the file is\n%s", got)
	}
	if old := m.text("/etc/flo/conf.d/50-site.toml.old"); !strings.Contains(old, "timezone") {
		t.Errorf("the old file is %q", old)
	}
	if did, err := m.Upgrade("/etc/flo", renames); len(did) > 0 || err != nil {
		t.Errorf("a second time: %q, %v", did, err)
	}
	if got, said := rename(text, renames); strings.Count(got, "timezone") != 1 || len(said) != 1 {
		t.Errorf("a key with the same name in another table changed too:\n%s", got)
	}
}

// Each file is right only when the other one is changed too.
func TestUpgradeOfTwoFilesAtOnce(t *testing.T) {
	t.Parallel()
	m := newMachine(t)
	renames := []Rename{{"retention.old_days", "retention.flow_days"}, {"spool.old_size", "spool.max_size"}}
	m.put("/etc/flo/config.toml", "[retention]\nold_days = 11\n")
	m.put("/etc/flo/conf.d/50-site.toml", "[spool]\nold_size = \"7 GB\"\n")
	did, err := m.Upgrade("/etc/flo", renames)
	if err != nil || len(did) != 2 || m.text("/etc/flo/config.toml") != "[retention]\nflow_days = 11\n" || m.text("/etc/flo/conf.d/50-site.toml") != "[spool]\nmax_size = \"7 GB\"\n" {
		t.Errorf("%q, %v", did, err)
	}
	m.put("/etc/flo/config.toml", "[retention]\nold_days = 11\n")
	m.put("/etc/flo/conf.d/50-site.toml", "[spool]\nold_size = 1\n")
	if did, err := m.Upgrade("/etc/flo", renames); err == nil || len(did) > 0 || !strings.Contains(m.text("/etc/flo/config.toml"), "old_days") {
		t.Errorf("one file has a mistake, and the other one changed: %q, %v", did, err)
	}
}

func TestRelease(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{"1.2.3": "1.2.3", "v1.2.3": "1.2.3", "v0.2.0-rc.1": "0.2.0-rc.1", "0.0.0": "0.0.0", "1.2.3.4": "", "1.x": "", "1.2": "", "": "", "soon": ""} {
		if got, ok := Release(text); got != want || ok != (want != "") {
			t.Errorf("%q gives %q, %v", text, got, ok)
		}
	}
}

func TestNewer(t *testing.T) {
	t.Parallel()
	order := []string{"", "0.1.0", "0.2.0-rc.1", "0.2.0-rc.2", "0.2.0", "0.10.0", "1.0.0"}
	for i, a := range order {
		for j, b := range order {
			if Newer(a, b) != (i > j) {
				t.Errorf("%q is newer than %q: %v", a, b, Newer(a, b))
			}
		}
	}
}
