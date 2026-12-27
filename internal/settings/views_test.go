package settings

import (
	"strconv"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// A view can name a range that only the watch list names by its number, its prefix or in its search text. Each says as much as
// the class (D-26). A read-only account does not learn that there is such a view.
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
		s, err := b.CreateShare(b.ctx, b.operator, 0, apitypes.ShareInput{Page: "/hosts/203.0.113.8", Focus: x.focus, Options: map[string]any{"pick": "203.0.113.8"}})
		must(t, err)
		if s.Options == nil {
			t.Errorf("%s: an operator sees %+v", name, s)
		}
		if _, err = b.OpenShare(b.ctx, b.readOnly, s.Code); (codeOf(err) == "not_found") != x.hidden {
			t.Errorf("%s: a reader opens the link: %v", name, err)
		}
		ask := map[string]any{"search": x.focus.Search, "selection": x.focus.Selection}
		for what, p := range map[string]apitypes.Panel{"query": {Query: apitypes.Query{Search: x.focus.Search, Selection: x.focus.Selection}}, "ask": {Ask: ask}} {
			p.Id, p.Title, p.Visual = "p1", "Case 1234", "number"
			p.Width, p.Height = 4, 2
			d, _, err := b.Dashboards.Create(b.ctx, b.operator, apitypes.DashboardInput{Name: name + what, Shared: true, Enabled: true, Content: apitypes.DashboardContent{Panels: []apitypes.Panel{p}}}, false)
			must(t, err)
			d, err = b.Dashboards.Get(b.ctx, b.readOnly, d.Id)
			must(t, err)
			if len(d.Content.Panels) == 0 != x.hidden {
				t.Errorf("%s, %s: the reader sees %+v", name, what, d.Content.Panels)
			}
		}
		d, _, err := b.Dashboards.Create(b.ctx, b.operator, apitypes.DashboardInput{Name: name, Shared: true, Enabled: true, Content: apitypes.DashboardContent{Focus: x.focus}}, false)
		must(t, err)
		if _, err := b.Dashboards.Get(b.ctx, b.readOnly, d.Id); (codeOf(err) == "not_found") != x.hidden {
			t.Errorf("%s: a reader opens a dashboard with this selection: %v", name, err)
		}
		r, _, err := b.AlertRules.Create(b.ctx, b.operator, apitypes.AlertRuleInput{Name: name, Kind: "traffic", Severity: "warning", Content: apitypes.RuleContent{Over: 1, Focus: x.focus}, Enabled: true}, false)
		must(t, err)
		if _, err = b.AlertRules.Get(b.ctx, b.readOnly, r.Id); (codeOf(err) == "not_found") != x.hidden {
			t.Errorf("%s: a reader asks for the alert rule: %v", name, err)
		}
	}
}

// A link also has a page and options. Each can name a watched host by itself. The page of an IPv6 host comes in two forms.
func TestAReaderSeesNoLinkToAWatchedHost(t *testing.T) {
	b := newBench(t)
	for _, prefix := range []string{"203.0.113.9/32", "2001:db8:42::7/128"} {
		_, _, err := b.Watched.Create(b.ctx, b.operator, threat(prefix), false)
		must(t, err)
	}
	for _, x := range []struct {
		page, pick, want string
	}{
		{"/hosts/203.0.113.8", "203.0.113.8", ""}, {"/hosts/203.0.113.9", "", "not_found"}, {"/explore", "203.0.113.9", "not_found"},
		{"/hosts/2001:db8:42::8", "", ""}, {"/hosts/2001:db8:42::7", "", "not_found"}, {"/servers/2001:DB8:42:0::7", "", "not_found"}, {"/hosts/2001%3Adb8%3A42%3A%3A7", "", "not_found"},
	} {
		s, err := b.CreateShare(b.ctx, b.operator, 0, apitypes.ShareInput{Page: x.page, Options: map[string]any{"pick": x.pick}})
		must(t, err)
		if _, err = b.OpenShare(b.ctx, b.readOnly, s.Code); codeOf(err) != x.want {
			t.Errorf("%s with %q: a reader gets %v, want %q", x.page, x.pick, err, x.want)
		}
	}
	for _, page := range []string{"//example.com", "/%2Fexample.com", "/hosts/%", "/hosts/%00", "https://example.com"} {
		_, err := b.CreateShare(b.ctx, b.operator, 0, apitypes.ShareInput{Page: page})
		b.wants(err, "invalid")
	}
}

// The hosts in the body of a question are a part of what a panel shows.
func TestAReaderSeesNoPanelOfAWatchedHost(t *testing.T) {
	b := newBench(t)
	_, _, err := b.Watched.Create(b.ctx, b.operator, threat("203.0.113.9/32"), false)
	must(t, err)
	for host, want := range map[string]int{"203.0.113.9": 0, "203.0.113.8": 1} {
		p := apitypes.Panel{Id: "p1", Title: "Circuits", Visual: "table", Width: 4, Height: 2, Source: "listCircuitUse", Ask: map[string]any{"open": []string{host}}}
		d, _, err := b.Dashboards.Create(b.ctx, b.operator, apitypes.DashboardInput{Name: host, Shared: true, Enabled: true, Content: apitypes.DashboardContent{Panels: []apitypes.Panel{p}}}, false)
		must(t, err)
		d, err = b.Dashboards.Get(b.ctx, b.readOnly, d.Id)
		must(t, err)
		if got := len(d.Content.Panels); got != want {
			t.Errorf("%s: a reader sees %d panels, want %d", host, got, want)
		}
	}
}

// A range that a source names too shows as if nothing were watched. When only the watch list names it, also after its watch has
// ended, nothing about it shows.
func TestARuleFollowsTheWatchList(t *testing.T) {
	b := newBench(t)
	e := b.entry(apitypes.RangeEntryInput{Prefix: "203.0.113.64/27", Scope: "internet", Class: "extranet"})
	r, _, err := b.AlertRules.Create(b.ctx, b.operator, apitypes.AlertRuleInput{Name: "Partner", Kind: "traffic", Severity: "warning", Content: apitypes.RuleContent{Over: 1, Focus: apitypes.Focus{Search: "203.0.113.64/27"}}, Enabled: true}, false)
	must(t, err)
	d, _, err := b.Dashboards.Create(b.ctx, b.operator, apitypes.DashboardInput{Name: "Partner", Shared: true, Enabled: true, Content: apitypes.DashboardContent{Focus: apitypes.Focus{Search: "203.0.113.64/27"}}}, false)
	must(t, err)
	seen := func(want string) {
		t.Helper()
		if _, err := b.Dashboards.Get(b.ctx, b.readOnly, d.Id); codeOf(err) != want {
			t.Errorf("the dashboard: %v, want %q", err, want)
		}
		_, err := b.AlertRules.Get(b.ctx, b.readOnly, r.Id)
		b.wants(err, want)
	}
	seen("")
	w, _, err := b.Watched.Create(b.ctx, b.operator, threat("203.0.113.64/27"), false)
	must(t, err)
	seen("")
	if r := rangeOf(b.published(), "203.0.113.64/27"); r.WatchOnly || !r.Class.Restricted() {
		t.Errorf("a source names it too: %+v", r)
	}
	must(t, b.Entries.Delete(b.ctx, b.admin, e.Id, e.Revision))
	seen("not_found")
	number := rangeOf(b.published(), "203.0.113.64/27").Number
	must(t, b.Watched.Delete(b.ctx, b.admin, w.Id, w.Revision))
	seen("not_found")
	for _, r := range b.published().Ranges {
		if r.Number == number && (r.Ended == nil || !r.WatchOnly || r.Class.Restricted()) {
			t.Errorf("the range that has ended is %+v", r)
		}
	}
	b.entry(apitypes.RangeEntryInput{Prefix: "203.0.113.64/27", Scope: "internet"})
	seen("") // it has a new number, and is known from elsewhere
}

// A pin holds a question and the answer that an operator got. Neither tells a read-only account what is watched.
func TestAReaderSeesNoPinAboutAWatchedRange(t *testing.T) {
	b := newBench(t)
	b.entry(apitypes.RangeEntryInput{Prefix: "203.0.113.64/27", Scope: "internet"})
	for _, p := range []string{"203.0.113.9/32", "203.0.113.64/27"} {
		_, _, err := b.Watched.Create(b.ctx, b.operator, threat(p), false)
		must(t, err)
	}
	number := func(prefix string) string { return strconv.Itoa(int(rangeOf(b.published(), prefix).Number)) }
	v, _, err := b.Investigations.Create(b.ctx, b.operator, apitypes.InvestigationInput{Title: "Case"}, false)
	must(t, err)
	ranking := func(column, id string) map[string]any {
		return map[string]any{"columns": []string{"near.site", column}, "rows": []any{map[string]any{"key": []any{map[string]any{"id": "1"}, map[string]any{"id": id}}}}}
	}
	shown := 0
	for _, x := range []struct {
		source      apitypes.PinInputSource
		ask, answer map[string]any
		hidden      bool
	}{
		{"query", map[string]any{"search": "far.class:threat"}, nil, true}, {"query", map[string]any{"search": "203.0.113.64/27"}, nil, false}, {"listContacts", nil, nil, true},
		{"getPath", map[string]any{"a": "S01", "b": "203.0.113.9"}, nil, true}, {"query", nil, ranking("far.class", "threat"), true}, {"query", nil, ranking("far.class", "internet"), false},
		{"query", nil, ranking("far.range", number("203.0.113.9/32")), true}, {"query", nil, ranking("far.range", number("203.0.113.64/27")), false}, {"query", nil, ranking("far.port", number("203.0.113.9/32")), false},
		{"listConversations", nil, map[string]any{"items": []any{map[string]any{"far": map[string]any{"class": "threat"}}}}, true},
		{"listConversations", nil, map[string]any{"items": []any{map[string]any{"far": map[string]any{"range": map[string]any{"kind": "range", "id": number("203.0.113.9/32")}}}}}, true},
	} {
		v, err = b.AddPin(b.ctx, b.operator, v.Id, v.Revision, apitypes.Pin{Source: apitypes.PinSource(x.source), Ask: x.ask, Answer: x.answer})
		must(t, err)
		if !x.hidden {
			shown++
		}
		got, err := b.Investigations.Get(b.ctx, b.readOnly, v.Id)
		must(t, err)
		if len(got.Pins) != shown {
			t.Errorf("after the pin %s %v %v a reader sees %d pins, want %d", x.source, x.ask, x.answer, len(got.Pins), shown)
		}
	}
	if len(v.Pins) != 11 {
		t.Errorf("an operator sees %d pins", len(v.Pins))
	}
}

// Whoever tries a range in a link of their own must not learn from the answer that it is watched.
func TestAReaderCannotAskWhatIsWatched(t *testing.T) {
	b := newBench(t)
	_, _, err := b.Watched.Create(b.ctx, b.operator, threat("203.0.113.9/32"), false)
	must(t, err)
	for _, prefix := range []string{"203.0.113.9/32", "203.0.113.8/32"} {
		s, err := b.CreateShare(b.ctx, b.readOnly, 0, apitypes.ShareInput{Page: "/explore", Focus: apitypes.Focus{Search: prefix}})
		must(t, err)
		if s.Focus.Search != prefix {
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
