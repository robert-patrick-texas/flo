package settings

import (
	"strconv"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// A view can name a watched range by its number, its prefix or in its search text. Each says as much as the class (D-26).
func TestAReaderSeesNoNameOfAWatchedRange(t *testing.T) {
	b := newBench(t)
	number := func(prefix string) string { return strconv.Itoa(int(rangeOf(b.published(), prefix).Number)) }
	b.entry(apitypes.RangeEntryInput{Prefix: "198.18.1.0/24"})
	b.label("Unwatched kiosks", "198.18.2.0/24")
	for _, prefix := range []string{"203.0.113.9/32", "2001:db8:42::/48"} {
		_, _, err := b.Watched.Create(b.ctx, b.operator, threat(prefix), false)
		must(t, err)
	}
	term := func(field, value string) apitypes.Focus {
		return apitypes.Focus{Selection: []apitypes.Term{{Field: field, Values: []string{"198.18.7.0/24", value}}}}
	}
	for name, x := range map[string]struct {
		focus  apitypes.Focus
		hidden bool
	}{
		"its number": {term("far.range", number("203.0.113.9/32")), true}, "its prefix": {term("address", "203.0.113.9/32"), true}, "its class": {term("far.class", "threat"), true},
		"another range": {term("far.range", number("198.18.1.0/24")), false}, "a port with the number of the range": {term("port", number("203.0.113.9/32")), false},
		"range:": {apitypes.Focus{Search: `port:443 -far.range:198.18.1.0/24,"203.0.113.9/32"`}, true}, "IPv6": {apitypes.Focus{Search: "2001:DB8:42:0::/48"}, true}, "range: of IPv6": {apitypes.Focus{Search: "Range:2001:db8:42::1/48"}, true},
		"a range beside it": {apitypes.Focus{Search: "range:203.0.113.8/32"}, false}, "a host beside it": {apitypes.Focus{Search: "203.0.113.8 host:203.0.113.90"}, false},
		"its one address": {apitypes.Focus{Search: "203.0.113.9"}, true}, "host:": {apitypes.Focus{Search: "port:443 host:203.0.113.9"}, true}, "the host": {term("far.host", "203.0.113.9"), true}, "address without /32": {term("address", "::ffff:203.0.113.9"), true},
		"quotes": {apitypes.Focus{Search: `"203.0.113.9/32"`}, true}, "not, in quotes": {apitypes.Focus{Search: `-"203.0.113.9/32"`}, true}, "IPv6 in quotes": {apitypes.Focus{Search: `"2001:db8:42::/48"`}, true}, "empty quotes": {apitypes.Focus{Search: `""203.0.113.9/32`}, true},
		"the class as a word": {apitypes.Focus{Search: "port:443 -Threat"}, true}, "class:": {apitypes.Focus{Search: "far.class:watched"}, true}, "a word that flo does not know": {apitypes.Focus{Search: "nothing:203.0.113.9/32"}, true},
		"a label with the letters": {apitypes.Focus{Search: `label:unwatched-kiosks -label:"Unwatched kiosks" unwatched-kiosks`}, false},
	} {
		s, err := b.CreateShare(b.ctx, b.operator, 0, apitypes.ShareInput{Page: "/hosts/203.0.113.9", Focus: x.focus, Options: map[string]any{"pick": "203.0.113.9"}})
		must(t, err)
		if s.Hidden || s.Options == nil {
			t.Errorf("%s: an operator sees %+v", name, s)
		}
		s, err = b.OpenShare(b.ctx, b.readOnly, s.Code)
		must(t, err)
		if s.Hidden != x.hidden || x.hidden && (s.Page != "/hosts" || strings.Contains(text(t, s), "203.0.113.9")) {
			t.Errorf("%s: a reader sees %s", name, text(t, s))
		}
		ask := map[string]any{"search": x.focus.Search, "selection": x.focus.Selection}
		for what, p := range map[string]apitypes.Panel{"query": {Query: apitypes.Query{Search: x.focus.Search, Selection: x.focus.Selection}}, "ask": {Ask: ask}} {
			p.Id, p.Title, p.Visual = "p1", "Case 1234", "number"
			p.Width, p.Height = 4, 2
			d, _, err := b.Dashboards.Create(b.ctx, b.operator, apitypes.DashboardInput{Name: name + what, Shared: true, Enabled: true, Content: apitypes.DashboardContent{Panels: []apitypes.Panel{p}}}, false)
			must(t, err)
			d, err = b.Dashboards.Get(b.ctx, b.readOnly, d.Id)
			must(t, err)
			if got := d.Content.Panels[0].Title == "Hidden"; got != x.hidden {
				t.Errorf("%s, %s: the panel is hidden: %v", name, what, got)
			}
		}
		r, _, err := b.AlertRules.Create(b.ctx, b.operator, apitypes.AlertRuleInput{Name: name, Kind: "traffic", Severity: "warning", Content: apitypes.RuleContent{Over: 1, Focus: x.focus}, Enabled: true}, false)
		must(t, err)
		if _, err = b.AlertRules.Get(b.ctx, b.readOnly, r.Id); (codeOf(err) == "not_found") != x.hidden {
			t.Errorf("%s: a reader asks for the alert rule: %v", name, err)
		}
	}
}

// The hosts that a graph opens are a part of what it shows.
func TestAReaderSeesNoGraphOfAWatchedHost(t *testing.T) {
	b := newBench(t)
	_, _, err := b.Watched.Create(b.ctx, b.operator, threat("203.0.113.9/32"), false)
	must(t, err)
	for host, want := range map[string]string{"203.0.113.9": "Hidden", "203.0.113.8": "Graph"} {
		p := apitypes.Panel{Id: "p1", Title: "Graph", Visual: "graph", Width: 4, Height: 2, Source: "getGraph", Ask: map[string]any{"open": []string{host}}}
		d, _, err := b.Dashboards.Create(b.ctx, b.operator, apitypes.DashboardInput{Name: host, Shared: true, Enabled: true, Content: apitypes.DashboardContent{Panels: []apitypes.Panel{p}}}, false)
		must(t, err)
		d, err = b.Dashboards.Get(b.ctx, b.readOnly, d.Id)
		must(t, err)
		if got := d.Content.Panels[0].Title; got != want {
			t.Errorf("%s: the title is %q, want %q", host, got, want)
		}
	}
}

// A range can become watched after a rule named it, and stop being so.
func TestARuleFollowsTheWatchList(t *testing.T) {
	b := newBench(t)
	b.entry(apitypes.RangeEntryInput{Prefix: "203.0.113.64/27", Scope: "internet", Class: "extranet"})
	r, _, err := b.AlertRules.Create(b.ctx, b.operator, apitypes.AlertRuleInput{Name: "Partner", Kind: "traffic", Severity: "warning", Content: apitypes.RuleContent{Over: 1, Focus: apitypes.Focus{Search: "203.0.113.64/27"}}, Enabled: true}, false)
	must(t, err)
	seen := func(want string) {
		t.Helper()
		_, err := b.AlertRules.Get(b.ctx, b.readOnly, r.Id)
		b.wants(err, want)
	}
	seen("")
	w, _, err := b.Watched.Create(b.ctx, b.operator, threat("203.0.113.64/27"), false)
	must(t, err)
	seen("not_found")
	must(t, b.Watched.Delete(b.ctx, b.admin, w.Id, w.Revision))
	seen("")
}

// Whoever tries a range in a link of their own must not learn from the answer that it is watched.
func TestAReaderCannotAskWhatIsWatched(t *testing.T) {
	b := newBench(t)
	_, _, err := b.Watched.Create(b.ctx, b.operator, threat("203.0.113.9/32"), false)
	must(t, err)
	for _, prefix := range []string{"203.0.113.9/32", "203.0.113.8/32"} {
		s, err := b.CreateShare(b.ctx, b.readOnly, 0, apitypes.ShareInput{Page: "/explore", Focus: apitypes.Focus{Search: prefix}})
		must(t, err)
		if s.Hidden || s.Focus.Search != prefix {
			t.Errorf("%s: %+v", prefix, s)
		}
	}
}

// A word without its field is read as the page reads it: a site, then a host name, then a label.
func TestALinkKnowsAShortLabel(t *testing.T) {
	b := newBench(t)
	l, site := b.label("Contractors", "198.18.1.0/24"), b.label("S01", "198.18.2.0/24")
	b.site("S01")
	host := b.label("Printers", "198.18.3.0/24")
	_, err := b.db.Exec(b.ctx, "INSERT INTO host_name (address, name, looked_up_at) VALUES ('198.18.3.7', 'printers.example.com', now())")
	must(t, err)
	codes := map[string]string{}
	for _, search := range []string{"label:contractors", "contractors", "-Contractors", "S01", "label:s01", "printers"} {
		s, err := b.CreateShare(b.ctx, b.readOnly, 0, apitypes.ShareInput{Page: "/explore", Focus: apitypes.Focus{Search: search}})
		must(t, err)
		codes[search] = s.Code
	}
	for _, x := range []*apitypes.Label{l, site, host} {
		_, _, err := b.Labels.Update(b.ctx, b.operator, x.Id, x.Revision, apitypes.LabelInput{Name: x.Name, Enabled: true}, false)
		must(t, err)
	}
	for search, want := range map[string]string{"label:contractors": "Contractors", "contractors": "Contractors", "-Contractors": "Contractors", "S01": "", "label:s01": "S01", "printers": ""} {
		s, err := b.OpenShare(b.ctx, b.readOnly, codes[search])
		must(t, err)
		got := ""
		for _, r := range s.Changed {
			got += r.Name
		}
		if got != want {
			t.Errorf("%s: %q changed, want %q", search, got, want)
		}
	}
}
