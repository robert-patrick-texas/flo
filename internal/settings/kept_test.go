package settings

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// logged is something that an admin does, and what the audit says of it.
type logged struct {
	action, kind, name string
	do                 func() error
}

func (b *bench) logs(all []logged) {
	b.t.Helper()
	for _, x := range all {
		must(b.t, x.do())
		if n := b.count("SELECT count(*) FROM audit WHERE action = $1 AND kind = $2 AND name = $3 AND actor = $4 AND account_id = $5", x.action, x.kind, x.name, b.admin.Name, b.admin.Account); n != 1 {
			b.t.Errorf("%s %s: %d lines in the audit", x.action, x.kind, n)
		}
	}
}

// What an admin sets on a page, and what is no Set, stands in the audit too.
func TestTheAuditHasWhatIsNoSet(t *testing.T) {
	b := newBench(t)
	all, err := b.Categories.List(b.ctx, b.admin, Filter{})
	must(t, err)
	var ids []int64
	for _, c := range all.Items {
		ids = append(ids, c.Id)
	}
	slices.Reverse(ids)
	sender := apitypes.SenderAddress{Address: "192.0.2.77", Ignored: true}
	shown := sender
	shown.Ignored = false
	b.logs([]logged{
		{audit.Disabled, "sender", "192.0.2.77", func() error { return b.IgnoreSender(b.ctx, b.admin, sender) }},
		{audit.Enabled, "sender", "192.0.2.77", func() error { return b.IgnoreSender(b.ctx, b.admin, shown) }},
		{audit.Changed, "category", "order", func() error { _, err := b.OrderCategories(b.ctx, b.admin, ids, false); return err }},
		{audit.Changed, "tool-links", "tool links", func() error {
			_, err := b.SetToolLinks(b.ctx, b.admin, apitypes.ToolLinks{VakrRouter: "https://vakr.example.com/devices?name={name}"})
			return err
		}},
		{audit.Changed, "ranking", "ranking", func() error {
			_, err := b.SetRanking(b.ctx, b.admin, apitypes.Ranking{Addresses: []string{"csv", "infoblox", "palo-alto"}}, false)
			return err
		}},
		{audit.Changed, "alert-channels", "alert channels", func() error { _, err := b.SetChannels(b.ctx, b.admin, apitypes.AlertChannels{PerHour: 10}); return err }},
	})
}

// And so does what comes from a router, a source, a conflict or an older version.
func TestTheAuditHasWhatComesFromElsewhere(t *testing.T) {
	b := newBench(t)
	r, ib := b.router("s01-wan-r01", "192.0.2.1", b.site("S01")), b.source("infoblox", "Infoblox")
	b.entry(apitypes.RangeEntryInput{Prefix: "198.18.1.0/24", Site: "S01"})
	b.outside("Infoblox", "198.18.1.0/24", "S02")
	v, _, err := b.Investigations.Create(b.ctx, b.admin, apitypes.InvestigationInput{Title: "Case"}, false)
	must(t, err)
	old := b.published().Version
	gone := b.site("S02")
	_, _, err = b.Locations.Create(b.ctx, b.admin, apitypes.LocationInput{Name: "Room", SiteId: gone, Enabled: true}, false)
	must(t, err)
	change := func(do func(tx *Tx) error) error {
		_, err := b.Change(b.ctx, b.admin, false, func(_ context.Context, tx *Tx) error { return do(tx) })
		return err
	}
	b.logs([]logged{
		{audit.Changed, "conflict", "198.18.1.0/24 site", func() error {
			return b.Settle(b.ctx, b.admin, int64(b.count("SELECT id FROM conflict WHERE object = '198.18.1.0/24'")), "winner")
		}},
		{audit.Changed, "investigation", "Case", func() error {
			_, err := b.AddPin(b.ctx, b.admin, v.Id, v.Revision, apitypes.Pin{Title: "One"})
			return err
		}},
		{audit.Changed, "source", "Infoblox", func() error {
			return change(func(tx *Tx) error {
				_, _, _, err := tx.PutEntries(b.ctx, ib.Id, []Entry{{SourceRange: model.SourceRange{Prefix: netip.MustParsePrefix("198.18.7.0/24")}}}, nil)
				return err
			})
		}},
		{audit.Changed, "router", "s01-wan-r01", func() error {
			return change(func(tx *Tx) error {
				_, err := tx.Observe(b.ctx, r.Id, "router", []model.ImportedInterface{{Name: "Te0/0/0", Index: 1}})
				return err
			})
		}},
		{audit.Changed, "settings", fmt.Sprintf("back to version %d", old), func() error { _, err := b.Restore(b.ctx, b.admin, old, false); return err }},
		{audit.Deleted, "location", "Room", func() error { return nil }}, // it went with its site on the way back
		{audit.Changed, demoName, "demo network", func() error { return b.SetDemo(b.ctx, b.admin, true) }},
	})
}

// One person cannot fill the settings database.
func TestTheLimitsOfOnePerson(t *testing.T) {
	b := newBench(t)
	run := func(sql string, args ...any) {
		t.Helper()
		_, err := b.db.Exec(b.ctx, sql, args...)
		must(t, err)
	}
	board := func() error {
		_, _, err := b.Dashboards.Create(b.ctx, b.operator, apitypes.DashboardInput{Name: "Mine", Enabled: true, Content: apitypes.DashboardContent{Panels: []apitypes.Panel{}}}, false)
		return err
	}
	var id int64
	investigate := func() error {
		out, _, err := b.Investigations.Create(b.ctx, b.operator, apitypes.InvestigationInput{Title: "Slow site"}, false)
		if err == nil {
			id = out.Id
		}
		return err
	}
	revision := int64(1)
	pin := func() error {
		_, err := b.AddPin(b.ctx, b.operator, id, revision, apitypes.Pin{Title: "One"})
		revision++
		return err
	}
	share := func() error {
		_, err := b.CreateShare(b.ctx, b.operator, 0, apitypes.ShareInput{Page: "/explore"})
		return err
	}
	who := b.operator.Account
	run("INSERT INTO dashboard (name, owner_id, content) SELECT 'Full ' || n, $1, '{}' FROM generate_series(2, 200) n", who)
	run("INSERT INTO investigation (title, owner_id, content) SELECT 'Full ' || n, $1, '{}' FROM generate_series(2, 200) n", who)
	run("INSERT INTO share (code, account_id, actor, content) SELECT 'full' || n, $1, $2, '{}' FROM generate_series(2, 5000) n", who, b.operator.Shown())
	for _, x := range []struct {
		name string
		do   func() error
	}{{"dashboards", board}, {"investigations", investigate}, {"links", share}} {
		b.wants(x.do(), "")
		if codeOf(x.do()) != "not_possible" {
			t.Errorf("the limit of %s does not hold", x.name)
		}
	}
	run(`UPDATE investigation SET content = jsonb_build_object('open', true, 'note', '', 'pins', (SELECT jsonb_agg(jsonb_build_object('id', 'n' || n, 'title', 'x')) FROM generate_series(1, 99) n)) WHERE id = $1`, id)
	b.wants(pin(), "")
	b.wants(pin(), "not_possible")
}
