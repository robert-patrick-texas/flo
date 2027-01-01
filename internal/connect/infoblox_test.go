package connect

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// fakeInfoblox answers as the web API of Infoblox does: it signs people in, refuses more than 1,000 objects without
// pages, and gives the next page only for the number that it gave.
type fakeInfoblox struct {
	*httptest.Server
	objects map[string][]string // of each kind and view, as JSON
	asked   []string
	signIns int
	pages   map[string]string // number of a page to kind, view and place
	repeat  bool              // each page begins with the last object of the page before
}

func newFakeInfoblox(t *testing.T) *fakeInfoblox {
	f := &fakeInfoblox{objects: map[string][]string{}, pages: map[string]string{}}
	f.Server = httptest.NewTLSServer(f)
	t.Cleanup(f.Close)
	return f
}

func (f *fakeInfoblox) add(kind, view, network, attributes string) {
	key := kind + " " + view
	f.objects[key] = append(f.objects[key], fmt.Sprintf(`{"_ref": "%s/ZG5z:%s/%s", "network": "%s", "extattrs": {%s}}`, kind, url.PathEscape(network), view, network, attributes))
}

func (f *fakeInfoblox) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, text string) {
		w.WriteHeader(status)
		fmt.Fprintf(w, `{"Error": "AdmConProtoError: %s", "code": "Client.Ibap.Proto", "text": "%s"}`, text, text)
	}
	if user, password, _ := r.BasicAuth(); user != "flo-read" || password != "made-up" {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, "<html>Authorization Required</html>")
		return
	}
	if _, err := r.Cookie("ibapauth"); err != nil {
		f.signIns++
		http.SetCookie(w, &http.Cookie{Name: "ibapauth", Value: "session", Path: "/", Secure: true})
	}
	kind, ok := strings.CutPrefix(r.URL.Path, "/wapi/v2.7/")
	f.asked = append(f.asked, kind)
	q := r.URL.Query()
	view, at := q.Get("network_view"), 0
	if id := q.Get("_page_id"); id != "" {
		place, known := f.pages[id]
		if !known || len(q) != 1 {
			fail(http.StatusBadRequest, "Invalid page ID")
			return
		}
		fmt.Sscan(place, &kind, &view, &at)
	} else if !ok || q.Get("_return_fields") != "network,extattrs" || q.Get("_paging") != "1" || q.Get("_return_as_object") != "1" {
		fail(http.StatusBadRequest, "Unknown argument")
		return
	} else if n, _ := strconv.Atoi(q.Get("_max_results")); n < 1 || n > 1000 {
		fail(http.StatusBadRequest, "Result set too large")
		return
	}
	all := f.objects[kind+" "+view]
	end, next := min(at+1000, len(all)), ""
	if end < len(all) {
		id := fmt.Sprintf("page-%d", len(f.pages))
		f.pages[id], next = fmt.Sprint(kind, " ", view, " ", end), `, "next_page_id": "`+id+`"`
		if f.repeat {
			f.pages[id] = fmt.Sprint(kind, " ", view, " ", end-1)
		}
	}
	fmt.Fprintf(w, `{"result": [%s]%s}`, strings.Join(all[at:end], ", "), next)
}

func (f *fakeInfoblox) source(options string) Source {
	s := Source{Kind: "infoblox", Name: "Infoblox", Address: f.URL + "/", User: "flo-read", Secret: "made-up"}
	if options != "" {
		if err := json.Unmarshal([]byte(options), &s.Options); err != nil {
			panic(err)
		}
	}
	return s
}

func (f *fakeInfoblox) read(t *testing.T, s Source) (*model.Import, error) {
	t.Helper()
	in, err := New(s, f.Client())
	if err != nil {
		return nil, err
	}
	return in.ReadSource(t.Context())
}

func rangeText(r model.SourceRange) string {
	text := r.Prefix.String()
	for _, f := range []struct {
		name  string
		value *string
	}{{"site", r.Site}, {"organization", r.Organization}, {"function", r.Function}} {
		if f.value != nil {
			text += " " + f.name + "=" + *f.value
		}
	}
	if r.Scope != nil {
		text += " scope=" + r.Scope.String()
	}
	if r.Class != nil {
		text += " class=" + r.Class.String()
	}
	if len(r.Tags) > 0 {
		text += fmt.Sprint(" ", r.Tags)
	}
	return text
}

func TestInfoblox(t *testing.T) {
	f := newFakeInfoblox(t)
	f.add("networkcontainer", "default", "0.0.0.0/0", "")
	f.add("networkcontainer", "default", "192.0.2.0/24", `"Site": {"value": "S01"}, "Owner": {"value": "SECRET-not-asked"}`)
	f.add("network", "default", "192.0.2.0/26", `"Site": {"inheritance_source": {"_ref": "x"}, "value": "S01"}, "Unit": {"value": ["ops-field"]}, "VLAN": {"value": 120}`)
	f.add("network", "default", "192.0.2.64/26", `"Use": {"value": "voice"}, "Site": {"value": "none"}, "Trust": {"value": "extranet"}, "Kind": {"value": "private"}`)
	f.add("network", "laboratory", "192.0.2.0/26", `"Site": {"value": "S99"}`)
	f.add("ipv6networkcontainer", "default", "2001:db8::/32", "")
	f.add("ipv6network", "default", "2001:db8:42::/64", `"Site": {"value": "S02"}`)
	got, err := f.read(t, f.source(`{"view": "default", "fields": {"site": "Site", "organization": "Unit", "function": "Use", "class": "Trust", "scope": "Kind", "tag:vlan": "VLAN"}}`))
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for _, r := range got.Ranges {
		if r.Source != "Infoblox" {
			t.Errorf("%s comes from %q", r.Prefix, r.Source)
		}
		all = append(all, rangeText(r))
	}
	same(t, "ranges", all, []string{
		"192.0.2.0/26 site=S01 organization=ops-field map[vlan:120]",
		"192.0.2.64/26 site= function=voice scope=private class=extranet",
		"192.0.2.0/24 site=S01",
		"2001:db8:42::/64 site=S02",
		"2001:db8::/32",
	})
	if len(got.Mistakes) != 0 || f.signIns != 1 {
		t.Errorf("mistakes %v, and %d sign-ins", got.Mistakes, f.signIns)
	}
	// As it comes, flo reads the attribute Site of the view default.
	if got, err := f.read(t, f.source("")); err != nil || len(got.Ranges) != 5 || *got.Ranges[0].Site != "S01" || got.Ranges[0].Organization != nil {
		t.Errorf("without options: %v, %v", got, err)
	}
	if got.Sites != nil || got.Servers != nil {
		t.Error("lists that Infoblox does not have must be nil, or the worker would remove what others say")
	}
}

func TestInfobloxPages(t *testing.T) {
	for _, repeat := range []bool{false, true} {
		f := newFakeInfoblox(t)
		f.repeat = repeat
		for i := range 2500 {
			f.add("network", "default", fmt.Sprintf("198.18.%d.%d/32", i/256, i%256), `"Site": {"value": "S01"}`)
		}
		got, err := f.read(t, f.source(""))
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Ranges) != 2500 || len(got.Mistakes) != 0 {
			t.Errorf("repeat %t: %d ranges, want 2500, and mistakes %v", repeat, len(got.Ranges), got.Mistakes)
		}
		if n := len(slices.DeleteFunc(slices.Clone(f.asked), func(k string) bool { return k != "network" })); n != 3 {
			t.Errorf("repeat %t: %d pages, want 3", repeat, n)
		}
	}
}

// A page that names itself as the next one would never end.
func TestInfobloxPagesEnd(t *testing.T) {
	asked := 0
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked++
		fmt.Fprint(w, `{"result": [{"network": "192.0.2.0/24"}], "next_page_id": "again"}`)
	}))
	defer s.Close()
	in, err := New(Source{Kind: "infoblox", Name: "Infoblox", Address: s.URL, User: "flo", Secret: "made-up"}, s.Client())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := in.ReadSource(t.Context()); err == nil || !strings.Contains(err.Error(), "more than 200 pages") || asked != 201 {
		t.Errorf("%v after %d pages", err, asked)
	}
}

func TestInfobloxMistakes(t *testing.T) {
	f := newFakeInfoblox(t)
	f.add("network", "default", "192.0.2.0/26", `"Site": {"value": ["S01", "S02"]}, "Trust": {"value": "threat"}, "Kind": {"value": "inside"}`)
	f.add("network", "default", "192.0.2.64/26", `"Site": {"value": "`+strings.Repeat("x", 65)+`"}`)
	f.add("network", "default", "192.0.2.128/26", `"Site": {"value": "`+strings.Repeat("é", 64)+`"}`)
	got, err := f.read(t, f.source(`{"fields": {"site": "Site", "class": "Trust", "scope": "Kind"}}`))
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for _, m := range got.Mistakes {
		all = append(all, m.Field+": "+m.Message)
	}
	same(t, "mistakes", all, []string{
		"class: the attribute Trust of 192.0.2.0/26 in Infoblox names a watched or a threat range: keep those on the page Security, which not everybody sees",
		`scope: the attribute Kind of 192.0.2.0/26 in Infoblox "inside" is not a scope: use one of private, registered-internal, registered-no-nat, firewall-nat, internet, none`,
		"site: the attribute Site of 192.0.2.0/26 in Infoblox has several values, and flo takes one: keep one, or use another attribute",
		"site: the attribute Site of 192.0.2.64/26 in Infoblox is not a plain text of 64 characters at most",
	})
}

// Without a word, a new name of an attribute would take the site of every network away.
func TestInfobloxAttributeThatNobodyHas(t *testing.T) {
	f := newFakeInfoblox(t)
	f.add("network", "default", "192.0.2.0/26", `"Site": {"value": "S01"}, "Unit": {"value": ""}`)
	for options, want := range map[string]string{
		`{"fields": {"site": "Siet", "organization": "Unit"}}`: "site comes from the attribute Siet, and no network in Infoblox has it",
		`{"fields": {"site": "site"}}`:                         "site comes from the attribute site, and",
		`{"fields": {}}`:                                       "",
		"":                                                     "",
	} {
		got, err := f.read(t, f.source(options))
		if err != nil {
			t.Fatal(err)
		}
		text := ""
		for _, m := range got.Mistakes {
			text += m.Field + " " + m.Message
		}
		if !strings.HasPrefix(text, want) || (want == "") != (text == "") {
			t.Errorf("%s: %q, want %q", options, text, want)
		}
	}
}

// The proxy is for what leaves the server. It would see the password of Infoblox.
func TestInfobloxWithoutProxy(t *testing.T) {
	f := newFakeInfoblox(t)
	f.add("network", "default", "192.0.2.0/26", `"Site": {"value": "S01"}`)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("the proxy was asked for %s", r.Host)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer proxy.Close()
	web := f.Client()
	web.Transport.(*http.Transport).Proxy = func(*http.Request) (*url.URL, error) { return url.Parse(proxy.URL) }
	in, err := New(f.source(""), web)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := in.ReadSource(t.Context()); err != nil || len(got.Ranges) != 1 {
		t.Errorf("%v, %v", got, err)
	}
	if web.Transport.(*http.Transport).Proxy == nil {
		t.Error("the client for the Internet lost its proxy")
	}
}

func TestInfobloxLimits(t *testing.T) {
	network := `{"network": "%s", "extattrs": {"Site": {"value": "%s"}}}`
	for _, c := range []struct {
		site, want string
		mistakes   int
	}{{"S01", "more than 200000 networks", 0}, {strings.Repeat("é", 65), "", maxMistakes}} {
		s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			q, page, kind := r.URL.Query(), 0, strings.TrimPrefix(r.URL.Path, "/wapi/v2.7/")
			fmt.Sscanf(q.Get("_page_id"), "%d", &page)
			var all []string
			for i := range pageSize {
				n := page*pageSize + i
				if kind != "network" {
					n += 1 << 22
				}
				all = append(all, fmt.Sprintf(network, fmt.Sprintf("10.%d.%d.%d/32", n>>16, n>>8&255, n&255), c.site))
			}
			next := ""
			if page < 149 && c.mistakes == 0 {
				next = fmt.Sprintf(`, "next_page_id": "%d"`, page+1)
			}
			fmt.Fprintf(w, `{"result": [%s]%s}`, strings.Join(all, ","), next)
		}))
		defer s.Close()
		in, err := New(Source{Kind: "infoblox", Address: s.URL, User: "flo", Secret: "made-up"}, s.Client())
		if err != nil {
			t.Fatal(err)
		}
		got, err := in.ReadSource(t.Context())
		if c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) || c.want == "" && (err != nil || len(got.Mistakes) != c.mistakes) {
			t.Errorf("%v, want %q or %d mistakes", err, c.want, c.mistakes)
		}
	}
}

// A page without an end does not fill the memory.
func TestAPageOfInfobloxHasALimit(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"result": [`)
		for spaces := bytes.Repeat([]byte(" "), 1<<20); r.Context().Err() == nil; {
			w.Write(spaces)
		}
	}))
	defer s.Close()
	in, err := New(Source{Kind: "infoblox", Address: s.URL, User: "flo", Secret: "made-up"}, s.Client())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := in.ReadSource(t.Context()); err == nil || !strings.Contains(err.Error(), "larger than 64 MB") {
		t.Error(err)
	}
}

func TestInfobloxSaysWhatFailed(t *testing.T) {
	f := newFakeInfoblox(t)
	f.add("network", "default", "192.0.2.0/26", "")
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("the password went to another server")
		}
	}))
	defer other.Close()
	away := httptest.NewTLSServer(http.RedirectHandler(other.URL, http.StatusFound))
	defer away.Close()
	for _, c := range []struct {
		name   string
		change func(*Source)
		want   string
	}{
		{"a wrong password", func(s *Source) { s.Secret = "wrong-one" }, "401 Unauthorized: look at the user, the password and its rights"},
		{"a view that is not there", func(s *Source) { s.Options = map[string]any{"view": "nowhere"} }, "no network in the view nowhere"},
		{"no https", func(s *Source) { s.Address = "http://infoblox.example.com" }, "must begin with https://"},
		{"no password", func(s *Source) { s.Secret = "" }, "needs a user and a password"},
		{"a wrong option", func(s *Source) { s.Options = map[string]any{"veiw": "default"} }, "the option veiw does not belong"},
		{"a wrong field", func(s *Source) { s.Options = map[string]any{"fields": map[string]any{"owner": "Owner"}} }, `the option fields has "owner"`},
		{"another address", func(s *Source) { s.Address = away.URL }, "gives the password to no other"},
	} {
		s := f.source("")
		c.change(&s)
		_, err := f.read(t, s)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		} else if strings.Contains(err.Error(), "made-up") || strings.Contains(err.Error(), "wrong-one") {
			t.Errorf("%s: the error holds the password: %v", c.name, err)
		}
	}
	if _, err := New(f.source(""), http.DefaultClient); err != nil {
		t.Fatal(err)
	}
	in, _ := New(f.source(""), &http.Client{})
	if _, err := in.ReadSource(t.Context()); err == nil || !strings.Contains(err.Error(), "network.ca_file") {
		t.Errorf("a certificate that flo does not trust: %v", err)
	}
}
