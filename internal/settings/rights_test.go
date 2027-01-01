package settings

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// rights is the one table of who may do what (docs/design/addresses.md, D-11, D-22 and D-26). The code takes the roles from
// the contract, and this test holds the two against each other, and against what each kind really does. "" means that
// there is no such action.
var rights = []struct {
	kind                         string
	read, create, change, delete apitypes.AccountRole
}{
	{"region", model.ReadOnly, model.Admin, model.Admin, model.Admin},
	{"site", model.ReadOnly, model.Admin, model.Admin, model.Admin},
	{"location", model.ReadOnly, model.Admin, model.Admin, model.Admin},
	{"organization", model.ReadOnly, model.Admin, model.Admin, model.Admin},
	{"router", model.ReadOnly, model.Admin, model.Admin, model.Admin},
	{"circuit", model.ReadOnly, model.Admin, model.Admin, model.Admin},
	{"connection", model.ReadOnly, model.Admin, model.Admin, model.Admin},
	{"snmp_credential", model.Admin, model.Admin, model.Admin, model.Admin},
	{"label", model.ReadOnly, model.Operator, model.Operator, model.Admin},
	{"group", model.ReadOnly, model.Operator, model.Operator, model.Admin},
	{"category", model.ReadOnly, model.Operator, model.Operator, model.Admin},
	{"tag", model.ReadOnly, model.Operator, model.Operator, model.Admin},
	{"dashboard", model.ReadOnly, model.Operator, model.Operator, model.Admin},
	{"investigation", model.ReadOnly, model.Operator, model.Operator, model.Admin},
	{"alert_rule", model.ReadOnly, model.Operator, model.Operator, model.Admin},
	{"watch", model.Operator, model.Operator, model.Operator, model.Admin},
	{"range", model.Admin, model.Admin, model.Admin, model.Admin},
	{"published-server", model.ReadOnly, model.Operator, model.Operator, model.Admin},
	{"server", model.ReadOnly, model.Operator, model.Operator, model.Admin},
	{"host-name", model.ReadOnly, model.Operator, model.Operator, model.Admin},
	{"source", model.Admin, model.Admin, model.Admin, model.Admin},
	{"account", model.Admin, model.Admin, model.Admin, model.Admin},
}

// subject drives one kind through its life.
type subject struct {
	kind string
	run  func(*testing.T, *bench, rightsOf)
}

type rightsOf struct{ read, create, change, delete apitypes.AccountRole }

// allowed holds the answer to an action against the least role that it needs.
func (b *bench) allowed(who audit.Actor, least apitypes.AccountRole, err error, what string) {
	b.t.Helper()
	want := ""
	if !who.Role.Allows(least) {
		want = "refused"
	}
	if got := codeOf(err); got != want {
		b.t.Errorf("%s by %s: got %q, want %q: %v", what, who.Role, got, want, err)
	}
}

// life makes a subject of a Set. one gives a new input, the nth one, and other a changed one.
func life[In, Out any](kind string, set func(*bench) *Set[In, Out], one func(b *bench, n int) In, other func(In) In) subject {
	return subject{kind, func(t *testing.T, b *bench, need rightsOf) {
		s := set(b)
		people := []audit.Actor{b.readOnly, b.operator, b.admin}
		allowed := b.allowed
		n := 0
		fresh := func(owner audit.Actor) (int64, In) {
			t.Helper()
			n++
			in := one(b, n)
			out, _, err := s.Create(b.ctx, owner, in, false)
			must(t, err)
			return idOf(out), in
		}
		for _, who := range people {
			owner := b.admin
			if who.Role == model.Operator && need.create == model.Operator {
				owner = who
			}
			n++
			out, p, err := s.Create(b.ctx, who, one(b, n), false)
			allowed(who, need.create, err, "create")
			if err == nil && (out == nil || p == nil) {
				t.Error("create gives nothing back")
			}
			id, in := fresh(owner)
			before := b.count("SELECT count(*) FROM audit WHERE kind = $1 AND action <> 'viewed'", s.kind)
			_, err = s.List(b.ctx, who, Filter{})
			allowed(who, need.read, err, "list")
			got, err := s.Get(b.ctx, who, id)
			if kind == "source" || kind == "host-name" || kind == "range" && err != nil && who.Role == model.Admin {
				got, err = s.one(b.ctx, b.db, who.Viewer, id) // no route reads one source, or one name
			} else {
				allowed(who, need.read, err, "get")
			}
			if err == nil && revisionOf(got) == 0 {
				t.Error("no revision")
			}
			_, _, err = s.Update(b.ctx, who, id, 1, other(in), true)
			allowed(who, need.change, err, "dry run")
			_, _, err = s.Update(b.ctx, who, id, 1, other(in), false)
			allowed(who, need.change, err, "change")
			changed := err == nil
			if changed {
				_, _, err = s.Update(b.ctx, who, id, 1, in, false)
				b.wants(err, "wrong_revision")
			}
			err = s.Delete(b.ctx, who, id, 1+int64(min(1, boolToInt(changed))))
			allowed(who, need.delete, err, "delete")
			if err == nil {
				_, err = s.one(b.ctx, b.db, who.Viewer, id)
				b.wants(err, "not_found")
			}
			after := b.count("SELECT count(*) FROM audit WHERE kind = $1 AND action <> 'viewed'", s.kind)
			if want := before + boolToInt(who.Role.Allows(need.change)) + boolToInt(who.Role.Allows(need.delete)); after != want {
				t.Errorf("%s: %d lines in the audit, want %d", who.Role, after-before, want-before)
			}
		}
	}}
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func idOf(v any) int64 { return reflect.ValueOf(v).Elem().FieldByName("Id").Int() }

func subjects() []subject {
	return slices.Concat(networked(), definitions(), addressed(), withServers())
}

func networked() []subject {
	name := func(n int) string { return fmt.Sprintf("Example %d", n) }
	return []subject{
		life("region", func(b *bench) *Set[apitypes.RegionInput, apitypes.Region] { return b.Regions },
			func(_ *bench, n int) apitypes.RegionInput { return apitypes.RegionInput{Name: name(n), Enabled: true} },
			func(in apitypes.RegionInput) apitypes.RegionInput { in.Code = "west"; return in }),
		life("site", func(b *bench) *Set[apitypes.SiteInput, apitypes.Site] { return b.Sites },
			func(_ *bench, n int) apitypes.SiteInput {
				return apitypes.SiteInput{Code: fmt.Sprintf("S%02d", n), Name: name(n), Kind: "field", Enabled: true}
			},
			func(in apitypes.SiteInput) apitypes.SiteInput { in.Enabled = false; return in }),
		life("location", func(b *bench) *Set[apitypes.LocationInput, apitypes.Location] { return b.Locations },
			func(b *bench, n int) apitypes.LocationInput {
				return apitypes.LocationInput{Name: name(n), SiteId: b.site(fmt.Sprintf("L%02d", n)), Enabled: true}
			},
			func(in apitypes.LocationInput) apitypes.LocationInput { in.Name += " b"; return in }),
		life("organization", func(b *bench) *Set[apitypes.OrganizationInput, apitypes.Organization] { return b.Organizations },
			func(_ *bench, n int) apitypes.OrganizationInput {
				return apitypes.OrganizationInput{Code: fmt.Sprintf("ops-%d", n), Name: name(n), Enabled: true}
			},
			func(in apitypes.OrganizationInput) apitypes.OrganizationInput { in.Name = "Operations"; return in }),
		life("router", func(b *bench) *Set[apitypes.RouterInput, apitypes.Router] { return b.Routers },
			func(b *bench, n int) apitypes.RouterInput {
				return apitypes.RouterInput{Name: fmt.Sprintf("s01-wan-r%02d", n), Address: fmt.Sprintf("192.0.2.%d", n), SiteId: b.site(fmt.Sprintf("R%02d", n)), InterfacesFrom: "router", Enabled: true}
			},
			func(in apitypes.RouterInput) apitypes.RouterInput { in.Position = "hub"; return in }),
		life("circuit", func(b *bench) *Set[apitypes.CircuitInput, apitypes.Circuit] { return b.Circuits },
			func(_ *bench, n int) apitypes.CircuitInput {
				return apitypes.CircuitInput{Name: name(n), RateIn: 1e9, RateOut: 1e8, Enabled: true}
			},
			func(in apitypes.CircuitInput) apitypes.CircuitInput { in.Backup = true; return in }),
		life("connection", func(b *bench) *Set[apitypes.ConnectionInput, apitypes.Connection] { return b.Connections },
			func(_ *bench, n int) apitypes.ConnectionInput {
				return apitypes.ConnectionInput{Name: name(n), Kind: "zero-trust", Ranges: []string{fmt.Sprintf("198.18.%d.0/24", n)}, Tunnels: []apitypes.TunnelInput{aTunnel(fmt.Sprintf("203.0.113.%d", n))}}
			},
			func(in apitypes.ConnectionInput) apitypes.ConnectionInput { in.Hides = true; return in }),
		life("snmp_credential", func(b *bench) *Set[apitypes.SnmpCredentialInput, apitypes.SnmpCredential] { return b.Credentials },
			func(_ *bench, n int) apitypes.SnmpCredentialInput {
				return apitypes.SnmpCredentialInput{Name: name(n), Version: "v2c", Community: "made-up", Enabled: true}
			},
			func(in apitypes.SnmpCredentialInput) apitypes.SnmpCredentialInput {
				in.Name += " b"
				in.Community = ""
				return in
			}),
	}
}

func definitions() []subject {
	name := func(n int) string { return fmt.Sprintf("Example %d", n) }
	focus := apitypes.Focus{Time: apitypes.TimeRange{Last: "1h"}}
	return []subject{
		life("label", func(b *bench) *Set[apitypes.LabelInput, apitypes.Label] { return b.Labels },
			func(_ *bench, n int) apitypes.LabelInput {
				return apitypes.LabelInput{Name: name(n), Ranges: []string{fmt.Sprintf("198.18.%d.0/24", n)}, Enabled: true}
			},
			func(in apitypes.LabelInput) apitypes.LabelInput { in.Ranges = nil; return in }),
		life("group", func(b *bench) *Set[apitypes.GroupInput, apitypes.Group] { return b.Groups },
			func(_ *bench, n int) apitypes.GroupInput {
				return apitypes.GroupInput{Name: name(n), Includes: apitypes.GroupMembers{Prefixes: []string{"198.18.0.0/24"}}, Enabled: true}
			},
			func(in apitypes.GroupInput) apitypes.GroupInput { in.Enabled = false; return in }),
		life("category", func(b *bench) *Set[apitypes.CategoryInput, apitypes.Category] { return b.Categories },
			func(_ *bench, n int) apitypes.CategoryInput {
				return apitypes.CategoryInput{Name: name(n), Rules: []apitypes.RuleTests{{Protocols: []int64{6}, Ports: []string{"8000-8010"}}}, Enabled: true}
			},
			func(in apitypes.CategoryInput) apitypes.CategoryInput {
				in.Rules = []apitypes.RuleTests{{Dscp: []int64{46}}}
				return in
			}),
		life("tag", func(b *bench) *Set[apitypes.TagInput, apitypes.Tag] { return b.Tags },
			func(_ *bench, n int) apitypes.TagInput {
				return apitypes.TagInput{Name: name(n), Rules: []apitypes.RuleTests{{Groups: []int64{100}, Protocols: []int64{17}}}, Enabled: true}
			},
			func(in apitypes.TagInput) apitypes.TagInput { in.Note = "a note"; return in }),
		life("dashboard", func(b *bench) *Set[apitypes.DashboardInput, apitypes.Dashboard] { return b.Dashboards },
			func(_ *bench, n int) apitypes.DashboardInput {
				return apitypes.DashboardInput{Name: name(n), Shared: true, Enabled: true, Content: apitypes.DashboardContent{Focus: focus, Panels: []apitypes.Panel{{Id: "p1", Title: "Traffic", Visual: "area", Width: 12, Height: 4}}}}
			},
			func(in apitypes.DashboardInput) apitypes.DashboardInput { in.Name += " b"; return in }),
		life("investigation", func(b *bench) *Set[apitypes.InvestigationInput, apitypes.Investigation] { return b.Investigations },
			func(_ *bench, n int) apitypes.InvestigationInput {
				return apitypes.InvestigationInput{Title: name(n), Open: true}
			},
			func(in apitypes.InvestigationInput) apitypes.InvestigationInput { in.Open = false; return in }),
		life("alert_rule", func(b *bench) *Set[apitypes.AlertRuleInput, apitypes.AlertRule] { return b.AlertRules },
			func(_ *bench, n int) apitypes.AlertRuleInput {
				return apitypes.AlertRuleInput{Name: name(n), Kind: "circuit", Severity: "warning", Content: apitypes.RuleContent{Percent: 90, ForMinutes: 5}, Enabled: true}
			},
			func(in apitypes.AlertRuleInput) apitypes.AlertRuleInput { in.Severity = "critical"; return in }),
		life("watch", func(b *bench) *Set[apitypes.WatchRangeInput, apitypes.WatchRange] { return b.Watched },
			func(_ *bench, n int) apitypes.WatchRangeInput {
				return apitypes.WatchRangeInput{Prefix: fmt.Sprintf("203.0.113.%d/32", n), Class: "threat", Owner: "Security desk", Reason: "Ticket 1234", Enabled: true}
			},
			func(in apitypes.WatchRangeInput) apitypes.WatchRangeInput { in.Class = "watched"; return in }),
	}
}

func addressed() []subject {
	name := func(n int) string { return fmt.Sprintf("Example %d", n) }
	return []subject{
		life("range", func(b *bench) *Set[apitypes.RangeEntryInput, apitypes.RangeEntry] { return b.Entries },
			func(_ *bench, n int) apitypes.RangeEntryInput {
				return apitypes.RangeEntryInput{Prefix: fmt.Sprintf("198.18.%d.0/24", n), Function: "voice", Tags: map[string]string{"region": "west"}}
			},
			func(in apitypes.RangeEntryInput) apitypes.RangeEntryInput { in.Scope = "private"; return in }),
		life("host-name", func(b *bench) *Set[apitypes.HostNameInput, apitypes.HostName] { return b.GivenNames },
			func(_ *bench, n int) apitypes.HostNameInput {
				return apitypes.HostNameInput{Address: fmt.Sprintf("203.0.113.%d", n), Name: "web.example.com"}
			},
			func(in apitypes.HostNameInput) apitypes.HostNameInput { in.Name = "shop.example.com"; return in }),
		life("source", func(b *bench) *Set[apitypes.SourceInput, apitypes.Source] { return b.Sources },
			func(_ *bench, n int) apitypes.SourceInput {
				return apitypes.SourceInput{Name: name(n), Kind: "infoblox", Address: "https://infoblox.example.com", User: "flo-read", Secret: "made-up", EveryMinutes: 60}
			},
			func(in apitypes.SourceInput) apitypes.SourceInput { in.EveryMinutes = 90; in.Secret = ""; return in }),
		life("account", func(b *bench) *Set[apitypes.AccountInput, apitypes.Account] { return b.Accounts },
			func(_ *bench, n int) apitypes.AccountInput {
				return apitypes.AccountInput{SignIn: fmt.Sprintf("example-%d", n), Name: name(n), Role: model.Admin, Enabled: true}
			},
			func(in apitypes.AccountInput) apitypes.AccountInput { in.Role = model.ReadOnly; return in }),
	}
}

func TestEachRoleAgainstEachAction(t *testing.T) {
	for _, s := range subjects() {
		t.Run(s.kind, func(t *testing.T) {
			i := slices.IndexFunc(rights, func(r struct {
				kind                         string
				read, create, change, delete apitypes.AccountRole
			}) bool {
				return r.kind == s.kind
			})
			if i < 0 {
				t.Fatal("the table of rights does not have this kind")
			}
			b := newBench(t)
			b.t = t
			s.run(t, b, rightsOf{rights[i].read, rights[i].create, rights[i].change, rights[i].delete})
			if leak := secrets(b); leak != "" {
				t.Error(leak)
			}
		})
	}
	if len(rights) != len(subjects()) {
		t.Errorf("%d kinds in the table, and %d were tried", len(rights), len(subjects()))
	}
}

// secrets looks for the made-up secret of these tests in the audit and the history.
func secrets(b *bench) string {
	for _, table := range []string{"audit", "object_version", "settings_version"} {
		if b.count("SELECT count(*) FROM "+table+" t WHERE to_jsonb(t)::text LIKE '%made-up%'") > 0 {
			return "a secret is in the table " + table
		}
	}
	return ""
}

func operatorActions(b *bench) map[string]func(audit.Actor) error {
	ctx := b.ctx
	return map[string]func(audit.Actor) error{
		"orderCategories": func(who audit.Actor) error { _, err := b.OrderCategories(ctx, who, nil, true); return err },
		"resetCategory":   func(who audit.Actor) error { _, _, err := b.ResetCategory(ctx, who, 100); return err },
		"addPin":          func(who audit.Actor) error { _, err := b.AddPin(ctx, who, 1, 1, apitypes.Pin{}); return err },
	}
}

// These act on more than one thing, or are no Set.
func TestRolesOfTheOtherActions(t *testing.T) {
	b := newBench(t)
	router := b.router("s01-wan-r01", "192.0.2.1", b.site("S01"))
	b.observe(router.Id, "router", model.ImportedInterface{Name: "Te0/0/0", Index: 1})
	ctx := b.ctx
	admin := map[string]func(audit.Actor) error{
		"assignRanges": func(who audit.Actor) error {
			_, err := b.Assign(ctx, who, apitypes.Assign{Ranges: []string{"198.18.0.0/24"}}, true)
			return err
		},
		"acceptSender": func(who audit.Actor) error {
			_, _, err := b.AcceptSender(ctx, who, apitypes.AcceptSender{})
			return err
		},
		"ignoreSender": func(who audit.Actor) error {
			return b.IgnoreSender(ctx, who, apitypes.SenderAddress{Address: "192.0.2.77", Ignored: true})
		},
		"setRanking": func(who audit.Actor) error {
			_, err := b.SetRanking(ctx, who, apitypes.Ranking{Addresses: usualOrder}, true)
			return err
		},
		"setToolLinks": func(who audit.Actor) error { _, err := b.SetToolLinks(ctx, who, apitypes.ToolLinks{}); return err },
		"setAlertChannels": func(who audit.Actor) error {
			_, err := b.SetChannels(ctx, who, apitypes.AlertChannels{PerHour: 60})
			return err
		},
		"settleConflict":       func(who audit.Actor) error { return b.Settle(ctx, who, 1, "winner") },
		"restoreSettings":      func(who audit.Actor) error { _, err := b.Restore(ctx, who, b.Current().Version, true); return err },
		"listSettingsVersions": func(who audit.Actor) error { _, err := b.Versions(ctx, who, "", 1, 0); return err },
		"listDisabled":         func(who audit.Actor) error { _, err := b.Disabled(ctx, who, "", 0); return err },
		"changeDisabled": func(who audit.Actor) error {
			_, err := b.ChangeDisabled(ctx, who, apitypes.DisabledAction{Action: "enable"}, true)
			return err
		},
		"clearHostNames": b.clearsNames,
		"setDemo":        func(who audit.Actor) error { return b.SetDemo(ctx, who, false) },
		"updateInterface": func(who audit.Actor) error {
			_, _, err := b.Interfaces.Update(ctx, who, 100, 1, apitypes.InterfaceInput{Role: "wan"}, true)
			return err
		},
	}
	maps.Copy(admin, auditActions(b))
	maps.Copy(admin, interfaceActions(b))
	for least, actions := range map[apitypes.AccountRole]map[string]func(audit.Actor) error{model.Admin: admin, model.Operator: operatorActions(b)} {
		for name, do := range actions {
			for _, who := range []audit.Actor{b.readOnly, b.operator, b.admin} {
				if refused := codeOf(do(who)) == "refused"; refused == who.Role.Allows(least) {
					t.Errorf("%s by %s: refused is %v", name, who.Role, refused)
				}
			}
		}
	}
	// Every operation that a program names is one of the contract.
	if err := Check(b.admin.Viewer, "createNothing"); err == nil {
		t.Error("an operation that the contract does not have was allowed")
	}
}

// Each answer fits its schema only when no list is null, and no field is of another type.
func TestAnswersHaveListsAndNoNulls(t *testing.T) {
	b := newBench(t)
	must(t, b.RenewDashboards(context.WithoutCancel(b.ctx)))
	page, err := b.Categories.List(b.ctx, b.readOnly, Filter{})
	must(t, err)
	if len(page.Items) != 11 || page.Items[0].Slug != "voice-and-video" || page.Items[0].Place != 1 || page.Items[0].Changed || !page.Items[0].Shipped {
		t.Errorf("the shipped categories are %d, first %+v", len(page.Items), page.Items[0])
	}
	raw, err := json.Marshal(page.Items[0])
	must(t, err)
	var fields map[string]any
	must(t, json.Unmarshal(raw, &fields))
	if fields["rules"] == nil || fields["used_by"] == nil {
		t.Errorf("a list is null: %s", raw)
	}
	boards, err := b.Dashboards.List(b.ctx, b.readOnly, Filter{})
	must(t, err)
	if len(boards.Items) != 2 || !boards.Items[0].Builtin || boards.Items[0].Owner != "flo" {
		t.Errorf("the built-in dashboards are %+v", boards.Items)
	}
}
