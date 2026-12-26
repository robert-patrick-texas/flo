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
		"a host": {apitypes.Focus{Search: "203.0.113.9"}, false}, "a range beside it": {apitypes.Focus{Search: "range:203.0.113.8/32"}, false},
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
