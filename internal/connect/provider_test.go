package connect

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// The lists in the form in which each provider publishes them, with made-up ranges.
const (
	microsoft365File = `[
 {"id": 1, "serviceArea": "Exchange", "serviceAreaDisplayName": "Exchange Online", "urls": ["mail.example.com"], "ips": ["203.0.113.0/26", "2001:db8:365::/48"], "tcpPorts": "80,443", "expressRoute": true, "category": "Optimize", "required": true},
 {"id": 11, "serviceArea": "Skype", "serviceAreaDisplayName": "Microsoft Teams", "ips": ["198.51.100.0/25", "2001:db8:7ea::/48"], "udpPorts": "3478,3479,3480,3481", "expressRoute": true, "category": "Optimize", "required": true},
 {"id": 46, "serviceArea": "Common", "ips": ["203.0.113.128/27", "198.51.100.0/25", "198.51.100.64/26"], "tcpPorts": "443", "expressRoute": false, "category": "Allow", "required": true},
 {"id": 125, "serviceArea": "Common", "urls": ["*.example.net"], "tcpPorts": "80", "expressRoute": false, "category": "Default", "required": true}
]`
	azureFile = `{"changeNumber": 300, "cloud": "Public", "values": [
 {"name": "ActionGroup", "id": "ActionGroup", "properties": {"changeNumber": 5, "region": "", "platform": "Azure", "systemService": "ActionGroup", "addressPrefixes": ["192.0.2.1/32"]}},
 {"name": "AzureCloud", "id": "AzureCloud", "properties": {"changeNumber": 9, "region": "", "platform": "Azure", "systemService": "", "addressPrefixes": ["192.0.2.0/25", "2001:db8:a2::/48"]}}]}`
	awsFile = `{"syncToken": "1766700000", "createDate": "2026-12-25-20-00-00",
 "prefixes": [{"ip_prefix": "192.0.2.128/25", "region": "GLOBAL", "service": "AMAZON", "network_border_group": "GLOBAL"}, {"ip_prefix": "192.0.2.128/25", "region": "GLOBAL", "service": "CLOUDFRONT", "network_border_group": "GLOBAL"}],
 "ipv6_prefixes": [{"ipv6_prefix": "2001:db8:a35::/56", "region": "us-east-1", "service": "EC2", "network_border_group": "us-east-1"}]}`
	googleFile     = `{"syncToken": "1766700000000", "creationTime": "2026-12-25T20:00:00.000000", "prefixes": [{"ipv4Prefix": "198.51.100.0/24"}, {"ipv4Prefix": "203.0.113.0/25"}, {"ipv4Prefix": "203.0.113.128/26"}, {"ipv6Prefix": "2001:db8:900::/40"}]}`
	cloudFile      = `{"syncToken": "1766700000000", "creationTime": "2026-12-25T20:00:00.000000", "prefixes": [{"ipv4Prefix": "203.0.113.128/25", "service": "Google Cloud", "scope": "us-east1"}, {"ipv6Prefix": "2001:db8:900::/40", "service": "Google Cloud", "scope": "us-east1"}]}`
	cloudflareFile = `{"result": {"ipv4_cidrs": ["198.51.100.128/25"], "ipv6_cidrs": ["2001:db8:cf::/48"], "etag": "0"}, "success": true, "errors": [], "messages": []}`
	plainFile      = "# meetings of example.com\n198.51.100.0/28\r\n\n 203.0.113.9 # one server\n2001:db8:1::/64\n"
)

func readProvider(t *testing.T, web *http.Client, s Source) (*model.Import, error) {
	t.Helper()
	s.Kind = "provider"
	in, err := New(s, web)
	if err != nil {
		return nil, err
	}
	return in.ReadSource(t.Context())
}

func lists(got *model.Import) (out []string) {
	for _, l := range got.Providers {
		text := l.Name + ":"
		for _, p := range l.Prefixes {
			text += " " + p.String()
		}
		out = append(out, text)
	}
	return out
}

func option(list string) map[string]any { return map[string]any{"list": list} }

func TestProviderLists(t *testing.T) {
	folder := t.TempDir()
	files := map[string]string{"m365.json": microsoft365File, "azure.json": azureFile, "aws.json": awsFile, "goog.json": googleFile, "cloud.json": cloudFile, "cloudflare.json": cloudflareFile, "plain.txt": plainFile}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	web := httptest.NewServer(http.FileServer(http.Dir(folder)))
	defer web.Close()
	for _, c := range []struct {
		list, file string
		want       []string
	}{
		{"microsoft-365", "m365.json", []string{"Microsoft Teams: 198.51.100.0/25 2001:db8:7ea::/48", "Microsoft 365: 203.0.113.0/26 203.0.113.128/27 2001:db8:365::/48"}},
		{"azure", "azure.json", []string{"Microsoft Azure: 192.0.2.0/25 2001:db8:a2::/48"}},
		{"aws", "aws.json", []string{"AWS: 192.0.2.128/25 2001:db8:a35::/56"}},
		{"google", "goog.json", []string{"Google Cloud: 203.0.113.128/25 2001:db8:900::/40", "Google: 198.51.100.0/24 203.0.113.0/25"}},
		{"cloudflare", "cloudflare.json", []string{"Cloudflare: 198.51.100.128/25 2001:db8:cf::/48"}},
		{"plain", "plain.txt", []string{"Meetings: 198.51.100.0/28 203.0.113.9/32 2001:db8:1::/64"}},
	} {
		for _, address := range []string{filepath.Join(folder, c.file), web.URL + "/" + c.file} {
			got, err := readProvider(t, web.Client(), Source{Name: "Meetings", Address: address, Options: option(c.list)})
			if err != nil {
				t.Errorf("%s from %s: %v", c.list, address, err)
				continue
			}
			same(t, c.list, lists(got), c.want)
		}
	}
}

// answers stands in for the Internet: it answers each address of a provider with its file.
type answers map[string]string

func (a answers) RoundTrip(r *http.Request) (*http.Response, error) {
	address := *r.URL
	address.RawQuery = ""
	text, ok := a[address.String()]
	status := http.StatusOK
	if !ok || address.Host == "endpoints.office.com" && !regexp.MustCompile(`^clientrequestid=[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(r.URL.RawQuery) {
		status = http.StatusNotFound
	}
	return &http.Response{StatusCode: status, Status: http.StatusText(status), Body: io.NopCloser(strings.NewReader(text)), Request: r}, nil
}

func TestProviderWithoutAddress(t *testing.T) {
	web := &http.Client{Transport: answers{
		"https://endpoints.office.com/endpoints/worldwide": microsoft365File,
		"https://ip-ranges.amazonaws.com/ip-ranges.json":   awsFile,
		"https://www.gstatic.com/ipranges/goog.json":       googleFile,
		"https://www.gstatic.com/ipranges/cloud.json":      cloudFile,
		"https://api.cloudflare.com/client/v4/ips":         cloudflareFile,
	}}
	for list, want := range map[string]int{"microsoft-365": 2, "aws": 1, "google": 2, "cloudflare": 1} {
		got, err := readProvider(t, web, Source{Name: "x", Options: option(list)})
		if err != nil || len(got.Providers) != want {
			t.Errorf("%s: %v, %v", list, got, err)
		}
	}
	for list, want := range map[string]string{"azure": "download the file", "plain": "download the file", "": "must be one of aws, azure, cloudflare, google, microsoft-365, plain"} {
		if _, err := readProvider(t, web, Source{Name: "x", Options: option(list)}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", list, err, want)
		}
	}
}

// An empty or a wrong list would take the provider out of every chart.
func TestProviderRefuses(t *testing.T) {
	folder := t.TempDir()
	for name, c := range map[string]struct{ list, text, want string }{
		"the file of another":   {"aws", azureFile, "the list AWS has no range"},
		"cut short":             {"aws", awsFile[:300], "or it is cut short"},
		"no JSON":               {"cloudflare", "<html>SECRET</html>", "is not the address list of Cloudflare"},
		"an answer that failed": {"cloudflare", `{"result": null, "success": false, "errors": [{"code": 7003}]}`, "no range"},
		"not a range":           {"google", strings.Replace(googleFile, "198.51.100.0/24", "SECRET", 1), "range 1 of the list Google is not a range"},
		"all of the Internet":   {"plain", "0.0.0.0/0", "line 1 of the list holds half of all addresses"},
		"another kind of file":  {"plain", "root:SECRET:0:0", "line 1 of the list is not a range"},
		"nothing":               {"plain", "# none", "has no range"},
	} {
		path := filepath.Join(folder, "goog.json")
		if err := os.WriteFile(path, []byte(c.text), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, "cloud.json"), []byte(cloudFile), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := readProvider(t, nil, Source{Name: "x", Address: path, Options: option(c.list)})
		if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

// A list can come from an address that others control.
func TestAProviderListHasALimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "list")
	line, item := "192.0.2.1\n", `"192.0.2.1",`
	for name, c := range map[string]struct{ list, text, want string }{
		"as many as flo takes":      {"plain", strings.Repeat(line, maxListed), ""},
		"one more":                  {"plain", strings.Repeat(line, maxListed+1), "more than 100000 ranges"},
		"one more as JSON":          {"cloudflare", `{"result": {"ipv4_cidrs": [` + strings.Repeat(item, maxListed) + `"192.0.2.1"]}}`, "more than 100000 ranges"},
		"a large file":              {"plain", strings.Repeat("#"+strings.Repeat(" ", 1022)+"\n", maxList>>10+1), "larger than 32 MB"},
		"a large file for the JSON": {"aws", `{"syncToken": "` + strings.Repeat("0", maxList), "cut short"},
	} {
		if err := os.WriteFile(path, packed(t, []byte(c.text)), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := readProvider(t, nil, Source{Name: "x", Address: path, Options: option(c.list)})
		if (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

type never struct{}

func (never) RoundTrip(r *http.Request) (*http.Response, error) {
	<-r.Context().Done()
	return nil, r.Context().Err()
}

func TestAReadHasATimeLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		begin := time.Now()
		_, err := readProvider(t, &http.Client{Transport: never{}}, Source{Name: "x", Options: option("aws")})
		if took := time.Since(begin); err == nil || took != 10*time.Minute {
			t.Errorf("it ended after %s with %v", took, err)
		}
	})
}

// Whatever two lists share, an address has one provider, and each range of the wide list stays with one of them.
func TestApart(t *testing.T) {
	p := func(texts ...string) (out []netip.Prefix) {
		for _, t := range texts {
			out = append(out, netip.MustParsePrefix(t))
		}
		return out
	}
	got, err := apart([]list{{"narrow", p("192.0.2.64/26", "192.0.2.64/26", "2001:db8::/48")}, {"wide", p("192.0.2.0/24", "192.0.2.64/26", "192.0.2.96/28", "2001:db8::/64")}})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "lists", lists(got), []string{"narrow: 192.0.2.64/26 2001:db8::/48", "wide: 192.0.2.0/24"})
}

func packed(t *testing.T, text []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	if _, err := z.Write(text); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestAFileHasALimit(t *testing.T) {
	text := bytes.Repeat([]byte("x"), 1000)
	for _, raw := range [][]byte{text, packed(t, text)} {
		for most, fits := range map[int64]bool{1000: true, 1001: true, 999: false, 10: false} {
			in, err := unpacked(bytes.NewReader(raw), most)
			if err != nil {
				t.Fatal(err)
			}
			got, err := io.ReadAll(in)
			if (err == nil) != fits || int64(len(got)) > most || fits && !slices.Equal(got, text) {
				t.Errorf("a limit of %d gives %d bytes and %v", most, len(got), err)
			}
		}
	}
}

// The largest file that flo reads. The disk holds none of it: the file is one hole.
func TestALargeFileIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "large")
	if err := errors.Join(os.WriteFile(path, nil, 0o600), os.Truncate(path, maxFile+1)); err != nil {
		t.Fatal(err)
	}
	var n int64
	read, err := newFile(Source{Name: "x", Address: path}, nil, func(in io.Reader) (_ *model.Import, err error) {
		n, err = io.Copy(io.Discard, in)
		return nil, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := read(t.Context()); err == nil || !strings.Contains(err.Error(), "larger than 512 MB") || n != maxFile {
		t.Errorf("%v after %d bytes", err, n)
	}
}

// A link must not lead a source to the keys of flo.
func TestALinkToFlosOwnFiles(t *testing.T) {
	folder := t.TempDir()
	own := filepath.Join(folder, "own")
	ownFile = func(path string) bool { return strings.HasPrefix(path, own) }
	defer func() { ownFile = settings.OwnFile }()
	key, link := filepath.Join(own, "key"), filepath.Join(folder, "list.txt")
	if err := errors.Join(os.Mkdir(own, 0o700), os.WriteFile(key, []byte("192.0.2.0/24"), 0o600), os.Symlink(key, link)); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{key, link} {
		if f, err := OpenFile(path); err == nil || !strings.Contains(err.Error(), "belongs to flo itself") {
			t.Errorf("%s: %v, %v", path, f, err)
		}
	}
}

func TestFetchSaysWhatFailed(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, plainFile) }))
	defer plain.Close()
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/down":
			http.Redirect(w, r, plain.URL, http.StatusFound)
		case "/round":
			http.Redirect(w, r, "/round", http.StatusFound)
		case "/moved":
			http.Redirect(w, r, "/list", http.StatusMovedPermanently)
		case "/list":
			io.WriteString(w, plainFile)
		case "/often":
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer secure.Close()
	for address, want := range map[string]string{
		secure.URL + "/moved":            "",
		secure.URL + "/down":             "without https",
		secure.URL + "/round":            "without an end",
		secure.URL + "/often?key=SECRET": "once a day is enough",
		secure.URL + "/x?token=SECRET":   "502 Bad Gateway: flo tries again",
		"http://127.0.0.1:1/?key=SECRET": "127.0.0.1:1 does not answer",
		"example.com/SECRET":             "neither a URL nor the path of a file",
		"/no/such/file":                  "cannot be read",
		"/dev/zero":                      "/dev/zero is not a file",
		"/etc/flo/worker.key":            "belongs to flo itself",
		"/srv/../etc/flo/worker.key":     "belongs to flo itself",
	} {
		_, err := readProvider(t, secure.Client(), Source{Name: "x", Address: address, Options: option("plain")})
		if (err == nil) != (want == "") || err != nil && (!strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "SECRET")) {
			t.Errorf("%s: %v, want %q", address, err, want)
		}
	}
}

// A list or AS data can stand behind a sign-in. The secret goes to the address of the source, over https, and nowhere else.
func TestTheSecretOfAListIsSent(t *testing.T) {
	var got string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Authorization")
		switch {
		case r.URL.Path == "/moved":
			http.Redirect(w, r, "/list", http.StatusFound)
		case strings.HasPrefix(r.URL.Path, "/as"):
			io.WriteString(w, asTSV)
		default:
			io.WriteString(w, plainFile)
		}
	}))
	defer server.Close()
	for _, x := range []struct {
		s          Source
		want, says string
	}{
		{Source{Kind: "provider", Address: server.URL + "/list", User: "flo", Secret: "made-up", Options: option("plain")}, "Basic ZmxvOm1hZGUtdXA=", ""},
		{Source{Kind: "provider", Address: server.URL + "/list", Secret: "made-up", Options: option("plain")}, "Bearer made-up", ""},
		{Source{Kind: "provider", Address: server.URL + "/list", User: "flo", Options: option("plain")}, "", ""},
		{Source{Kind: "as-data", Address: server.URL + "/as", User: "flo", Secret: "made-up"}, "Basic ZmxvOm1hZGUtdXA=", ""},
		{Source{Kind: "as-data", Address: server.URL + "/moved", Secret: "made-up"}, "Bearer made-up", "gives the password to no other"},
		{Source{Kind: "as-data", Address: "http://as.example.net/file", Secret: "made-up"}, "", "Give an https address"},
	} {
		got = ""
		x.s.Name = "x"
		in, err := New(x.s, server.Client())
		if err == nil {
			_, err = in.ReadSource(t.Context())
		}
		if got != x.want || (err == nil) != (x.says == "") || err != nil && !strings.Contains(err.Error(), x.says) {
			t.Errorf("%s: the server saw %q, and flo says %v", x.s.Address, got, err)
		}
	}
}
