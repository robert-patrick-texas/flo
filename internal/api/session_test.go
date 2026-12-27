package api

import (
	"context"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// from sends a request with headers that a proxy, or somebody who plays one, adds.
func (b *bench) from(who person, method, path string, body any, headers map[string]string) reply {
	b.t.Helper()
	r := b.request(who, method, path, body)
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	return b.do(http.DefaultClient, r)
}

func (b *bench) address(action string) string {
	b.t.Helper()
	var address string
	must(b.t, b.db.QueryRow(b.t.Context(), "SELECT coalesce(host(address), 'none') FROM audit WHERE action = $1 ORDER BY id DESC LIMIT 1", action).Scan(&address))
	return address
}

var wrongPassword = apitypes.SignIn{SignIn: "example-admin", Password: "not the right password"}

// TestTheAddressBehindAProxy: X-Forwarded-For says who a person is only when a trusted proxy sent it. Else everybody could claim a
// trusted address, or let another one wait.
func TestTheAddressBehindAProxy(t *testing.T) {
	for name, x := range map[string]struct {
		proxies string
		headers map[string]string
		want    string
	}{
		"through a proxy":                 {`"127.0.0.1/32"`, map[string]string{"X-Forwarded-For": "192.0.2.7"}, "192.0.2.7"},
		"IPv6":                            {`"127.0.0.1/32"`, map[string]string{"X-Forwarded-For": "2001:db8:42::7"}, "2001:db8:42::7"},
		"IPv4 in the form of IPv6":        {`"127.0.0.1/32"`, map[string]string{"X-Forwarded-For": "::ffff:192.0.2.7"}, "192.0.2.7"},
		"what the person wrote before":    {`"127.0.0.1/32"`, map[string]string{"X-Forwarded-For": "198.51.100.1, 192.0.2.7"}, "192.0.2.7"},
		"through two proxies":             {`"127.0.0.1/32", "203.0.113.0/24"`, map[string]string{"X-Forwarded-For": "198.51.100.1, 192.0.2.7, 203.0.113.8"}, "192.0.2.7"},
		"a word that is no address":       {`"127.0.0.1/32"`, map[string]string{"X-Forwarded-For": "192.0.2.7, unknown"}, "none"}, // and never the address of the proxy
		"with a port":                     {`"127.0.0.1/32"`, map[string]string{"X-Forwarded-For": "192.0.2.7:4711"}, "192.0.2.7"},
		"IPv6 with a port":                {`"127.0.0.1/32"`, map[string]string{"X-Forwarded-For": "[2001:db8:42::7]:4711"}, "2001:db8:42::7"},
		"no header":                       {`"127.0.0.1/32"`, nil, "127.0.0.1"},
		"forged, from no proxy":           {`"203.0.113.0/24"`, map[string]string{"X-Forwarded-For": "192.0.2.7", "X-Forwarded-Proto": "https"}, "127.0.0.1"},
		"forged, and no proxy is trusted": {``, map[string]string{"X-Forwarded-For": "192.0.2.7"}, "127.0.0.1"},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, "api.trusted_proxies = ["+x.proxies+"]")
			if r := b.from(b.nobody, "POST", "/session", wrongPassword, x.headers); r.code() != "wrong_sign_in" {
				t.Errorf("%d %s", r.status, r.body)
			}
			if got := b.address("sign-in-failed"); got != x.want {
				t.Errorf("the audit says %s, want %s", got, x.want)
			}
		})
	}
}

const trusted = `auth.trusted_sources = ["192.0.2.0/24", "2001:db8:42::/48"]`

// TestATrustedSourceBehindAProxy: people of a trusted network always may try, and nobody else gets that by a header.
func TestATrustedSourceBehindAProxy(t *testing.T) {
	b := newBench(t, trusted)
	try := func(from string) reply {
		return b.from(b.nobody, "POST", "/session", wrongPassword, map[string]string{"X-Forwarded-For": from})
	}
	for range 5 {
		try("198.51.100.9")
	}
	r := try("198.51.100.10")
	if r.status != http.StatusTooManyRequests || r.header.Get("Retry-After") == "" || r.header.Get("Retry-After") == "0" {
		t.Errorf("a stranger does not wait: %d %s, Retry-After %q", r.status, r.body, r.header.Get("Retry-After"))
	}
	for _, from := range []string{"192.0.2.7", "2001:db8:42::9"} {
		if r := try(from); r.code() != "wrong_sign_in" {
			t.Errorf("%s has to wait: %s", from, r.body)
		}
	}
}

func TestAForgedTrustedSource(t *testing.T) {
	b := newBench(t, trusted, `api.trusted_proxies = ["203.0.113.0/24"]`) // the test itself is no proxy
	code := ""
	for range 6 {
		code = b.from(b.nobody, "POST", "/session", wrongPassword, map[string]string{"X-Forwarded-For": "192.0.2.7"}).code()
	}
	if code != "too_many" {
		t.Errorf("a forged header makes a stranger trusted: %s", code)
	}
}

func TestTheCookie(t *testing.T) {
	b := newBench(t)
	in := apitypes.SignIn{SignIn: "example-operator", Password: password}
	for proto, secure := range map[string]bool{"https": true, "http": false, "": false, "http, https": true} {
		r := b.from(b.nobody, "POST", "/session", in, map[string]string{"X-Forwarded-Proto": proto})
		c := r.header.Get("Set-Cookie")
		if r.status != 200 || !strings.Contains(c, "HttpOnly") || !strings.Contains(c, "SameSite=Strict") || !strings.Contains(c, "Path=/;") || strings.Contains(c, "; Secure") != secure {
			t.Errorf("%q: %d, the cookie is %s", proto, r.status, strings.ReplaceAll(c, r.cookie(), "..."))
		}
	}
	who := b.signIn("example-operator")
	for name, change := range map[string]func(*http.Request){
		"no token":         func(r *http.Request) { r.Header.Del("X-CSRF-Token") },
		"a wrong token":    func(r *http.Request) { r.Header.Set("X-CSRF-Token", b.operator.csrf) },
		"another site":     func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
		"another old site": func(r *http.Request) { r.Header.Set("Origin", "https://bad.example.net") },
		"a site beside it": func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "same-site") },
	} {
		r := b.request(who, "POST", "/labels", apitypes.LabelInput{Name: "Forged", Ranges: []string{}, Enabled: true})
		change(r)
		if got := b.do(http.DefaultClient, r); got.status != http.StatusForbidden || got.code() != "bad_csrf_token" && got.code() != "bad_origin" {
			t.Errorf("%s: %d %s", name, got.status, got.body)
		}
	}
	r := b.request(b.nobody, "POST", "/session", in)
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	if got := b.do(http.DefaultClient, r); got.code() != "bad_origin" || got.cookie() != "" {
		t.Errorf("another site signs a person in: %d %s", got.status, got.body)
	}
	if r := b.send(who, "DELETE", "/session", nil); r.status != 204 || !strings.Contains(r.header.Get("Set-Cookie"), cookieName+"=;") {
		t.Errorf("signing out: %d %v", r.status, r.header)
	}
	b.wants(who, "GET", "/session", nil, 401, "not_signed_in")
}

// TestADeskThatSomebodyLeft: a page that nobody touches asks for new data each minute. That is no use of the session, and it ends. The same
// question of a person is one.
func TestADeskThatSomebodyLeft(t *testing.T) {
	b := newBench(t)
	older := func() {
		_, err := b.db.Exec(t.Context(), "UPDATE session SET seen_at = seen_at - interval '20 minutes'")
		must(t, err)
	}
	page := func(who person, headers map[string]string) {
		for _, x := range []struct {
			method, path string
			in           any
		}{{"GET", "/status", nil}, {"GET", "/sites", nil}, {"POST", "/search/parse", apitypes.SearchText{Text: "port:443"}}} {
			if r := b.from(who, x.method, x.path, x.in, headers); r.status != 200 {
				t.Errorf("%s: %d %s", x.path, r.status, r.body)
			}
		}
		_, stop := b.listen(who) // the browser opens a broken stream again by itself
		stop()
	}
	left, there := b.signIn("example-operator"), b.signIn("example-operator")
	for range 2 {
		page(left, map[string]string{unattended: "1"})
		page(there, nil)
		older()
	}
	b.wants(left, "GET", "/session", nil, 401, "not_signed_in")
	b.wants(there, "GET", "/session", nil, 200, "")
}

// TestAPasswordThatMustChange: with a password that an admin set, a person changes it first.
func TestAPasswordThatMustChange(t *testing.T) {
	b := newBench(t)
	if r := b.send(b.admin, "PUT", "/accounts/"+text(b.reader.id)+"/password", apitypes.NewPassword{Password: "words from an admin", MustChange: true}); r.status != 204 {
		t.Fatalf("%d %s", r.status, r.body)
	}
	b.wants(b.reader, "GET", "/session", nil, 401, "not_signed_in") // its sessions ended
	r := b.send(b.nobody, "POST", "/session", apitypes.SignIn{SignIn: "example-read-only", Password: "words from an admin"})
	me := into[apitypes.Me](t, r)
	who := person{cookie: r.cookie(), csrf: me.CsrfToken}
	if !me.MustChange {
		t.Error("the page does not learn that the password must change")
	}
	b.wants(who, "GET", "/labels", nil, 403, "must_change")
	b.wants(who, "PUT", "/session/password", apitypes.PasswordChange{Old: "words from an admin", New: "short"}, 400, "invalid")
	if r := b.send(who, "PUT", "/session/password", apitypes.PasswordChange{Old: "words from an admin", New: "chosen by the person"}); r.status != 204 {
		t.Fatalf("%d %s", r.status, r.body)
	}
	if r := b.send(who, "GET", "/labels", nil); r.status != 200 {
		t.Errorf("%d %s", r.status, r.body)
	}
}

// TestTheSocket: the kernel says who root is. Nobody else is an admin there, whatever he sends.
func TestTheSocket(t *testing.T) {
	b := newBench(t)
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", b.socket)
	}}}
	r := b.request(b.nobody, "GET", "/accounts", nil)
	if got := b.do(client, r); got.status != 200 {
		t.Errorf("root lists the accounts: %d %s", got.status, got.body)
	}
	r = b.request(b.nobody, "POST", "/labels", apitypes.LabelInput{Name: "By root", Ranges: []string{}, Enabled: true})
	if got := b.do(client, r); got.status != 201 {
		t.Errorf("root makes a label: %d %s", got.status, got.body)
	}
	r = b.request(b.nobody, "POST", "/dashboards", apitypes.DashboardInput{Name: "Ours", Enabled: true, Content: apitypes.DashboardContent{Panels: []apitypes.Panel{}}})
	if got := b.do(client, r); got.status != 422 {
		t.Errorf("root owns a dashboard: %d %s", got.status, got.body)
	}
	b.s.RootID = uint32(os.Getuid()) + 1
	client.CloseIdleConnections()
	r = b.request(b.nobody, "GET", "/accounts", nil)
	r.Header.Set("X-Forwarded-For", "127.0.0.1")
	if got := b.do(client, r); got.status != 401 {
		t.Errorf("another user of the server is root: %d %s", got.status, got.body)
	}
	r = b.request(b.reader, "GET", "/session", nil)
	if got := b.do(client, r); got.status != 200 || into[apitypes.Me](t, got).Role != "read-only" {
		t.Errorf("a person with a session of his own: %d %s", got.status, got.body)
	}
}

func TestWhoReadsTheFigures(t *testing.T) {
	b := newBench(t)
	r := b.send(b.nobody, "GET", "/metrics", nil)
	if r.status != 200 || !strings.Contains(string(r.body), "flo_flow_database_up 1") || strings.Contains(string(r.body), "flo_newest_age_seconds") {
		t.Errorf("%d %s", r.status, r.body)
	}
	if r := b.from(b.nobody, "GET", "/metrics", nil, map[string]string{"X-Forwarded-For": "198.51.100.9"}); r.status != 401 {
		t.Errorf("a stranger behind the proxy reads them: %d %s", r.status, r.body)
	}
	if r := b.from(b.reader, "GET", "/metrics", nil, map[string]string{"X-Forwarded-For": "198.51.100.9"}); r.status != 200 {
		t.Errorf("a person who is signed in: %d %s", r.status, r.body)
	}
}
