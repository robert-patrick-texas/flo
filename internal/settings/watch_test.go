package settings

import (
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func threat(prefix string) apitypes.WatchRangeInput {
	return apitypes.WatchRangeInput{Prefix: prefix, Class: "threat", Owner: "Security desk", Reason: "Ticket 1234", Enabled: true}
}

// Each range that comes into force is searched for in the stored flows, and the page shows the search for this prefix.
func TestTheSearchBackward(t *testing.T) {
	b := newBench(t)
	jobs := func(prefix string) int {
		return b.count("SELECT count(*) FROM job WHERE kind = $1 AND input->>'prefix' = $2", SearchBackward, prefix)
	}
	in := threat("203.0.113.7/32")
	in.Enabled = false
	w, _, err := b.Watched.Create(b.ctx, b.operator, in, false)
	must(t, err)
	if b.count("SELECT count(*) FROM job") != 0 {
		t.Error("a disabled range is searched for")
	}
	in.Enabled = true
	w, _, err = b.Watched.Update(b.ctx, b.operator, w.Id, w.Revision, in, false)
	must(t, err)
	if jobs("203.0.113.7/32") != 1 || w.Search.State != "waiting" {
		t.Errorf("a range that was enabled later is not searched for: %+v", w.Search)
	}
	_, err = b.db.Exec(b.ctx, "UPDATE job SET state = 'running', progress = 0.5")
	must(t, err)
	in.Prefix = "203.0.113.9/32"
	w, _, err = b.Watched.Update(b.ctx, b.operator, w.Id, w.Revision, in, false)
	must(t, err)
	if jobs("203.0.113.9/32") != 1 || w.Search.State != "waiting" {
		t.Errorf("the page shows the search for the old prefix: %+v", w.Search)
	}
	in.Reason = "Ticket 1235"
	_, _, err = b.Watched.Update(b.ctx, b.operator, w.Id, w.Revision, in, false)
	must(t, err)
	if n := b.count("SELECT count(*) FROM job"); n != 2 {
		t.Errorf("%d searches, want 2", n)
	}
}

func TestPrivateAddressesInAThreat(t *testing.T) {
	b := newBench(t)
	for _, prefix := range []string{"0.0.0.0/2", "10.0.0.0/8", "fc00::/6", "192.0.0.0/2", "100.64.1.0/24", "198.18.1.0/24"} {
		_, _, err := b.Watched.Create(b.ctx, b.operator, threat(prefix), false)
		b.wants(err, "needs_confirm")
	}
	_, _, err := b.Watched.Create(b.ctx, b.operator, threat("203.0.113.0/24"), false)
	b.wants(err, "")
	// The list here is that of the package ranges, and only its text has all of it.
	source, err := os.ReadFile("../ranges/doc.go")
	must(t, err)
	_, list, _ := strings.Cut(string(source), "privateSpace = prefixes(")
	list, _, found := strings.Cut(list, "\n\n")
	var theirs []netip.Prefix
	for _, m := range regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(list, -1) {
		theirs = append(theirs, netip.MustParsePrefix(m[1]))
	}
	ours := slices.Clone(private)
	slices.SortFunc(ours, netip.Prefix.Compare)
	slices.SortFunc(theirs, netip.Prefix.Compare)
	if !found || !slices.Equal(ours, theirs) {
		t.Errorf("private is %v, and for the collector %v", ours, theirs)
	}
}

func TestAnExpiredThreatIsOutOfForce(t *testing.T) {
	b := newBench(t)
	w, _, err := b.Watched.Create(b.ctx, b.operator, threat("203.0.113.7/32"), false)
	must(t, err)
	_, err = b.db.Exec(b.ctx, "UPDATE watch_range SET expires = current_date - 3 WHERE id = $1", w.Id)
	must(t, err)
	_, err = b.Republish(b.ctx)
	must(t, err)
	if r := rangeOf(b.published(), "203.0.113.7/32"); r != nil {
		t.Errorf("the range expired three days ago, and the collector has %+v", r)
	}
}

// D-26 holds for the selection of a view too: it says what is watched.
func TestAReaderSeesNoWatchedSelection(t *testing.T) {
	b := newBench(t)
	secret := apitypes.Query{Kind: "total", View: "both", Selection: []apitypes.Term{{Field: "far.class", Values: []string{"threat"}}}}
	in := apitypes.DashboardInput{Name: "Ours", Shared: true, Enabled: true, Content: apitypes.DashboardContent{Focus: apitypes.Focus{Search: "class:threat to 203.0.113.9"},
		Panels: []apitypes.Panel{{Id: "p1", Title: "Case 1234", Visual: "number", Width: 4, Height: 2, Query: secret},
			{Id: "p2", Title: "All", Visual: "number", Width: 4, Height: 2, Query: apitypes.Query{Kind: "total", View: "both", Search: "port:443"}},
			{Id: "p3", Title: "Graph", Visual: "graph", Width: 4, Height: 2, Source: "getGraph", Ask: map[string]any{"selection": []any{map[string]any{"field": "class", "values": []any{"watched"}}}}}}}}
	d, _, err := b.Dashboards.Create(b.ctx, b.operator, in, false)
	must(t, err)
	seen := func(who audit.Actor) string {
		one, err := b.Dashboards.Get(b.ctx, who, d.Id)
		must(t, err)
		all, err := b.Dashboards.List(b.ctx, who, Filter{})
		must(t, err)
		saved, err := b.History(b.ctx, who, "dashboard", d.Id)
		must(t, err)
		return text(t, one) + text(t, all) + text(t, saved)
	}
	got := seen(b.readOnly)
	for _, word := range []string{`"threat"`, "class:", "203.0.113.9", "Case 1234", `"watched"`} {
		if strings.Contains(got, word) {
			t.Errorf("a reader sees %s", word)
		}
	}
	if strings.Count(got, "port:443") != 3 || strings.Count(seen(b.operator), "Case 1234") != 3 {
		t.Error("a panel is hidden that nobody has to hide")
	}
	// Only a rule of the kind contact names ranges, and readers never see one.
	w, _, err := b.Watched.Create(b.ctx, b.operator, threat("203.0.113.9/32"), false)
	must(t, err)
	_, _, err = b.AlertRules.Create(b.ctx, b.operator, apitypes.AlertRuleInput{Name: "Suspect host", Kind: "fan-out", Severity: "warning", Content: apitypes.RuleContent{Contacts: 100, Ranges: []int64{w.Id}}, Enabled: true}, false)
	b.wants(err, "invalid")
}

// An operator may change the shared dashboard of another person, and would lose it by taking the share away.
func TestWhoStopsSharing(t *testing.T) {
	b := newBench(t)
	in := apitypes.DashboardInput{Name: "Ours", Shared: true, Enabled: true, Content: apitypes.DashboardContent{Panels: []apitypes.Panel{}}}
	d, _, err := b.Dashboards.Create(b.ctx, b.admin, in, false)
	must(t, err)
	in.Shared = false
	_, _, err = b.Dashboards.Update(b.ctx, b.operator, d.Id, 1, in, false)
	b.wants(err, "not_possible")
	_, _, err = b.Dashboards.Update(b.ctx, b.admin, d.Id, 1, in, false)
	b.wants(err, "")
}

func TestTheLastPinGoes(t *testing.T) {
	b := newBench(t)
	v, _, err := b.Investigations.Create(b.ctx, b.operator, apitypes.InvestigationInput{Title: "S14 slow", Open: true}, false)
	must(t, err)
	v, err = b.AddPin(b.ctx, b.operator, v.Id, v.Revision, apitypes.Pin{Title: "Chart"})
	must(t, err)
	in := apitypes.InvestigationInput{Title: v.Title, Open: true}
	for _, x := range []struct {
		keep  []apitypes.PinChange
		pins  int
		title string
		more  int64
	}{{[]apitypes.PinChange{{Id: "n1", Title: "Chart"}}, 1, "Chart", 0}, {[]apitypes.PinChange{{Id: "n1", Title: "Better"}}, 1, "Better", 1}, {nil, 1, "Better", 0}, {[]apitypes.PinChange{}, 0, "", 1}, {[]apitypes.PinChange{}, 0, "", 0}} {
		in.KeepPins = x.keep
		was := v.Revision
		v, _, err = b.Investigations.Update(b.ctx, b.operator, v.Id, v.Revision, in, false)
		must(t, err)
		if len(v.Pins) != x.pins || x.pins > 0 && v.Pins[0].Title != x.title || v.Revision != was+x.more {
			t.Errorf("keep %+v: pins %+v, revision %d after %d", x.keep, v.Pins, v.Revision, was)
		}
	}
}

// The contract has the limits. No other number is in the code.
func TestTheLimitsAreThoseOfTheContract(t *testing.T) {
	b := newBench(t)
	_, _, err := b.Investigations.Create(b.ctx, b.operator, apitypes.InvestigationInput{Title: "x", Note: strings.Repeat("n", 15_000), Open: true}, false)
	b.wants(err, "")
	_, _, err = b.Investigations.Create(b.ctx, b.operator, apitypes.InvestigationInput{Title: "x", Note: strings.Repeat("n", 20_001), Open: true}, false)
	b.wants(err, "invalid")
	in := threat("203.0.113.7/32")
	in.Owner = strings.Repeat("o", 121)
	_, _, err = b.Watched.Create(b.ctx, b.operator, in, false)
	b.wants(err, "invalid")
	for n, want := range map[int64]string{0: "invalid", 1000: "", 1001: "invalid"} {
		has, err := b.Channels(b.ctx)
		must(t, err)
		_, err = b.SetChannels(b.ctx, b.admin, apitypes.AlertChannels{PerHour: n, Revision: has.Revision})
		b.wants(err, want)
	}
}

// A limit holds however deep the field is.
func TestTheLimitsInsideADashboardARuleAndATag(t *testing.T) {
	b := newBench(t)
	long, last := func(n int) string { return strings.Repeat("x", n) }, apitypes.TimeRange{Last: "1h"}
	panel := apitypes.Panel{Id: "p1", Title: "Note", Visual: "text", Width: 4, Height: 2}
	for name, x := range map[string]struct {
		change func(*[]apitypes.Panel)
		want   string
	}{"as allowed": {func(p *[]apitypes.Panel) { (*p)[0].Text = long(4000) }, ""}, "a long text": {func(p *[]apitypes.Panel) { (*p)[0].Text = long(4001) }, "invalid"}, "too wide": {func(p *[]apitypes.Panel) { (*p)[0].Width = 13 }, "invalid"},
		"many panels": {func(p *[]apitypes.Panel) { *p = slices.Repeat(*p, 41) }, "invalid"}, "many groups": {func(p *[]apitypes.Panel) { (*p)[0].Query.GroupBy = slices.Repeat([]string{"app"}, 5) }, "invalid"},
		"a large question": {func(p *[]apitypes.Panel) { (*p)[0].Ask = map[string]any{"search": long(maxInput)} }, "invalid"}, "a zero byte": {func(p *[]apitypes.Panel) { (*p)[0].Options = map[string]any{"a": []any{"a\x00"}} }, "invalid"}} {
		panels := []apitypes.Panel{panel}
		x.change(&panels)
		_, _, err := b.Dashboards.Create(b.ctx, b.operator, apitypes.DashboardInput{Name: name, Enabled: true, Content: apitypes.DashboardContent{Focus: apitypes.Focus{Time: last}, Panels: panels}}, true)
		if codeOf(err) != x.want {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, x := range map[string]struct {
		content apitypes.RuleContent
		want    string
	}{"as allowed": {apitypes.RuleContent{ForMinutes: 1440, Focus: apitypes.Focus{Search: long(500)}}, ""}, "a long search": {apitypes.RuleContent{Focus: apitypes.Focus{Search: long(501)}}, "invalid"}, "negative": {apitypes.RuleContent{ForMinutes: -5}, "invalid"},
		"many values": {apitypes.RuleContent{Focus: apitypes.Focus{Selection: []apitypes.Term{{Field: "port", Values: slices.Repeat([]string{"443"}, 501)}}}}, "invalid"}} {
		x.content.Over = 1
		_, _, err := b.AlertRules.Create(b.ctx, b.operator, apitypes.AlertRuleInput{Name: name, Kind: "traffic", Severity: "warning", Enabled: true, Content: x.content}, true)
		if codeOf(err) != x.want {
			t.Errorf("a rule, %s: %v", name, err)
		}
	}
	for name, x := range map[string]struct {
		rule apitypes.RuleTests
		want string
	}{"as allowed": {apitypes.RuleTests{RouterApps: []string{long(100)}}, ""}, "a long name": {apitypes.RuleTests{RouterApps: []string{long(101)}}, "invalid"}, "many ports": {apitypes.RuleTests{Protocols: []int64{6}, Ports: slices.Repeat([]string{"443"}, 51)}, "invalid"}} {
		_, _, err := b.Tags.Create(b.ctx, b.operator, apitypes.TagInput{Name: name, Enabled: true, Rules: []apitypes.RuleTests{x.rule}}, true)
		if codeOf(err) != x.want {
			t.Errorf("a tag, %s: %v", name, err)
		}
	}
}

// é is one character, or an e and an accent. Both look the same, so they are the same name.
func TestTwoFormsOfALetterAreOneName(t *testing.T) {
	b := newBench(t)
	l := b.label("Caf\u00e9")
	_, _, err := b.Labels.Create(b.ctx, b.operator, apitypes.LabelInput{Name: "Cafe\u0301", Enabled: true}, false)
	b.wants(err, "taken")
	page, err := b.Labels.List(b.ctx, b.readOnly, Filter{Find: "cafe\u0301"})
	must(t, err)
	if len(page.Items) != 1 || page.Items[0].Id != l.Id {
		t.Errorf("the search for the other form finds %+v", page.Items)
	}
}

func TestControlCharacters(t *testing.T) {
	b := newBench(t)
	for _, bad := range []string{"a\x00", "a\xff"} {
		_, err := b.Labels.List(b.ctx, b.readOnly, Filter{Find: bad})
		b.wants(err, "invalid")
		_, _, err = b.Entries.Create(b.ctx, b.admin, apitypes.RangeEntryInput{Prefix: "198.18.1.0/24", Tags: map[string]string{"a": bad}}, false)
		b.wants(err, "invalid")
	}
	for name, want := range map[string]string{"\u200b": "invalid", "zero\u200bwidth": "invalid", "\u202egnp.exe": "invalid", "a\u0085b": "invalid", "a\x7f": "invalid", "Zürich 東京 – x²": ""} {
		_, _, err := b.Labels.Create(b.ctx, b.operator, apitypes.LabelInput{Name: name, Note: "two\nlines", Enabled: true}, true)
		b.wants(err, want)
	}
	_, err := b.Audit(b.ctx, b.admin, audit.Filter{Find: "a\x00"})
	b.wants(err, "invalid")
	for _, search := range []string{"label:a\x00", ""} {
		_, err = b.CreateShare(b.ctx, b.operator, 0, apitypes.ShareInput{Page: "/explore", Focus: apitypes.Focus{Search: search}, Options: map[string]any{"a": "a\x00"}})
		b.wants(err, "invalid")
	}
	in := apitypes.DashboardInput{Name: "Ours", Enabled: true, Content: apitypes.DashboardContent{Panels: []apitypes.Panel{{Id: "p1", Title: "Note", Visual: "text", Width: 4, Height: 2, Text: "a\x00"}}}}
	_, _, err = b.Dashboards.Create(b.ctx, b.operator, in, false)
	b.wants(err, "invalid")
}

func TestTheTokensOfAPersonWhoLeaves(t *testing.T) {
	b := newBench(t)
	_, err := b.db.Exec(b.ctx, "INSERT INTO token (kind, name, role, token_hash, expires_at, created_by) VALUES ('service', 'Backup script', 'admin', 'x', now() + interval '1 day', $1)", b.operator.Account)
	must(t, err)
	a, err := b.Accounts.Get(b.ctx, b.admin, b.operator.Account)
	must(t, err)
	_, p, err := b.Accounts.Update(b.ctx, b.admin, a.Id, a.Revision, apitypes.AccountInput{SignIn: a.SignIn, Name: a.Name, Role: model.Operator}, true)
	must(t, err)
	if len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], "Backup script") {
		t.Errorf("the dry run warns of %q", p.Warnings)
	}
	// Whoever loses the role admin keeps the tokens that have it.
	root := audit.Actor{Viewer: model.Viewer{Key: "root", Name: "root", Role: model.Admin}}
	_, err = b.db.Exec(b.ctx, "UPDATE token SET created_by = $1", b.admin.Account)
	must(t, err)
	_, err = b.db.Exec(b.ctx, "UPDATE account SET role = 'admin' WHERE id = $1", b.operator.Account)
	must(t, err)
	_, p, err = b.Accounts.Update(b.ctx, root, b.admin.Account, 1, apitypes.AccountInput{SignIn: "example-admin", Name: "Example admin", Role: model.ReadOnly, Enabled: true}, true)
	must(t, err)
	if len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], "Backup script") {
		t.Errorf("the dry run of a lower role warns of %q", p.Warnings)
	}
}

// PostgreSQL has no year 0, and gives a very old time in a form that Go does not read.
func TestDaysThatNobodyMeans(t *testing.T) {
	b := newBench(t)
	for day, want := range map[string]string{"0000-01-01": "invalid", "0001-01-01": "invalid", "9999-12-31": ""} {
		_, _, err := b.Entries.Create(b.ctx, b.admin, apitypes.RangeEntryInput{Prefix: "198.18.1.0/24", Expires: day}, true)
		b.wants(err, want)
		in := threat("203.0.113.7/32")
		in.Expires = &day
		_, _, err = b.Watched.Create(b.ctx, b.operator, in, true)
		b.wants(err, want)
	}
	for year, want := range map[int]string{0: "invalid", 2: "invalid", 1970: "", 2026: "", 9999: "invalid"} {
		at := time.Date(year, 6, 1, 0, 0, 0, 0, time.UTC)
		_, _, err := b.Tags.Create(b.ctx, b.operator, apitypes.TagInput{Name: "Old", From: at, Enabled: true, Rules: []apitypes.RuleTests{{Dscp: []int64{8}}}}, true)
		b.wants(err, want)
		_, _, err = b.Servers.Create(b.ctx, b.admin, apitypes.PublishedServerInput{Name: "Portal", Protocol: 6, PublicAddress: "203.0.113.80", PublicPort: 443, ServerAddress: "192.0.2.215", From: at}, true)
		b.wants(err, want)
	}
}
