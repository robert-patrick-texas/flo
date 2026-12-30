package settings

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Whatever people do, someone who can change everything stays.
func TestTheLastAdmin(t *testing.T) {
	b := newBench(t)
	root := audit.Actor{Viewer: model.Viewer{Key: "root", Name: "root", Role: model.Admin}}
	me := b.admin.Account
	in := apitypes.AccountInput{SignIn: "example-admin", Name: "Example admin", Role: model.Admin, Enabled: true}
	demoted, disabled := in, in
	demoted.Role, disabled.Enabled = model.Operator, false
	for _, who := range []audit.Actor{b.admin, root} {
		for _, change := range []apitypes.AccountInput{demoted, disabled} {
			_, _, err := b.Accounts.Update(b.ctx, who, me, 1, change, false)
			b.wants(err, "not_possible")
		}
		b.wants(b.Accounts.Delete(b.ctx, who, me, 1), "not_possible")
	}
	// Another admin without a password cannot sign in, so that one does not count.
	other, _, err := b.Accounts.Create(b.ctx, root, apitypes.AccountInput{SignIn: "example-two", Name: "Two", Role: model.Admin, Enabled: true}, false)
	must(t, err)
	_, _, err = b.Accounts.Update(b.ctx, root, me, 1, demoted, false)
	b.wants(err, "not_possible")
	_, err = b.db.Exec(b.ctx, "UPDATE account SET password_hash = 'made-up' WHERE id = $1", other.Id)
	must(t, err)
	// Now there is another one, and still nobody takes the role from himself.
	for _, change := range []apitypes.AccountInput{demoted, disabled} {
		_, _, err = b.Accounts.Update(b.ctx, b.admin, me, 1, change, false)
		b.wants(err, "not_possible")
	}
	b.wants(b.Accounts.Delete(b.ctx, b.admin, me, 1), "not_possible")
	// The two demote each other at one moment: one of them wins.
	two := audit.Actor{Viewer: model.Viewer{Account: other.Id, Name: "Two", Role: model.Admin}}
	var all sync.WaitGroup
	errs := make([]error, 2)
	all.Go(func() { _, _, errs[0] = b.Accounts.Update(b.ctx, two, me, 1, demoted, false) })
	all.Go(func() {
		_, _, errs[1] = b.Accounts.Update(b.ctx, b.admin, other.Id, 1, apitypes.AccountInput{SignIn: "example-two", Name: "Two", Role: model.ReadOnly, Enabled: true}, false)
	})
	all.Wait()
	if admins := b.count("SELECT count(*) FROM account WHERE role = 'admin'"); admins != 1 || (errs[0] == nil) == (errs[1] == nil) {
		t.Errorf("%d admins stay: %v", admins, errs)
	}
}

func TestWhatADeletedPersonOwned(t *testing.T) {
	b := newBench(t)
	d, _, err := b.Dashboards.Create(b.ctx, b.operator, apitypes.DashboardInput{Name: "Mine", Enabled: true, Content: apitypes.DashboardContent{Panels: []apitypes.Panel{}}}, false)
	must(t, err)
	must(t, b.Accounts.Delete(b.ctx, b.admin, b.operator.Account, 1))
	d, err = b.Dashboards.Get(b.ctx, b.admin, d.Id)
	must(t, err)
	if !d.Mine || d.UpdatedBy != b.operator.Name {
		t.Errorf("the dashboard is %+v", d)
	}
	_, _, err = b.Accounts.Create(b.ctx, b.admin, apitypes.AccountInput{SignIn: "example-operator", Name: "New", Role: model.Operator, Enabled: true}, false)
	b.wants(err, "")
}

func TestWhoSeesADashboard(t *testing.T) {
	b := newBench(t)
	must(t, b.RenewDashboards(b.ctx))
	must(t, b.RenewDashboards(b.ctx))
	colleague := b.operator
	colleague.Account = b.readOnly.Account
	in := apitypes.DashboardInput{Name: "Mine", Enabled: true, Content: apitypes.DashboardContent{Panels: []apitypes.Panel{}}}
	d, _, err := b.Dashboards.Create(b.ctx, b.operator, in, false)
	must(t, err)
	for name, x := range map[string]struct {
		who audit.Actor
		see string
	}{"the owner": {b.operator, ""}, "an operator": {colleague, "not_found"}, "a reader": {b.readOnly, "not_found"}, "an admin": {b.admin, ""}} {
		if _, err := b.OpenDashboard(b.ctx, x.who, d.Id); codeOf(err) != x.see {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := b.History(b.ctx, x.who, "dashboard", d.Id); codeOf(err) != x.see {
			t.Errorf("the history for %s: %v", name, err)
		}
	}
	_, _, err = b.Dashboards.Update(b.ctx, colleague, d.Id, 1, in, false)
	b.wants(err, "not_found")
	if b.count("SELECT count(*) FROM audit WHERE action = 'opened'") != 2 {
		t.Error("the audit does not say that an admin opened a personal dashboard, and its history")
	}
	in.Shared = true
	_, _, err = b.Dashboards.Update(b.ctx, b.operator, d.Id, 1, in, false)
	must(t, err)
	in.Name = "Ours"
	_, _, err = b.Dashboards.Update(b.ctx, colleague, d.Id, 2, in, false)
	must(t, err)
	// The history gives others only what was shared.
	for who, want := range map[*audit.Actor]int{&b.operator: 3, &b.admin: 3, &colleague: 2, &b.readOnly: 2} {
		saved, err := b.History(b.ctx, *who, "dashboard", d.Id)
		if must(t, err); len(saved) != want {
			t.Errorf("%s reads %d revisions, want %d", who.Name, len(saved), want)
		}
	}
	in.Enabled = false
	_, _, err = b.Dashboards.Update(b.ctx, b.operator, d.Id, 3, in, false)
	must(t, err)
	_, err = b.Dashboards.Get(b.ctx, b.readOnly, d.Id)
	b.wants(err, "not_found")
	for of, want := range map[string]int64{"me": 1, "shared": 3, "everyone": 3} {
		page, err := b.Dashboards.List(b.ctx, b.operator, Filter{State: "all", By: map[string]any{"of": of}})
		must(t, err)
		if page.Total != want {
			t.Errorf("of %s: %d, want %d", of, page.Total, want)
		}
	}
	page, err := b.Dashboards.List(b.ctx, b.admin, Filter{Find: "network TODAY"})
	must(t, err)
	_, _, err = b.Dashboards.Update(b.ctx, b.admin, page.Items[0].Id, 1, in, false)
	b.wants(err, "not_possible")
	token := audit.Actor{Viewer: model.Viewer{Key: "token:1", Name: "Script", Role: model.Operator}}
	_, _, err = b.Dashboards.Create(b.ctx, token, in, false)
	b.wants(err, "not_possible")
}

// Each way to the content of another person's personal dashboard leaves a line in the audit (D-35), and the audit is no such way.
func TestAnAdminReadsAPersonalDashboard(t *testing.T) {
	b := newBench(t)
	in := apitypes.DashboardInput{Name: "Mine", Enabled: true, Content: apitypes.DashboardContent{Focus: apitypes.Focus{Search: "host:198.18.1.77"}, Panels: []apitypes.Panel{}}}
	d, _, err := b.Dashboards.Create(b.ctx, b.operator, in, false)
	must(t, err)
	in.Content.Focus.Search = "host:198.18.1.78"
	_, _, err = b.Dashboards.Update(b.ctx, b.operator, d.Id, 1, in, false)
	must(t, err)
	in.Shared = true
	_, _, err = b.Dashboards.Update(b.ctx, b.operator, d.Id, 2, in, false)
	must(t, err)
	lines := func(action string) int {
		return b.count("SELECT count(*) FROM audit WHERE action = $1 AND name LIKE '%Mine, of ' || $2", action, b.operator.Name)
	}
	history := func(who audit.Actor, want int) {
		t.Helper()
		if _, err := b.History(b.ctx, who, "dashboard", d.Id); err != nil || lines("opened") != want {
			t.Errorf("after the history for %s: %d lines, want %d (%v)", who.Name, lines("opened"), want, err)
		}
	}
	history(b.operator, 0)
	history(b.admin, 1) // it was personal at first
	look := func(who audit.Actor, f Filter, want int) {
		t.Helper()
		if _, err := b.Dashboards.List(b.ctx, who, f); err != nil || lines("viewed") != want {
			t.Errorf("after the list for %s: %d lines, want %d (%v)", who.Name, lines("viewed"), want, err)
		}
	}
	look(b.admin, Filter{}, 0) // it is shared
	in.Shared = false
	_, _, err = b.Dashboards.Update(b.ctx, b.operator, d.Id, 3, in, false)
	must(t, err)
	look(b.operator, Filter{}, 0)
	look(b.admin, Filter{By: map[string]any{"of": "me"}}, 0)
	look(b.admin, Filter{}, 1)
	in.Name = "Also Mine"
	_, _, err = b.Dashboards.Create(b.ctx, b.operator, in, false)
	must(t, err)
	look(b.admin, Filter{}, 2)
	look(b.admin, Filter{Find: "also"}, 2) // the page asks again
	_, err = b.db.Exec(b.ctx, "UPDATE audit SET at = at - interval '1 hour'")
	must(t, err)
	look(b.admin, Filter{}, 3)
	must(t, b.Dashboards.Delete(b.ctx, b.admin, d.Id, 4))
	if n := b.count("SELECT count(*) FROM audit WHERE concat(before, after) LIKE '%198.18.1.7%'"); n > 0 {
		t.Errorf("%d lines of the audit hold the search of a personal dashboard", n)
	}
}

func TestInvestigations(t *testing.T) {
	b := newBench(t)
	v, _, err := b.Investigations.Create(b.ctx, b.operator, apitypes.InvestigationInput{Title: "S14 slow on Friday", Open: true}, false)
	must(t, err)
	for i := range 3 {
		v, err = b.AddPin(b.ctx, b.operator, v.Id, v.Revision, apitypes.Pin{Title: fmt.Sprintf("Chart %d", i), Source: "query", Ask: map[string]any{"kind": "total"}, Answer: map[string]any{"rows": []any{}}})
		must(t, err)
	}
	_, err = b.AddPin(b.ctx, b.operator, v.Id, 1, apitypes.Pin{})
	b.wants(err, "wrong_revision")
	in := apitypes.InvestigationInput{Title: v.Title, Open: false, Note: "It was the backup.", KeepPins: []apitypes.PinChange{{Id: "n3", Title: "The third"}, {Id: "n1", Title: "Chart 0", Note: "a note"}}}
	v, _, err = b.Investigations.Update(b.ctx, b.operator, v.Id, v.Revision, in, false)
	must(t, err)
	if len(v.Pins) != 2 || v.Pins[0].Id != "n3" || v.Pins[0].Title != "The third" || v.Pins[1].Note != "a note" || v.Pins[0].Answer == nil || v.Pins[0].By != b.operator.Name || v.Open {
		t.Errorf("the investigation is %+v", v)
	}
	in.KeepPins = nil
	in.Title = "S14 slow"
	v, _, err = b.Investigations.Update(b.ctx, b.operator, v.Id, v.Revision, in, false)
	must(t, err)
	if len(v.Pins) != 2 {
		t.Error("a change of the title lost the pins")
	}
	v, err = b.AddPin(b.ctx, b.operator, v.Id, v.Revision, apitypes.Pin{Title: "New"})
	must(t, err)
	if v.Pins[2].Id != "n4" {
		t.Errorf("the new pin is %s", v.Pins[2].Id)
	}
}

func TestPagesAndTheirOrder(t *testing.T) {
	b := newBench(t)
	names := []string{"Zeta", "alpha", "Alps", "Émile", "beta", "S-1", "S1", "S 1"}
	for _, n := range names {
		_, _, err := b.Regions.Create(b.ctx, b.admin, apitypes.RegionInput{Name: n, Enabled: true}, false)
		must(t, err)
	}
	var got []string
	f := Filter{Limit: 3}
	for {
		page, err := b.Regions.List(b.ctx, b.readOnly, f)
		must(t, err)
		if page.Total != int64(len(names)) {
			t.Fatalf("the total is %d", page.Total)
		}
		for _, r := range page.Items {
			got = append(got, r.Name)
		}
		if f.Cursor = page.Next; f.Cursor == "" {
			break
		}
	}
	slices.Sort(names) // by bytes, whatever the server's collation is
	if !slices.Equal(got, names) {
		t.Errorf("the pages give %q, want %q", got, names)
	}
	page, err := b.Regions.List(b.ctx, b.readOnly, Filter{Find: "éMILE"})
	must(t, err)
	if len(page.Items) != 1 {
		t.Errorf("a search finds %d", len(page.Items))
	}
	for _, bad := range []string{"x", "W10", "WyJhIl0"} {
		_, err = b.Regions.List(b.ctx, b.readOnly, Filter{Cursor: bad})
		b.wants(err, "invalid")
	}
	all := func(f audit.Filter) *apitypes.AuditEntryList {
		l, err := audit.List(b.ctx, b.db, f)
		must(t, err)
		return l
	}
	one := all(audit.Filter{Kind: "region", Limit: 5})
	two := all(audit.Filter{Kind: "region", Limit: 5, Cursor: one.Next})
	if one.Total != 8 || len(one.Items) != 5 || len(two.Items) != 3 || two.Next != "" || one.Items[4].Id <= two.Items[0].Id || one.Items[0].By != b.admin.Name || one.Items[0].Address != "192.0.2.25" {
		t.Errorf("the audit gives %d and %d of %d", len(one.Items), len(two.Items), one.Total)
	}
	if l := all(audit.Filter{Find: "ZETA", From: time.Now().Add(-time.Hour), By: strconv.FormatInt(b.admin.Account, 10), Action: "created"}); l.Total != 1 || l.Items[0].After["name"] != "Zeta" {
		t.Errorf("the search in the audit gives %d", l.Total)
	}
}

func TestAChangeWaitsForItsTurnAndNotForEver(t *testing.T) {
	b := newBench(t)
	_, err := b.Change(b.ctx, b.admin, false, func(ctx context.Context, tx *Tx) error {
		id, err := tx.Enqueue(ctx, "discover", map[string]int{"router": 1}, "1")
		if err != nil {
			return err
		}
		again, err := tx.Enqueue(ctx, "discover", map[string]int{"router": 1}, "1")
		if err != nil || again != id {
			t.Errorf("the same work is there twice: %d and %d", id, again)
		}
		var actor string
		if err := tx.QueryRow(ctx, "SELECT actor FROM job WHERE id = $1", id).Scan(&actor); err != nil || actor != b.admin.Shown() {
			t.Errorf("the job says that %q began it (%v)", actor, err)
		}
		_, err = tx.Exec(ctx, "SET LOCAL lock_timeout = '1ms'")
		return err
	})
	must(t, err)
	held, err := b.db.Begin(b.ctx)
	must(t, err)
	defer func() { _ = held.Rollback(b.ctx) }()
	_, err = held.Exec(b.ctx, "SELECT pg_advisory_xact_lock($1)", changeLock)
	must(t, err)
	ctx, cancel := context.WithTimeout(b.ctx, 50*time.Millisecond)
	defer cancel()
	if _, _, err := b.Regions.Create(ctx, b.admin, apitypes.RegionInput{Name: "West", Enabled: true}, false); err == nil {
		t.Error("two changes ran at once")
	}
}

// TestWhoAsksForWorkThatWaits: work that flo began by itself, and that a person asks for before its end, is that person's from then on.
func TestWhoAsksForWorkThatWaits(t *testing.T) {
	b := newBench(t)
	_, err := b.Change(b.ctx, b.admin, false, func(ctx context.Context, tx *Tx) error {
		var first int64
		for _, x := range []struct {
			who  audit.Actor
			want string
		}{{audit.System, ""}, {b.admin, b.admin.Shown()}, {audit.System, b.admin.Shown()}, {audit.Actor{Key: "root", Name: "root"}, b.admin.Shown()}} {
			tx.Who = x.who
			id, err := tx.Enqueue(ctx, "read-source", map[string]int{"source": 5}, "5")
			if err != nil {
				return err
			}
			if first == 0 {
				first = id
			}
			var by string
			if err := tx.QueryRow(ctx, "SELECT coalesce(actor, '') FROM job WHERE id = $1", id).Scan(&by); err != nil || id != first || by != x.want {
				t.Errorf("%s asks: job %d of %d is by %q, want %q (%v)", x.who.Name, id, first, by, x.want, err)
			}
		}
		return nil
	})
	must(t, err)
}
