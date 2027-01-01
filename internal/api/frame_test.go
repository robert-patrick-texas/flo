package api

import (
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// TestTheContractHolds: what does not fit it never reaches a handler, and the answer names each field and no value.
func TestTheContractHolds(t *testing.T) {
	b := newBench(t)
	r := b.wants(b.admin, "POST", "/accounts", map[string]any{"sign_in": strings.Repeat("a", 65), "name": "x", "role": "king", "enabled": true}, 400, "invalid")
	p := into[apitypes.Problem](t, r)
	fields := map[string]bool{}
	for _, f := range p.Fields {
		fields[f.Field] = true
	}
	if !fields["sign_in"] || !fields["role"] {
		t.Errorf("the mistakes are %+v", p.Fields)
	}
	r = b.wants(b.nobody, "POST", "/session", map[string]any{"sign_in": "a", "password": strings.Repeat("secret ", 50)}, 400, "invalid")
	if strings.Contains(string(r.body), "secret secret") {
		t.Errorf("the answer repeats a password: %s", r.body)
	}
	b.wants(b.admin, "POST", "/labels", map[string]any{"name": "a", "ranges": []string{}, "enabled": true, "colour": "red"}, 400, "invalid")
	b.wants(b.admin, "GET", "/labels?limit=5000", nil, 400, "invalid")
	b.wants(b.admin, "GET", "/labels/zero", nil, 400, "invalid")
	b.wants(b.admin, "PUT", "/labels/100", map[string]any{"name": "a", "ranges": []string{}, "enabled": true}, 400, "invalid") // without a revision
	b.wants(b.admin, "GET", "/nothing", nil, 404, "not_found")
	for _, list := range []string{"/labels", "/ranges", "/router-events", "/jobs", "/audit", "/interfaces?order=traffic"} {
		sign := "?"
		if strings.Contains(list, "?") {
			sign = "&"
		}
		b.wants(b.admin, "GET", list+sign+"cursor=made-up", nil, 400, "invalid")
	}
	r = b.wants(b.admin, "PATCH", "/labels", nil, 405, "wrong_method")
	if r.header.Get("Allow") != "GET, POST" {
		t.Errorf("Allow: %s", r.header.Get("Allow"))
	}
	r = b.wants(b.admin, "POST", "/labels", map[string]any{"name": strings.Repeat("x", 2<<20)}, 413, "too_large")
	if !strings.Contains(string(r.body), "1 MB") {
		t.Errorf("the answer does not say how large: %s", r.body)
	}
	if r := b.send(b.admin, "POST", "/imports", apitypes.ImportInput{Kind: "labels", Name: "labels.csv", Content: strings.Repeat("a,192.0.2.0/24\n", 1<<17)}); r.status != 202 {
		t.Errorf("a file of 2 MB: %d %s", r.status, r.body)
	}
	if h := b.send(b.admin, "GET", "/labels", nil).header; h.Get("Cache-Control") != "no-store" || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("the headers are %v", h)
	}
}

// TestTheWebPages: every address of the app gives the front page, with a policy that lets nothing else in.
func TestTheWebPages(t *testing.T) {
	b := newBench(t)
	get := func(path string, headers ...string) (int, string, http.Header) {
		t.Helper()
		r, err := http.NewRequestWithContext(t.Context(), "GET", b.url+path, nil)
		must(t, err)
		r.Header.Set("Accept-Encoding", "identity")
		for i := 0; i < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}
		resp, err := http.DefaultClient.Do(r)
		must(t, err)
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		must(t, err)
		return resp.StatusCode, string(body), resp.Header
	}
	for _, path := range []string{"/", "/explore", "/hosts/192.0.2.25", "/hosts/2001:db8::1", "/s/k7m2p9", "/../../etc/passwd", "/sites/101"} {
		status, body, h := get(path)
		if status != 200 || !strings.Contains(body, "<title>flo") || h.Get("Content-Type") != "text/html; charset=utf-8" || h.Get("Cache-Control") != "no-cache" {
			t.Errorf("%s: %d %s %v", path, status, body, h)
		}
		if p := h.Get("Content-Security-Policy"); !strings.Contains(p, "script-src 'self' 'sha256-made-up';") || strings.Contains(p, "unsafe") || !strings.Contains(p, "frame-ancestors 'none'") ||
			!strings.Contains(p, "default-src 'self'") || !strings.Contains(p, "object-src 'none'") || !strings.Contains(p, "base-uri 'none'") || !strings.Contains(p, "form-action 'self'") {
			t.Errorf("the policy is %s", p)
		}
	}
	if status, body, h := get("/", "Accept-Encoding", "gzip, br"); status != 200 || h.Get("Content-Encoding") != "br" || body != "made-up brotli" || h.Get("Vary") != "Accept-Encoding" {
		t.Errorf("compressed: %d %q %v", status, body, h)
	}
	_, _, h := get("/")
	if status, _, _ := get("/", "If-None-Match", h.Get("ETag")); status != http.StatusNotModified {
		t.Errorf("a page that did not change: %d", status)
	}
	if status, _, h := get("/_app/immutable/a.js"); status != 200 || !strings.Contains(h.Get("Cache-Control"), "immutable") || h.Get("Content-Type") != "text/javascript; charset=utf-8" {
		t.Errorf("a script: %d %v", status, h)
	}
	for _, path := range []string{"/_app/immutable/old.js", "/csp.json"} {
		if status, _, _ := get(path); status != 404 {
			t.Errorf("%s: %d, want 404", path, status)
		}
	}
	below := []string{"X-Forwarded-Prefix", "/tools/flo/"}
	if status, body, h := get("/explore", append(below, "Accept-Encoding", "br")...); status != 200 || !strings.Contains(body, `base: "/tools/flo"`) || !strings.Contains(body, `src="/tools/flo/_app/start.js"`) || h.Get("Content-Encoding") != "" ||
		strings.Contains(h.Get("Content-Security-Policy"), "made-up") || !strings.Contains(h.Get("Content-Security-Policy"), "script-src 'self' 'sha256-") {
		t.Errorf("below a path: %d %s %v", status, body, h)
	} else if status, _, _ := get("/explore", append(below, "If-None-Match", h.Get("ETag"))...); status != http.StatusNotModified {
		t.Errorf("below a path, a page that did not change: %d", status)
	}
	if status, body, _ := get("/explore", "X-Forwarded-Prefix", `/flo"</script>`); status != 200 || strings.Contains(body, "/flo") {
		t.Errorf("a prefix that is no path: %d %s", status, body)
	}
	empty, err := newPages(nil)
	must(t, err)
	if empty.tags["index.html"] == "" {
		t.Log("the web pages are not built here, so the pages in the program were not looked at")
	} else if strings.Contains(empty.policy, "made-up") || !strings.Contains(empty.policy, "sha256-") {
		t.Errorf("the policy of the pages in the program is %s", empty.policy)
	}
}

func TestPageViews(t *testing.T) {
	b := newBench(t)
	for _, page := range []string{"/explore", "/explore", "/admin/routers", "/hosts/192.0.2.25", "/made-up", "explore", "/admin/<script>"} {
		if r := b.send(b.reader, "POST", "/page-views", apitypes.PageView{Page: page}); r.status != 204 {
			t.Errorf("%s: %d %s", page, r.status, r.body)
		}
	}
	use := made[listOf[apitypes.PageUse]](b, b.admin, "GET", "/page-use", nil)
	if len(use.Items) != 2 || use.Items[0].Page != "/explore" || use.Items[0].Views30Days != 2 || use.Items[1].Page != "/admin/routers" {
		t.Errorf("%+v", use.Items)
	}
}

// Each page of the web app is counted, but for those that are for one moment only: the sign-in, a share, the older address of the servers, and the
// parts of the pages.
func TestEachPageIsCounted(t *testing.T) {
	list, err := os.ReadDir("../../web/src/routes")
	must(t, err)
	var pages []string
	for _, x := range list {
		if x.IsDir() && !slices.Contains([]string{"login", "parts", "published-servers", "s"}, x.Name()) {
			if pages = append(pages, x.Name()); !pageName("/" + x.Name()) {
				t.Errorf("the page /%s is not counted", x.Name())
			}
		}
	}
	if !slices.Equal(pages, pageParts) {
		t.Errorf("the pages are %q, and flo counts %q", pages, pageParts)
	}
}
