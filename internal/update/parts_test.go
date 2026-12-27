package update

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/config"
)

func version(t testing.TB, text string) Version {
	t.Helper()
	v, err := ParseVersion(text)
	must(t, err)
	return v
}

func TestVersions(t *testing.T) {
	order := []string{"0.9.10", "1.0.0-rc.1", "1.0.0-rc.2", "1.0.0-rc.10", "1.0.0", "1.0.1", "1.2.0", "1.10.0", "2.0.0"}
	for i, a := range order {
		for j, b := range order {
			if got := version(t, a).Compare(version(t, b)); (got < 0) != (i < j) || (got == 0) != (i == j) {
				t.Errorf("%s against %s gives %d", a, b, got)
			}
		}
	}
	for text, want := range map[string]string{"v1.2.3": "1.2.3 1.2.3", "1.2.3~rc.4": "1.2.3-rc.4 1.2.3~rc.4", "1.2.3.rc.4": "1.2.3-rc.4 1.2.3~rc.4"} {
		if v := version(t, text); v.String()+" "+v.Package() != want {
			t.Errorf("%s gives %s and %s", text, v, v.Package())
		}
	}
	for _, text := range []string{"", "1.2", "1.2.3-beta", "1.2.3-rc.0", "../1.2.3", "1.2.3\n", "1.2.3+x"} {
		if v, err := ParseVersion(text); err == nil {
			t.Errorf("%q is taken as %s", text, v)
		}
	}
}

func TestWhichReleaseIsTaken(t *testing.T) {
	all := []release{{Version: version(t, "1.3.0-rc.1"), Preview: true}, {Version: version(t, "1.2.0")}, {Version: version(t, "1.1.0"), Notes: "This one is " + Marker + "."}, {Version: version(t, "1.0.0")}}
	hold := version(t, "1.1.5")
	for _, c := range []struct {
		what      string
		q         Request
		installed string
		failed    []string
		named     bool
		want      string // a version, or why not
	}{
		{"every release", Request{Channel: "prerelease"}, "1.0.0", nil, false, "1.3.0-rc.1"},
		{"only finished ones", Request{Channel: "stable"}, "1.0.0", nil, false, "1.2.0"},
		{"a hold", Request{Channel: "stable", Hold: &hold}, "1.0.0", nil, false, "1.1.0"},
		{"nothing newer", Request{Channel: "stable"}, "1.2.0", nil, false, UpToDate},
		{"never back by itself", Request{Channel: "stable"}, "1.3.0-rc.1", nil, false, UpToDate},
		{"the timer after a failure", Request{Channel: "stable", Unattended: true}, "1.1.0", []string{"1.2.0"}, false, Skipped},
		{"a person after a failure", Request{Channel: "stable"}, "1.1.0", []string{"1.2.0"}, false, "1.2.0"},
		{"the timer meets a release that needs a person", Request{Channel: "stable", Unattended: true, Hold: &hold}, "1.0.0", nil, false, Skipped},
		{"the timer would jump over it", Request{Channel: "stable", Unattended: true}, "1.0.0", nil, false, Skipped},
		{"the timer is past it", Request{Channel: "stable", Unattended: true}, "1.1.0", nil, false, "1.2.0"},
		{"a person goes back", Request{Channel: "stable"}, "1.3.0", nil, true, "1.2.0"},
		{"only when newer", Request{Channel: "stable", IfNewer: true}, "1.3.0", nil, true, UpToDate},
	} {
		r, _ := newest(all, c.q.Channel, c.q.Hold)
		got, why := c.q.skip(r.Version, version(t, c.installed), c.named, c.failed, all)
		if got == "" {
			got = r.Version.String()
		}
		if got != c.want {
			t.Errorf("%s: %s (%s), want %s", c.what, got, why, c.want)
		}
	}
	if _, ok := newest(all, "stable", new(Version)); ok {
		t.Error("a hold below every release gives one")
	}
}

func TestTheListOfChecksums(t *testing.T) {
	sum := strings.Repeat("a", 64)
	for list, want := range map[string]string{
		sum + "  flo.deb\n":                       "",
		sum + " *flo.deb\r\n":                     "",
		sum + "  other.deb\n":                     "is not in",
		sum + "  flo.deb.old\n":                   "is not in",
		sum + "  flo.deb\n" + sum + "  flo.deb\n": "stands twice",
		strings.Repeat("b", 64) + "  x/flo.deb\n": "is not in",
		"": "is not in",
		sum + "  other.deb\n" + sum + "  flo.deb\nmore\n": "",
	} {
		got, err := onList(list, "flo.deb")
		if want == "" && (err != nil || got != sum) || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%q gives %q, %v", list, got, err)
		}
	}
}

func TestTheProxy(t *testing.T) {
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, "password"), []byte("not-a-real-one\n"), 0o600))
	must(t, os.WriteFile(filepath.Join(dir, "config.toml"), []byte(`[network]
https_proxy = "http://flo@proxy.example.com:3128"
proxy_password_file = "`+filepath.Join(dir, "password")+`"
no_proxy = [".example.net", "192.0.2.0/24", "2001:db8::1"]
`), 0o600))
	c, err := config.Load(dir)
	must(t, err)
	client, err := Client(c)
	must(t, err)
	for url, want := range map[string]string{
		"https://api.github.com/x":     "http://flo:not-a-real-one@proxy.example.com:3128",
		"https://git.example.net/":     "",
		"https://EXAMPLE.net/":         "",
		"https://badexample.net/":      "http://flo:not-a-real-one@proxy.example.com:3128",
		"https://192.0.2.7:8443/":      "",
		"https://[2001:db8::1]/":       "",
		"https://[2001:db8::2]/":       "http://flo:not-a-real-one@proxy.example.com:3128",
		"https://198.51.100.7/version": "http://flo:not-a-real-one@proxy.example.com:3128",
	} {
		r, err := http.NewRequest(http.MethodGet, url, nil)
		must(t, err)
		got, err := client.Transport.(*http.Transport).Proxy(r)
		must(t, err)
		if (got == nil && want != "") || (got != nil && got.String() != want) {
			t.Errorf("%s goes through %v, want %q", url, got, want)
		}
	}
	r, _ := http.NewRequest(http.MethodGet, "http://example.com/", nil)
	if client.CheckRedirect(r, nil) == nil {
		t.Error("a download may go on without TLS")
	}
}

// mirror makes two folders the same, and a link out of the folder leads nowhere.
func TestMirror(t *testing.T) {
	h := &host{t: t, dir: t.TempDir()}
	h.write("from/a", "1")
	h.write("from/deep/er/b", "2")
	must(t, os.Symlink("a", filepath.Join(h.dir, "from/link")))
	must(t, os.Chmod(filepath.Join(h.dir, "from/deep"), 0o750|os.ModeSetgid))
	h.write("outside/secret", "keep me")
	h.write("to/old", "3")
	h.write("to/old-folder/c", "4")
	h.write("to/link/was-a-folder", "5")
	must(t, os.Symlink("../outside", filepath.Join(h.dir, "to/deep")))
	for range 2 {
		must(t, mirror(filepath.Join(h.dir, "from"), filepath.Join(h.dir, "to"), nil))
	}
	var got []string
	must(t, filepath.WalkDir(filepath.Join(h.dir, "to"), func(path string, d os.DirEntry, err error) error {
		info, _ := d.Info()
		got = append(got, strings.TrimPrefix(path, h.dir)+" "+info.Mode().String())
		return err
	}))
	want := []string{"/to drwxr-xr-x", "/to/a -rw-r--r--", "/to/deep dgrwxr-x---", "/to/deep/er drwxr-xr-x", "/to/deep/er/b -rw-r--r--", "/to/link Lrwxrwxrwx"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
	if h.read("outside/secret") != "keep me" || h.read("to/link") != "1" {
		t.Error("a file outside changed, or the link leads to another file")
	}
	if entries, _ := os.ReadDir(filepath.Join(h.dir, "outside")); len(entries) != 1 {
		t.Errorf("something was written outside: %v", entries)
	}
}

func TestTheEndOfALongOutput(t *testing.T) {
	var out tail
	for range 3 {
		_, _ = out.Write([]byte(strings.Repeat("x", maxSaid/2)))
	}
	_, _ = out.Write([]byte("the reason"))
	if len(out.String()) > maxSaid || !strings.HasSuffix(out.String(), "the reason") {
		t.Errorf("%d bytes, ending in %q", len(out.String()), out.String()[len(out.String())-10:])
	}
}
