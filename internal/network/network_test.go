package network

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/config"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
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

func TestRedirectsHaveALimit(t *testing.T) {
	c, err := config.Load(t.TempDir())
	must(t, err)
	client, err := Client(c)
	must(t, err)
	r, err := http.NewRequest(http.MethodGet, "https://example.com/", nil)
	must(t, err)
	if err := client.CheckRedirect(r, make([]*http.Request, 4)); err != nil {
		t.Errorf("the fifth: %v", err)
	}
	if client.CheckRedirect(r, make([]*http.Request, 5)) == nil {
		t.Error("the sixth is followed")
	}
}

func TestTheCertificateOfTheCompany(t *testing.T) {
	file := filepath.Join(t.TempDir(), "ca.pem")
	if _, err := Roots(file); err == nil || !strings.Contains(err.Error(), "cannot be read") {
		t.Errorf("a file that is not there: %v", err)
	}
	must(t, os.WriteFile(file, []byte("no certificate"), 0o600))
	if _, err := Roots(file); err == nil || !strings.Contains(err.Error(), "holds no certificate") {
		t.Errorf("a file of another kind: %v", err)
	}
	if roots, err := Roots(""); err != nil || roots == nil {
		t.Errorf("without a file: %v", err)
	}
}
