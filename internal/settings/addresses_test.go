package settings

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// outside writes what another source says of a prefix, as an importer does.
func (b *bench) outside(source, prefix, site string) {
	b.t.Helper()
	_, err := b.Change(b.ctx, audit.System, false, func(ctx context.Context, tx *Tx) error {
		tx.Publish()
		_, err := tx.Exec(ctx, "INSERT INTO range_entry (source_id, prefix, site) SELECT id, $2::cidr, $3 FROM source WHERE name = $1", source, prefix, site)
		return err
	})
	must(b.t, err)
}

func (b *bench) source(kind, name string) *apitypes.Source {
	b.t.Helper()
	in := apitypes.SourceInput{Kind: apitypes.SourceInputKind(kind), Name: name, Address: "https://" + kind + ".example.com", EveryMinutes: 60, Enabled: true}
	if kind == "palo-alto" { // only its files are imported
		in.Address = ""
	}
	s, _, err := b.Sources.Create(b.ctx, b.admin, in, false)
	must(b.t, err)
	return s
}

func TestEntries(t *testing.T) {
	b := newBench(t)
	b.site("S01")
	e := b.entry(apitypes.RangeEntryInput{Prefix: "192.0.2.10-192.0.2.20", Site: "s01", Class: "extranet", Overrule: "no", Tags: map[string]string{"region": "west"}})
	if e.Prefix != "192.0.2.10/31" || e.Site != "S01" || e.Overrule != "" || e.Source.Detail != "csv" {
		t.Errorf("the entry is %+v", e)
	}
	page, err := b.Entries.List(b.ctx, b.admin, Filter{By: map[string]any{"site": "S01"}})
	must(t, err)
	var got []string
	for _, x := range page.Items {
		got = append(got, x.Prefix)
	}
	if want := []string{"192.0.2.10/31", "192.0.2.12/30", "192.0.2.16/30", "192.0.2.20/32"}; !slices.Equal(got, want) {
		t.Errorf("the range became %q, want %q", got, want)
	}
	_, _, err = b.Entries.Create(b.ctx, b.admin, apitypes.RangeEntryInput{Prefix: "192.0.2.20", Site: "none"}, false)
	b.wants(err, "taken")
	for name, in := range map[string]apitypes.RangeEntryInput{"a watched class": {Prefix: "192.0.2.0/24", Class: "extranet;watched"}, "no such site": {Prefix: "192.0.2.0/24", Site: "S99"}, "no such organization": {Prefix: "192.0.2.0/24", Organization: "x"},
		"no such scope": {Prefix: "192.0.2.0/24", Scope: "public"}, "a bad day": {Prefix: "192.0.2.0/24", Expires: "2027-02-30"}, "everything": {Prefix: "0.0.0.0/0"}, "two kinds": {Prefix: "192.0.2.1-2001:db8::1"}} {
		if _, _, err := b.Entries.Create(b.ctx, b.admin, in, false); codeOf(err) != "invalid" {
			t.Errorf("%s: %v", name, err)
		}
	}
	o, _, err := b.Organizations.Create(b.ctx, b.admin, apitypes.OrganizationInput{Code: "ops", Name: "Operations", Enabled: true}, false)
	must(t, err)
	p, err := b.Assign(b.ctx, b.admin, apitypes.Assign{OrganizationId: &o.Id, Ranges: []string{"192.0.2.20/32", "198.18.0.0/16"}}, false)
	must(t, err)
	s := b.published()
	if r := rangeOf(s, "192.0.2.20/32"); r.Organization != uint32(o.Id) || r.Site == model.SiteOutside || rangeOf(s, "198.18.0.0/16").Organization != uint32(o.Id) || p.Version == 0 {
		t.Errorf("the assigned range is %+v", r)
	}
	_, _, err = b.Organizations.Update(b.ctx, b.admin, o.Id, 1, apitypes.OrganizationInput{Code: "ops", Name: "Operations", ParentId: &o.Id, Enabled: true}, false)
	b.wants(err, "invalid")
	b.wants(b.Organizations.Delete(b.ctx, b.admin, o.Id, 1), "in_use")
	_, _, err = b.Organizations.Create(b.ctx, b.admin, apitypes.OrganizationInput{Code: "None", Name: "x", Enabled: true}, false)
	b.wants(err, "invalid")
}

func TestSourcesDisagree(t *testing.T) {
	b := newBench(t)
	b.site("S01")
	two := b.site("S02")
	ib := b.source("infoblox", "Infoblox")
	b.entry(apitypes.RangeEntryInput{Prefix: "198.18.1.0/24", Site: "S01"})
	b.outside("Infoblox", "198.18.1.0/24", "S02")
	b.outside("Infoblox", "198.18.2.0/24", "S77") // a site that flo does not have must not stop the rest
	page, err := b.Conflicts.List(b.ctx, b.admin, Filter{Find: "198.18.1.0/24", By: map[string]any{"accepted": false}})
	must(t, err)
	if len(page.Items) != 1 || page.Items[0].WinnerValue != "S01" || page.Items[0].Loser != "Infoblox" || page.Items[0].Object != "198.18.1.0/24" {
		t.Fatalf("the conflicts are %+v", page.Items)
	}
	id := page.Items[0].Id
	must(t, b.Settle(b.ctx, b.admin, id, "winner"))
	b.site("S03") // another version: what a person accepted stays accepted
	if b.count("SELECT count(*) FROM conflict WHERE accepted_at IS NOT NULL") != 1 {
		t.Error("the choice of a person is forgotten")
	}
	must(t, b.Settle(b.ctx, b.admin, id, "loser"))
	if r := rangeOf(b.published(), "198.18.1.0/24"); r.Site != uint32(two) || b.count("SELECT count(*) FROM conflict WHERE object = '198.18.1.0/24'") != 0 {
		t.Errorf("the range is %+v", r)
	}
	entries, err := b.Entries.List(b.ctx, b.admin, Filter{By: map[string]any{"source": ib.Id}})
	must(t, err)
	_, _, err = b.Entries.Update(b.ctx, b.admin, entries.Items[0].Id, 1, apitypes.RangeEntryInput{Prefix: "198.18.1.0/24"}, false)
	b.wants(err, "supplied")
	b.wants(b.Entries.Delete(b.ctx, b.admin, entries.Items[0].Id, 1), "supplied")
	// A source that still supplies ranges goes in two steps.
	b.wants(b.Sources.Delete(b.ctx, b.admin, ib.Id, 1), "in_use")
	_, _, err = b.Sources.Update(b.ctx, b.admin, ib.Id, 1, apitypes.SourceInput{Kind: "infoblox", Name: "Infoblox", Address: ib.Address, EveryMinutes: 60}, false)
	must(t, err)
	if rangeOf(b.published(), "198.18.2.0/24") == nil {
		t.Error("a source that is only disabled lost its last good data")
	}
	must(t, b.Sources.Delete(b.ctx, b.admin, ib.Id, 2))
	if rangeOf(b.published(), "198.18.2.0/24") != nil {
		t.Error("the ranges of a deleted source are still there")
	}
}

func TestTheOrderOfSources(t *testing.T) {
	b := newBench(t)
	one := b.site("S01")
	b.site("S02")
	b.source("infoblox", "Infoblox")
	b.source("palo-alto", "Firewall")
	b.outside("Infoblox", "198.18.1.0/24", "S01")
	b.outside("Firewall", "198.18.1.0/24", "S02")
	r, err := b.Ranking(b.ctx, b.admin)
	must(t, err)
	r.Addresses = []string{"csv", "infoblox", "palo-alto"}
	p, err := b.SetRanking(b.ctx, b.admin, *r, true)
	must(t, err)
	if !strings.Contains(p.Summary, "1 range moves to S01.") {
		t.Errorf("the dry run says %q", p.Summary)
	}
	_, err = b.SetRanking(b.ctx, b.admin, *r, false)
	must(t, err)
	if got := rangeOf(b.published(), "198.18.1.0/24"); got.Site != uint32(one) {
		t.Errorf("the range is %+v", got)
	}
	_, err = b.SetRanking(b.ctx, b.admin, *r, false)
	b.wants(err, "wrong_revision")
	for _, bad := range [][]string{{"infoblox", "csv", "palo-alto"}, {"csv", "infoblox"}, {"csv", "infoblox", "infoblox"}, {"csv", "infoblox", "hirdir"}, nil} {
		r.Addresses = bad
		_, err = b.SetRanking(b.ctx, b.admin, *r, false)
		b.wants(err, "invalid")
	}
	// An order from a flo with other sources is none.
	_, err = b.db.Exec(b.ctx, `UPDATE setting SET value = '{"addresses": ["csv", "infoblox", "hirdir"], "routers": ["csv", "hirdir", "vakr"]}' WHERE name = 'ranking'`)
	must(t, err)
	if r, err = b.Ranking(b.ctx, b.admin); err != nil || !slices.Equal(r.Addresses, usualOrder) || r.Revision != 1 {
		t.Errorf("%v %+v", err, r)
	}
}

// The firewall knows its NAT better than the address database.
func TestTheScopeOfTheFirewallWins(t *testing.T) {
	b := newBench(t)
	b.source("infoblox", "Infoblox")
	b.source("palo-alto", "Firewall")
	_, err := b.db.Exec(b.ctx, `INSERT INTO range_entry (source_id, prefix, scope, function) SELECT id, '198.51.100.0/26', CASE kind WHEN 'infoblox' THEN 'registered-no-nat' ELSE 'firewall-nat' END, CASE kind WHEN 'infoblox' THEN 'web' END
		FROM source WHERE kind IN ('infoblox', 'palo-alto')`)
	must(t, err)
	b.entry(apitypes.RangeEntryInput{Prefix: "198.18.9.0/24"})
	if r := rangeOf(b.published(), "198.51.100.0/26"); r.Scope.String() != "firewall-nat" || r.Function != "web" {
		t.Errorf("the range is %+v", r)
	}
}

// The files of a firewall need a source of their own, which can be disabled and deleted. flo never reads a firewall by itself.
func TestAFirewallComesByFile(t *testing.T) {
	b := newBench(t)
	in := apitypes.SourceInput{Kind: "palo-alto", Name: "Firewall", Address: "https://firewall.example.com", EveryMinutes: 60, Enabled: true}
	_, _, err := b.Sources.Create(b.ctx, b.admin, in, false)
	b.wants(err, "invalid")
	s := b.source("palo-alto", "Firewall")
	in.Address, in.Enabled = "", false
	_, _, err = b.Sources.Update(b.ctx, b.admin, s.Id, 1, in, false)
	must(t, err)
	must(t, b.Sources.Delete(b.ctx, b.admin, s.Id, 2))
}

// Without an address flo reads a list where its provider publishes it. For a list that has no such place, an admin gives one.
func TestAListWithoutAnAddress(t *testing.T) {
	b := newBench(t)
	for list, code := range map[string]string{"aws": "", "microsoft-365": "", "azure": "invalid", "plain": "invalid"} {
		in := apitypes.SourceInput{Kind: "provider", Name: list, Options: map[string]any{"list": list}, EveryMinutes: 60, Enabled: true}
		_, _, err := b.Sources.Create(b.ctx, b.admin, in, true)
		b.wants(err, code)
		in.Address = "/srv/lists/" + list
		_, _, err = b.Sources.Create(b.ctx, b.admin, in, true)
		b.wants(err, "")
	}
}

func TestWatchedRanges(t *testing.T) {
	b := newBench(t)
	b.site("S01")
	b.entry(apitypes.RangeEntryInput{Prefix: "192.0.2.0/24", Site: "S01"})
	in := apitypes.WatchRangeInput{Prefix: "203.0.113.200", Class: "threat", Owner: "Security desk", Reason: "Ticket 1234", Enabled: true}
	w, _, err := b.Watched.Create(b.ctx, b.operator, in, false)
	must(t, err)
	r := rangeOf(b.published(), "203.0.113.200/32")
	if r == nil || r.Class&model.ClassThreat == 0 || r.Site != model.SiteOutside || int64(r.Number) != b.numberOf(w.Id) || w.Search.State != "waiting" {
		t.Errorf("the range is %+v, and the entry %+v", r, w)
	}
	// Inside the enterprise it is almost always a mistake.
	in.Prefix = "192.0.2.7/32"
	_, _, err = b.Watched.Create(b.ctx, b.operator, in, false)
	b.wants(err, "needs_confirm")
	_, p, err := b.Watched.Create(b.ctx, b.operator, in, true)
	must(t, err)
	if p.NeedsApproval == "" {
		t.Error("the dry run does not say that a second yes is needed")
	}
	in.Confirm = true
	inside, _, err := b.Watched.Create(b.ctx, b.operator, in, false)
	must(t, err)
	if inside.Confirm {
		t.Error("the second yes is stored: the next change needs one of its own")
	}
	before := b.count("SELECT count(*) FROM audit WHERE kind = 'watch' AND action = 'viewed'")
	_, err = b.Watched.List(b.ctx, b.operator, Filter{})
	must(t, err)
	_, err = b.Watched.Get(b.ctx, b.operator, w.Id)
	must(t, err)
	_, err = b.Watched.List(b.ctx, b.readOnly, Filter{})
	b.wants(err, "refused")
	if n := b.count("SELECT count(*) FROM audit WHERE kind = 'watch' AND action = 'viewed'"); n != before+2 {
		t.Errorf("%d views are in the audit, want 2", n-before)
	}
	// An alert about it is as secret as the range.
	a, _, err := b.AlertRules.Create(b.ctx, b.operator, apitypes.AlertRuleInput{Name: "Contact", Kind: "contact", Severity: "critical", Content: apitypes.RuleContent{Ranges: []int64{w.Id}}, Enabled: true}, false)
	must(t, err)
	for _, focus := range []apitypes.Focus{{Search: "class:THREAT"}, {Selection: []apitypes.Term{{Field: "far.class", Values: []string{"watched"}}}}} {
		x, _, err := b.AlertRules.Create(b.ctx, b.operator, apitypes.AlertRuleInput{Name: "Traffic", Kind: "traffic", Severity: "warning", Content: apitypes.RuleContent{Focus: focus, Over: 1}, Enabled: true}, false)
		must(t, err)
		if !x.Restricted {
			t.Errorf("a rule about %+v shows to everyone", focus)
		}
	}
	_, err = b.AlertRules.Get(b.ctx, b.readOnly, a.Id)
	b.wants(err, "not_found")
	if page, err := b.AlertRules.List(b.ctx, b.readOnly, Filter{}); err != nil || page.Total != 0 {
		t.Errorf("a reader sees %d rules, %v", page.Total, err)
	}
	b.wants(b.Watched.Delete(b.ctx, b.admin, w.Id, 1), "in_use")
	in.Enabled = false
	_, _, err = b.Watched.Update(b.ctx, b.operator, inside.Id, 1, in, false)
	must(t, err)
	if rangeOf(b.published(), "192.0.2.7/32") != nil {
		t.Error("a disabled entry is still in force")
	}
}

func (b *bench) numberOf(watch int64) int64 {
	b.t.Helper()
	w, err := b.Watched.one(b.ctx, b.db, b.admin.Viewer, watch)
	must(b.t, err)
	return w.Number
}

func TestProviderLists(t *testing.T) {
	b := newBench(t)
	src := b.source("provider", "Microsoft 365")
	put := func(list ...string) (id int64) {
		_, err := b.Change(b.ctx, audit.System, false, func(ctx context.Context, tx *Tx) (err error) {
			id, err = tx.PutProvider(ctx, src.Id, "Microsoft 365", list)
			return err
		})
		must(t, err)
		return id
	}
	id := put("203.0.113.0/24", "198.51.100.0/25")
	number := b.published().Providers[0].Number
	_, _, err := b.Providers.Update(b.ctx, b.operator, id, 1, apitypes.ProviderInput{LeftOut: []string{"203.0.113.64/26"}, Added: []string{"192.0.2.0/28"}}, false)
	must(t, err)
	if again := put("203.0.113.0/24"); again != id {
		t.Errorf("the list came again as %d, and was %d", again, id)
	}
	got := b.published().Providers[0]
	var texts []string
	for _, p := range got.Prefixes {
		texts = append(texts, p.String())
	}
	if want := []string{"192.0.2.0/28", "203.0.113.0/26", "203.0.113.128/25"}; !slices.Equal(texts, want) || got.Number != number {
		t.Errorf("the list is %q with the number %d, want %q and %d", texts, got.Number, want, number)
	}
	if len(b.published().Ranges) != 0 {
		t.Error("the ranges of a provider are no ranges of the enterprise")
	}
}

func TestPublishedServers(t *testing.T) {
	b := newBench(t)
	in := apitypes.PublishedServerInput{Name: "Partner portal", Protocol: 6, PublicAddress: "203.0.113.80", PublicPort: 443, ServerAddress: "192.0.2.215", ServerPort: 8443}
	one, _, err := b.PublishedServers.Create(b.ctx, b.admin, in, false)
	must(t, err)
	in.Name = "New portal"
	_, _, err = b.PublishedServers.Create(b.ctx, b.admin, in, false)
	b.wants(err, "taken")
	end := one.From.AddDate(0, 0, 1)
	in.Name, in.To = one.Name, end
	_, _, err = b.PublishedServers.Update(b.ctx, b.admin, one.Id, 1, in, false)
	must(t, err)
	in.Name, in.From, in.To = "New portal", end, in.From
	two, _, err := b.PublishedServers.Create(b.ctx, b.admin, in, false)
	must(t, err)
	if !two.From.Equal(end) || !two.To.IsZero() {
		t.Errorf("the second one holds from %v to %v", two.From, two.To)
	}
	for _, x := range []struct {
		protocol, public, port int64
		server                 string
		want                   string
	}{{6, 443, 0, "192.0.2.215", "invalid"}, {47, 5, 5, "192.0.2.215", "invalid"}, {0, 0, 0, "192.0.2.215", "invalid"}, {6, 443, 443, "2001:db8::1", "invalid"}, {47, 0, 0, "192.0.2.215", ""}, {17, 0, 0, "192.0.2.215", ""}, {1, 0, 0, "192.0.2.215", ""}, {58, 0, 0, "192.0.2.215", "invalid"}} {
		_, _, err := b.PublishedServers.Create(b.ctx, b.admin, apitypes.PublishedServerInput{Name: "x", Protocol: x.protocol, PublicAddress: "203.0.113.9", PublicPort: x.public, ServerAddress: x.server, ServerPort: x.port}, true)
		b.wants(err, x.want)
	}
}

func TestDirectory(t *testing.T) {
	b := newBench(t)
	_, err := b.db.Exec(b.ctx, `INSERT INTO host_name (address, name, looked_up_at) VALUES ('192.0.2.1', 'web_1.example.com', now()), ('192.0.2.2', 'web21.example.com', now()), ('192.0.2.3', NULL, now())`)
	must(t, err)
	_, err = b.db.Exec(b.ctx, "INSERT INTO as_name (asn, name) VALUES (64500, 'EXAMPLE'), (4200000000, 'LARGE')")
	must(t, err)
	names, err := b.HostNames(b.ctx, []netip.Addr{netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.3"), netip.MustParseAddr("192.0.2.9")})
	if err != nil || len(names) != 1 || names[netip.MustParseAddr("192.0.2.1")] != "web_1.example.com" {
		t.Errorf("%v, %v", names, err)
	}
	if found, err := b.FindHosts(b.ctx, "WEB_"); err != nil || len(found) != 1 { // _ is no wildcard
		t.Errorf("%v, %v", found, err)
	}
	if as, err := b.ASNames(b.ctx, []uint32{4200000000, 1}); err != nil || len(as) != 1 || as[4200000000] != "LARGE" {
		t.Errorf("%v, %v", as, err)
	}
	b.site("S01")
	b.entry(apitypes.RangeEntryInput{Prefix: "198.18.0.0/16", Site: "S01"})
	b.entry(apitypes.RangeEntryInput{Prefix: "198.18.1.0/24", Class: "none", Scope: "none", Function: "voice"})
	b.entry(apitypes.RangeEntryInput{Prefix: "198.18.2.0/24", Function: "data"})
	rows, err := b.Covering(b.ctx, netip.MustParseAddr("198.18.1.9"))
	must(t, err)
	if len(rows) != 2 || *rows[1].Function != "voice" || rows[1].Class == nil || *rows[1].Class != 0 || *rows[1].Scope != 0 || rows[1].Site != nil || *rows[0].Site != "S01" {
		t.Errorf("the rows are %+v", rows)
	}
}

// A CSV file has a semicolon between two tags, and an equals sign after the key: such a tag would come back as two.
func TestATagThatACSVCannotHold(t *testing.T) {
	b := newBench(t)
	for _, tags := range []map[string]string{{"owner": "it;hr"}, {"a;b": "x"}, {"a=b": "x"}} {
		_, _, err := b.Entries.Create(b.ctx, b.admin, apitypes.RangeEntryInput{Prefix: "198.18.1.0/24", Tags: tags}, false)
		if codeOf(err) != "invalid" {
			t.Errorf("%v: %v", tags, err)
		}
	}
	b.entry(apitypes.RangeEntryInput{Prefix: "198.18.1.0/24", Tags: map[string]string{"owner": "a=b"}})
}

// A conflict about an address tag has the name that internal/ranges gives it.
func TestTheOtherTagIsTaken(t *testing.T) {
	b := newBench(t)
	b.source("infoblox", "Infoblox")
	b.entry(apitypes.RangeEntryInput{Prefix: "198.18.1.0/24", Tags: map[string]string{"owner": "facilities", "floor": "2"}})
	b.outside("Infoblox", "198.18.1.0/24", "")
	_, err := b.Change(b.ctx, audit.System, false, func(ctx context.Context, tx *Tx) error {
		tx.Publish()
		_, err := tx.Exec(ctx, `UPDATE range_entry SET tags = '{"owner": "it"}' WHERE site = ''`)
		return err
	})
	must(t, err)
	page, err := b.Conflicts.List(b.ctx, b.admin, Filter{Find: "owner"})
	must(t, err)
	if len(page.Items) != 1 {
		t.Fatalf("the conflicts are %+v", page.Items)
	}
	must(t, b.Settle(b.ctx, b.admin, page.Items[0].Id, "loser"))
	if r := rangeOf(b.published(), "198.18.1.0/24"); r.Tags["owner"] != "it" || r.Tags["floor"] != "2" || b.count("SELECT count(*) FROM conflict WHERE field LIKE 'tag%'") != 0 {
		t.Errorf("the range is %+v", r)
	}
}
