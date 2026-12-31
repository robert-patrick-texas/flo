package imports

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

const (
	serversHead   = "server,address,protocol,ports,public,public_address,public_port\n"
	publishedHead = "application,protocol,public_address,public_port,server_address,server_port\n"
)

// have has the servers as they are stored: name, source, whether it has ended, revision, and each address.
func (b *bench) have() string {
	b.t.Helper()
	all, _, err := b.store.EveryServer(b.ctx)
	must(b.t, err)
	var out []string
	for i := range all {
		source := all[i].Source
		if hasEnded(&all[i], time.Now()) {
			source += " ended"
		}
		out = append(out, fmt.Sprintf("%s %s %d: %s", all[i].Name, source, all[i].Revision, partsText(typedEntries(&all[i]))))
	}
	return strings.Join(out, "\n")
}

func (b *bench) serverByHand(name string, at ...string) *apitypes.EnterpriseServer {
	b.t.Helper()
	in := apitypes.EnterpriseServerInput{Name: name}
	for _, a := range at {
		in.Entries = append(in.Entries, apitypes.ServerEntryInput{Range: a, Public: "no"})
	}
	x, _, err := b.store.EnterpriseServers.Create(b.ctx, b.operator, in, false)
	must(b.t, err)
	return x
}

func (b *bench) wantServers(what, want string) {
	b.t.Helper()
	if got := b.have(); got != want {
		b.t.Errorf("%s flo has\n%s\nwant\n%s", what, got, want)
	}
}

// TestServersOfAFile: rows with one name are one server, in any case of its letters. A later file adds and changes entries, and one file is one line
// in the audit.
func TestServersOfAFile(t *testing.T) {
	b := newBench(t)
	b.load("servers", serversHead+"Payroll,192.0.2.20,tcp,8000-8100 443,,,\nPAYROLL,2001:DB8:d001::20,TCP,443,same,,\nPayroll,192.0.2.21,tcp,8443,other,203.0.113.80,443\n"+
		"Backup,192.0.2.64/27,,,no,,\nBackup,::ffff:192.0.2.9,47,,,,\n'=Sum,192.0.2.10-192.0.2.11,udp,53,,,\n")
	const first = "=Sum csv 1: 192.0.2.10/31 udp 53\nBackup csv 1: 192.0.2.9 protocol 47, 192.0.2.64/27\n" +
		"Payroll csv 1: 192.0.2.20 tcp 443 8000-8100, 192.0.2.21 tcp 8443 public at 203.0.113.80 443, 2001:db8:d001::20 tcp 443 public"
	b.wantServers("after the first file", first)
	if i := b.load("servers", "address,server\n192.0.2.64/27,backup\n"); i.Plan.Same != 1 || i.Plan.Changed+i.Plan.Added != 0 {
		t.Errorf("%+v", i.Plan)
	}
	i := b.load("servers", serversHead+"payroll,192.0.2.20,tcp,443 8000-8100,same,,\nPayroll,192.0.2.22,tcp,8443,other,203.0.113.80,443\nNe\u0301e,192.0.2.30,,,,,\n") // é as two characters
	if p := i.Plan; p.Added != 1 || p.Changed != 1 || p.Same != 0 || p.Rows[0].Before["addresses"] != "192.0.2.20 tcp 443 8000-8100, 192.0.2.21 tcp 8443 public at 203.0.113.80 443" {
		t.Errorf("%+v", p)
	}
	b.wantServers("after the second file", strings.ReplaceAll(strings.Replace(strings.Replace(first, "8000-8100,", "8000-8100 public,", 1), "Payroll csv 1", "N\u00e9e csv 1: 192.0.2.30\nPayroll csv 2", 1), "192.0.2.21 tcp", "192.0.2.22 tcp"))
	if got := b.text("SELECT string_agg(concat_ws(' ', actor, action, name, after), ', ' ORDER BY id) FROM audit WHERE kind IN ('server', 'published-server')"); got !=
		`Example admin changed servers.csv {"servers_added": 3, "servers_changed": 0, "servers_removed": 0}, Example admin changed servers.csv {"servers_added": 1, "servers_changed": 1, "servers_removed": 0}` {
		t.Error(got)
	}
	if n := b.count("SELECT count(*) FROM published_server WHERE host(server_address) = '192.0.2.21' AND upper(valid) <= now() AND deleted_at IS NULL"); n != 1 {
		t.Error("older flows lost the older public address")
	}
	if _, err := b.Create(b.ctx, b.operator, inputOf("servers", serversHead)); codeOf(err) != "refused" {
		t.Errorf("an operator imports servers: %v", err)
	}
}

// TestAFileOfServersKeepsWhatPeopleTyped: a file asks before it changes it, and a whole file takes away only what a file brought. What a firewall
// publishes stays too.
func TestAFileOfServersKeepsWhatPeopleTyped(t *testing.T) {
	b := newBench(t)
	b.serverByHand("Mine", "192.0.2.1", "192.0.2.2")
	b.load("servers", serversHead+"Gone,192.0.2.3,,,,,\nWall,192.0.2.4,,,,,\nStays,192.0.2.5,,,,,\nEdited,192.0.2.6,,,,,\n")
	_, err := b.store.Change(b.ctx, b.admin, false, func(ctx context.Context, tx *settings.Tx) error {
		tx.Source = "palo-alto"
		_, _, err := b.store.PublishedServers.CreateIn(ctx, tx, apitypes.PublishedServerInput{Name: "wall", Protocol: 6, PublicAddress: "203.0.113.80", PublicPort: 443, ServerAddress: "192.0.2.4", ServerPort: 443})
		return err
	})
	must(t, err)
	all, _, err := b.store.EveryServer(b.ctx)
	must(t, err)
	_, _, err = b.store.EnterpriseServers.Update(b.ctx, b.operator, all[0].Id, 1, apitypes.EnterpriseServerInput{Name: "Edited", Entries: []apitypes.ServerEntryInput{{Range: "192.0.2.7", Public: "no"}}}, false)
	must(t, err)
	i := b.planOf(b.admin, "servers", serversHead+"Mine,192.0.2.1,,,,,\nStays,192.0.2.5,,,,,\n", true)
	if p := i.Plan; p.Removed != 1 || p.Changed != 1 || p.Same != 2 || len(p.Questions) != 1 || p.Questions[0].WinnerValue != "192.0.2.2" || p.Questions[0].Object != "Mine" {
		t.Errorf("%+v", p)
	}
	if !strings.Contains(i.NeedsApproval, "remove 1 of 3 servers from files") {
		t.Errorf("it needs %q", i.NeedsApproval)
	}
	_, err = b.Apply(b.ctx, b.admin, i.Id, apitypes.ImportChoice{})
	must(t, err)
	b.wantServers("after a whole file", "Edited flo 2: 192.0.2.7\nGone csv ended 2: 192.0.2.3\nMine flo 1: 192.0.2.1, 192.0.2.2\nStays csv 1: 192.0.2.5\nWall csv 3: 192.0.2.4 tcp 443 public at 203.0.113.80 443")
	if i := b.planOf(b.admin, "servers", serversHead+"Stays,192.0.2.5,,,,,\n", true); i.Plan.Changed+i.Plan.Removed+i.Plan.Added != 0 {
		t.Errorf("the same file again: %+v", i.Plan)
	}
	// It adds to what a person typed, and that stays the person's.
	b.load("servers", serversHead+"Mine,192.0.2.8,,,,,\n")
	b.wantServers("after an address more", "Edited flo 2: 192.0.2.7\nGone csv ended 2: 192.0.2.3\nMine flo 2: 192.0.2.1, 192.0.2.2, 192.0.2.8\nStays csv 1: 192.0.2.5\nWall csv 3: 192.0.2.4 tcp 443 public at 203.0.113.80 443")
	i = b.planOf(b.admin, "servers", serversHead+"Mine,192.0.2.1,,,,,\nStays,192.0.2.5,,,,,\n", true)
	_, err = b.Apply(b.ctx, b.admin, i.Id, apitypes.ImportChoice{ReplaceEdits: true})
	must(t, err)
	b.wantServers("with a yes to replace edits", "Edited flo 2: 192.0.2.7\nGone csv ended 2: 192.0.2.3\nMine csv 3: 192.0.2.1\nStays csv 1: 192.0.2.5\nWall csv 3: 192.0.2.4 tcp 443 public at 203.0.113.80 443")
}

// ended says of each server whether it has ended, and gives its public addresses with the moments in which each one begins and ends.
func (b *bench) ended() string {
	b.t.Helper()
	return b.text(`SELECT string_agg(concat_ws(' ', s.name, s.source, CASE WHEN s.to_at <= now() THEN 'ended' END,
		(SELECT string_agg(concat_ws(' ', host(p.server_address), CASE WHEN lower_inf(p.valid) THEN 'from ever' ELSE 'later' END, CASE WHEN upper(p.valid) <= now() THEN 'ended' END), ', ' ORDER BY p.id)
			FROM published_server p WHERE p.server_id = s.id AND p.deleted_at IS NULL)), '; ' ORDER BY s.name) FROM server s`)
}

// TestAWholeFileEndsAServer: one that it leaves out keeps its number and its public address, for older flows. When it comes back it is the same server,
// and another one that had its public address since then keeps that time.
func TestAWholeFileEndsAServer(t *testing.T) {
	b := newBench(t)
	whole := func(content string) *apitypes.Import {
		t.Helper()
		i := b.planOf(b.admin, "servers", serversHead+content, true)
		if i.State != "planned" {
			t.Fatalf("%s %+v", i.State, i.Plan.Mistakes)
		}
		i, err := b.Apply(b.ctx, b.admin, i.Id, apitypes.ImportChoice{})
		must(t, err)
		return i
	}
	const portal, shop, other = "Portal,192.0.2.20,tcp,443,other,203.0.113.80,443\n", "Shop,192.0.2.30,tcp,443,other,203.0.113.80,443\n", "Other,192.0.2.40,,,,,\n"
	whole(portal + other)
	id := b.count("SELECT id FROM server WHERE name = 'Portal'")
	_, _, err := b.store.Dashboards.Create(b.ctx, b.operator, apitypes.DashboardInput{Name: "Busy", Shared: true, Enabled: true, Content: apitypes.DashboardContent{Panels: []apitypes.Panel{{Id: "a", Title: "Used", Visual: "number", Width: 1, Height: 1,
		Query: apitypes.Query{View: "counted", Kind: "total", Time: apitypes.TimeRange{Last: "24h"}, Selection: []apitypes.Term{{Field: "near.server", Op: "is", Values: []string{fmt.Sprint(id)}}}}}}}}, false)
	must(t, err)
	if p := whole(shop + other).Plan; p.Added != 1 || p.Removed != 1 || p.Changed != 0 || p.Rows[1].Before["addresses"] != "192.0.2.20 tcp 443 public at 203.0.113.80 443" {
		t.Errorf("%+v", p)
	}
	if got := b.ended(); got != "Other csv; Portal csv ended 192.0.2.20 from ever ended; Shop csv 192.0.2.30 later" {
		t.Error(got)
	}
	if i := whole(shop + other); i.Plan.Same != 2 || i.Plan.Removed != 0 {
		t.Errorf("the same file again: %+v", i.Plan)
	}
	b.load("published-servers", publishedHead+"Portal two,tcp,203.0.113.81,443,192.0.2.50,8443\n") // takes away a server that has no address any more, and not this one
	if p := whole(portal + other).Plan; p.Added != 0 || p.Changed != 1 || p.Removed != 2 || p.Rows[0].Before["until"] == "" || len(p.Questions) != 0 {
		t.Errorf("%+v", p)
	}
	if got := b.ended(); got != "Other csv; Portal csv 192.0.2.20 from ever ended, 192.0.2.20 later; Portal two csv ended 192.0.2.50 later ended; Shop csv ended 192.0.2.30 later ended" {
		t.Error(got)
	}
	if n := b.count("SELECT id FROM server WHERE name = 'Portal'"); n != id {
		t.Errorf("Portal has the number %d, and had %d", n, id)
	}
	if got := b.text("SELECT string_agg(after::text, ' ' ORDER BY id DESC) FROM audit WHERE kind = 'server' AND name = 'servers.csv'"); !strings.HasPrefix(got, `{"servers_added": 0, "servers_changed": 1, "servers_removed": 2}`) {
		t.Error(got)
	}
}

// TestAFileNamesAServerThatAPersonEnded: it stays ended, and the plan says so, unless the admin says that the file wins.
func TestAFileNamesAServerThatAPersonEnded(t *testing.T) {
	b := newBench(t)
	x := b.serverByHand("Payroll", "192.0.2.20")
	_, _, err := b.store.EnterpriseServers.Update(b.ctx, b.operator, x.Id, 1, apitypes.EnterpriseServerInput{Name: "Payroll", Entries: typedEntries(x), To: time.Now().Add(-time.Minute)}, false)
	must(t, err)
	for _, file := range []string{"Payroll,192.0.2.20,,,,,\n", "Payroll,192.0.2.20,,,,,\nPayroll,192.0.2.21,,,,,\n"} {
		i := b.load("servers", serversHead+file)
		if w := i.Plan.Effect.Warnings; len(w) != 1 || !strings.Contains(w[0], "in force: Payroll.") {
			t.Errorf("the plan warns of %q", w)
		}
		if q := i.Plan.Questions; len(q) != 1 || q[0].Field != "until" || q[0].WinnerValue == "" {
			t.Errorf("the plan asks %+v", q)
		}
		if got := b.ended(); got != "Payroll flo ended" {
			t.Error(got)
		}
	}
	i := b.planOf(b.admin, "servers", serversHead+"Payroll,192.0.2.20,,,,,\n", false)
	_, err = b.Apply(b.ctx, b.admin, i.Id, apitypes.ImportChoice{ReplaceEdits: true})
	must(t, err)
	if got := b.ended(); got != "Payroll csv" {
		t.Errorf("with a yes to replace edits: %s", got)
	}
	b.wantServers("then", "Payroll csv 4: 192.0.2.20, 192.0.2.21")
}

// TestAServerWithManyPublicAddresses: a firewall can publish as many under one name as one server has at most. A person still changes and ends it.
func TestAServerWithManyPublicAddresses(t *testing.T) {
	b := newBench(t)
	var file strings.Builder
	n := sort.Search(20_000, func(n int) bool { return len(wrongEntries(n+1)) > 0 })
	for i := range n {
		fmt.Fprintf(&file, "DMZ,tcp,203.0.113.%d,%d,192.0.2.%d,%d\n", i%250, 1000+i/250, i%250, 1000+i/250)
	}
	b.load("published-servers", publishedHead+file.String())
	all, _, err := b.store.EveryServer(b.ctx)
	must(t, err)
	in := apitypes.EnterpriseServerInput{Name: "DMZ", Note: "Ask first", Entries: typedEntries(&all[0])}
	begin := time.Now()
	x, _, err := b.store.EnterpriseServers.Update(b.ctx, b.operator, all[0].Id, all[0].Revision, in, false)
	must(t, err)
	in.To = time.Now()
	_, _, err = b.store.EnterpriseServers.Update(b.ctx, b.operator, x.Id, x.Revision, in, false)
	must(t, err)
	t.Logf("a server with %d public addresses is changed and ended in %v", n, time.Since(begin))
	if got := b.count("SELECT count(*) FROM published_server WHERE upper(valid) <= now() AND deleted_at IS NULL"); got != n || len(in.Entries) != n {
		t.Errorf("%d of %d public addresses have ended with their server, and %d were in the form", got, n, len(in.Entries))
	}
}

// wrongEntries says what is wrong with a server of n addresses.
func wrongEntries(n int) []apitypes.FieldProblem {
	list := make([]apitypes.ServerEntryInput, n)
	for i := range list {
		list[i] = apitypes.ServerEntryInput{Range: fmt.Sprintf("198.18.%d.%d", i/256, i%256), Public: "no"}
	}
	_, wrong := settings.ServerEntries(list)
	return wrong
}

// TestWhatAFileOfServersRefuses: each mistake has its line, also one that only the servers in flo show.
func TestWhatAFileOfServersRefuses(t *testing.T) {
	b := newBench(t)
	b.serverByHand("Mine", "192.0.2.1")
	b.load("servers", serversHead+"Used,192.0.2.3,,,,,\n")
	for _, c := range []struct {
		row, field, says string
		line             int64
	}{
		{",192.0.2.9,,,,,", "server", "is missing", 2}, {"!!,192.0.2.9,,,,,", "server", "no letter", 2}, {strings.Repeat("A", 121) + ",192.0.2.9,,,,,", "server", "120 at most", 2},
		{"A\u200bB,192.0.2.9,,,,,", "server", "one that nobody sees", 2}, {"\"A\nB\",192.0.2.9,,,,,", "server", "in one line", 2},
		{"A,,,,,,", "address", "is missing", 2}, {"A,192.0.2.1/24,,,,,", "address", "Did you mean", 2}, {"A,192.0.2.9,tls,,,,", "protocol", "tcp, udp", 2},
		{"A,192.0.2.9,tcp,https,,,", "ports", "443 or 8000-8100", 2}, {"A,192.0.2.9,tcp,70000,,,", "ports", "443 or 8000-8100", 2}, {"A,192.0.2.9,tcp,9-8,,,", "ports", "no range of ports", 2}, {"A,192.0.2.9,,443,,,", "protocol", "has no ports", 2},
		{"A,192.0.2.9,tcp,443,maybe,,", "public", "no, same or other", 2}, {"A,192.0.2.9,tcp,443,other,,", "public_address", "is not an address", 2}, {"A,192.0.2.9,tcp,443,same,203.0.113.8,", "public_address", "is only for", 2},
		{"A,192.0.2.9,,,,,\nB,192.0.2.10,,,,,\na,192.0.2.9,,,,,", "address", "line 2 too", 4},
		{"A,192.0.2.9,,,,,\nB,192.0.2.1,,,,,", "address", "The server Mine has the address 192.0.2.1 at the same time.", 3},
		{"A,192.0.2.9,tcp,443,,,\nB,192.0.2.9,tcp,80 443,,,", "address", "The server B has the address 192.0.2.9 tcp 443 at the same time.", 2},
		{"A,192.0.2.9,tcp,443,other,203.0.113.8,443\nB,192.0.2.10,tcp,443,other,203.0.113.8,", "public_port", "both ports are 0", 3},
		{"A,192.0.2.9,tcp,443,other,203.0.113.8,443\nB,192.0.2.10,tcp,,other,203.0.113.8,", "address", "has the public address 203.0.113.8 tcp 443 at the same time", 2},
	} {
		i := b.planOf(b.admin, "servers", serversHead+c.row+"\n", false)
		if i.State != "refused" || len(i.Plan.Mistakes) == 0 || i.Plan.Mistakes[0].Line != c.line || i.Plan.Mistakes[0].Field != c.field || !strings.Contains(i.Plan.Mistakes[0].Message, c.says) {
			t.Errorf("%q: %s %+v, want %q in %s at line %d", c.row, i.State, i.Plan.Mistakes, c.says, c.field, c.line)
		}
	}
	b.wantServers("after files with mistakes", "Mine flo 1: 192.0.2.1\nUsed csv 1: 192.0.2.3")
}

// TestTwoSourcesOfOneServer: the file of all servers, the file of published servers and a firewall name one server, and it stays one. The file that flo
// writes changes nothing when it comes back.
func TestTwoSourcesOfOneServer(t *testing.T) {
	b := newBench(t)
	b.load("servers", serversHead+"Portal,192.0.2.20,tcp,8000-9000,,,\nPortal,2001:db8:d001::20,tcp,443,same,,\n")
	b.load("published-servers", publishedHead+"portal,tcp,203.0.113.80,443,192.0.2.20,8443\nOther,tcp,203.0.113.81,443,192.0.2.30,8443\n")
	const want = "Other csv 1: 192.0.2.30 tcp 8443 public at 203.0.113.81 443\nPortal csv 2: 192.0.2.20 tcp 8000-9000, 192.0.2.20 tcp 8443 public at 203.0.113.80 443, 2001:db8:d001::20 tcp 443 public"
	b.wantServers("after both files", want)
	i := b.planOf(b.admin, "servers", serversHead+"Portal,192.0.2.20,tcp,8000-9000,,,\nPortal,192.0.2.20,tcp,8443,other,203.0.113.80,443\nPortal,2001:db8:d001::20,tcp,443,same,,\nOther,192.0.2.30,tcp,8443,other,203.0.113.81,443\n", true)
	if p := i.Plan; p.Same != 2 || p.Added+p.Changed+p.Removed != 0 {
		t.Errorf("%+v", p)
	}
	// A whole file of published servers without Other ends its address, and the server goes.
	i = b.planOf(b.admin, "published-servers", publishedHead+"portal,tcp,203.0.113.80,443,192.0.2.20,8443\n", true)
	_, err := b.Apply(b.ctx, b.admin, i.Id, apitypes.ImportChoice{})
	must(t, err)
	b.wantServers("after a whole file of published servers", want[strings.Index(want, "\n")+1:])
}

// TestAPublicAddressOfAFormMeetsAFile: one that a person typed has no begin, and neither has one of a file of servers. A file of published servers
// moves both, and older flows keep the older address.
func TestAPublicAddressOfAFormMeetsAFile(t *testing.T) {
	b := newBench(t)
	_, _, err := b.store.EnterpriseServers.Create(b.ctx, b.operator, apitypes.EnterpriseServerInput{Name: "Payroll", Entries: []apitypes.ServerEntryInput{
		{Range: "192.0.2.20", Protocol: 6, Ports: []apitypes.PortSpan{{From: 8443, To: 8443}}, Public: "other", PublicAddress: "203.0.113.80", PublicPort: 443}}}, false)
	must(t, err)
	b.load("servers", serversHead+"Shop,192.0.2.30,tcp,8443,other,203.0.113.81,443\n")
	i := b.planOf(b.admin, "published-servers", publishedHead+"Payroll,tcp,203.0.113.80,443,192.0.2.21,8443\nShop,tcp,203.0.113.81,443,192.0.2.31,8443\n", false)
	if i.State != "planned" || i.Plan.Changed != 1 || len(i.Plan.Questions) != 1 || i.Plan.Questions[0].WinnerValue != "192.0.2.20:8443" {
		t.Fatalf("%s %+v", i.State, i.Plan)
	}
	_, err = b.Apply(b.ctx, b.admin, i.Id, apitypes.ImportChoice{ReplaceEdits: true})
	must(t, err)
	if got := b.text("SELECT string_agg(concat_ws(' ', host(server_address), lower_inf(valid), upper_inf(valid)), ', ' ORDER BY server_address) FROM published_server"); got != "192.0.2.20 t f, 192.0.2.21 f t, 192.0.2.30 t f, 192.0.2.31 f t" {
		t.Error(got)
	}
}

// TestAnImportWhileAFormIsOpen: each change of its public addresses makes the open form of a server old. Else it would end what the import brought.
func TestAnImportWhileAFormIsOpen(t *testing.T) {
	b := newBench(t)
	open := map[string]*apitypes.EnterpriseServer{"Shop": b.serverByHand("Shop", "192.0.2.1"), "Backup": b.serverByHand("Backup", "192.0.2.2"), "Other": b.serverByHand("Other", "192.0.2.3")}
	for _, c := range []struct{ what, row, old string }{
		{"brings an address", "Shop,tcp,203.0.113.20,443,192.0.2.20,8443\n", "Shop"},
		{"gives it another one inside", "Shop,tcp,203.0.113.20,443,192.0.2.21,8443\n", "Shop"},
		{"gives it to another server", "Backup,tcp,203.0.113.20,443,192.0.2.21,8443\n", "Backup Shop"},
		{"ends it", "Other,tcp,203.0.113.21,443,192.0.2.22,8443\n", "Backup Other"},
	} {
		i := b.planOf(b.admin, "published-servers", publishedHead+c.row, true)
		_, err := b.Apply(b.ctx, b.admin, i.Id, apitypes.ImportChoice{})
		must(t, err)
		for name, x := range open {
			_, _, err := b.store.EnterpriseServers.Update(b.ctx, b.operator, x.Id, x.Revision, apitypes.EnterpriseServerInput{Name: name, Note: "Ask first", Entries: typedEntries(x)}, true)
			if (codeOf(err) == "wrong_revision") != strings.Contains(c.old, name) {
				t.Errorf("an import %s, and the open form of %s is saved: %v", c.what, name, err)
			}
			open[name], err = b.store.EnterpriseServers.Get(b.ctx, b.operator, x.Id)
			must(t, err)
		}
	}
}

// TestAServerWithAnotherNameThanInTheFile: somebody renamed it. Its public address stays with it, also when the file leads it to another port.
func TestAServerWithAnotherNameThanInTheFile(t *testing.T) {
	b := newBench(t)
	b.load("published-servers", publishedHead+"Payroll,tcp,203.0.113.80,443,192.0.2.20,8443\n")
	all, _, err := b.store.EveryServer(b.ctx)
	must(t, err)
	_, _, err = b.store.EnterpriseServers.Update(b.ctx, b.operator, all[0].Id, 1, apitypes.EnterpriseServerInput{Name: "Payroll system", Entries: typedEntries(&all[0])}, false)
	must(t, err)
	b.load("published-servers", publishedHead+"Payroll,tcp,203.0.113.80,443,192.0.2.20,9443\n")
	b.wantServers("after a file with the old name", "Payroll system flo 3: 192.0.2.20 tcp 9443 public at 203.0.113.80 443")
	b.load("published-servers", publishedHead+"Payroll,tcp,203.0.113.80,443,192.0.2.20,9443\nShop,tcp,203.0.113.81,443,192.0.2.30,8443\n")
	b.load("published-servers", publishedHead+"Shop,tcp,203.0.113.80,443,192.0.2.21,9443\n")
	b.wantServers("after a file with another name", "Payroll system flo 4: \nShop csv 2: 192.0.2.21 tcp 9443 public at 203.0.113.80 443, 192.0.2.30 tcp 8443 public at 203.0.113.81 443")
}

// TestAFileWithManyServers has as many rows as flo takes.
func TestAFileWithManyServers(t *testing.T) {
	b := newBench(t)
	file := func(servers, each int) string {
		var text strings.Builder
		text.WriteString(serversHead)
		for i := range servers {
			for j := range each {
				n := i*each + j
				fmt.Fprintf(&text, "Server %d,198.%d.%d.%d,tcp,443 8000-8100,,,\n", i, 18+n>>16, n>>8&255, n&255)
			}
		}
		return text.String()
	}
	stop := b.plansForNothing()
	begin := time.Now()
	b.load("servers", file(5000, 4))
	stop()
	t.Logf("20,000 rows are checked and applied in %v", time.Since(begin))
	if n := b.count("SELECT count(*) FROM server_entry"); n != 20_000 {
		t.Errorf("%d entries are there", n)
	}
	if n := b.count("SELECT count(*) FROM audit WHERE kind = 'server'"); n != 1 {
		t.Errorf("the audit has %d lines about it", n)
	}
	begin = time.Now()
	if i := b.planOf(b.admin, "servers", file(5000, 4), true); i.Plan.Same != 5000 {
		t.Errorf("the same file again: %+v", i.Plan.Same)
	}
	t.Logf("the same file is checked in %v", time.Since(begin))
	i, err := b.Create(b.ctx, b.admin, inputOf("servers", serversHead+"One more,192.0.2.1,,,,,\n"))
	must(t, err)
	_, _ = b.check(b.ctx, []byte(fmt.Sprintf(`{"import":%d}`, i.Id)), func(float64) {})
	i, err = b.Get(b.ctx, b.admin, i.Id)
	must(t, err)
	if i.State != "refused" || !strings.Contains(fmt.Sprintf("%+v", i.Plan.Mistakes), "5,000 servers") {
		t.Errorf("%s %+v", i.State, i.Plan.Mistakes)
	}
}

// TestManyPublishedServers: a firewall can publish thousands of ports, and each one joins its server by itself.
func TestManyPublishedServers(t *testing.T) {
	b := newBench(t)
	var text strings.Builder
	text.WriteString(publishedHead)
	const rows = 4000
	for i := range rows {
		fmt.Fprintf(&text, "Rule %d,tcp,203.0.113.%d,%d,192.0.2.%d,%d\n", i/2, i%200, 1000+i/200, i%200, 1000+i)
	}
	defer b.plansForNothing()()
	begin := time.Now()
	b.load("published-servers", text.String())
	if took := time.Since(begin); took > 2*time.Minute { // it was half an hour once
		t.Errorf("%d rows are checked and applied in %v", rows, took)
	}
	if n := b.count("SELECT count(*) FROM server"); n != rows/2 {
		t.Errorf("%d servers are there", n)
	}
	if n := b.count("SELECT count(*) FROM published_server p JOIN server s ON s.id = p.server_id AND s.name = p.name"); n != rows {
		t.Errorf("%d public addresses have their server", n)
	}
}
