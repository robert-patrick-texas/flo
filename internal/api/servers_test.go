package api

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

func entry(at string, protocol int64, port int64, public string) apitypes.ServerEntryInput {
	e := apitypes.ServerEntryInput{Range: at, Protocol: protocol, Public: "no"}
	if port != 0 {
		e.Ports = []apitypes.PortSpan{{From: port, To: port}}
	}
	switch public {
	case "":
	case "same":
		e.Public = "same"
	default:
		e.Public, e.PublicAddress, e.PublicPort = "other", public, 443
	}
	return e
}

func (b *bench) addServer(name string, entries ...apitypes.ServerEntryInput) apitypes.EnterpriseServer {
	b.t.Helper()
	entries = append([]apitypes.ServerEntryInput{}, entries...) // the contract has a list here, and no null
	return made[apitypes.EnterpriseServer](b, b.operator, "POST", "/enterprise-servers", apitypes.EnterpriseServerInput{Name: name, Entries: entries})
}

func (b *bench) serverNames(who person, query string) string {
	b.t.Helper()
	var out []string
	for _, x := range made[listOf[apitypes.EnterpriseServer]](b, who, "GET", "/enterprise-servers"+query, nil).Items {
		out = append(out, x.Name)
	}
	return strings.Join(out, ", ")
}

// TestWhoMayDoWhatWithServers: everybody reads them, an operator adds, changes and ends them, and only an admin deletes. The audit has one line
// for each change of the form.
func TestWhoMayDoWhatWithServers(t *testing.T) {
	b := newBench(t)
	in := apitypes.EnterpriseServerInput{Name: "Shop", Entries: []apitypes.ServerEntryInput{entry("198.18.3.5", 6, 8443, "203.0.113.20"), entry("2001:db8:d001::5", 6, 443, "same")}}
	b.wants(b.reader, "POST", "/enterprise-servers", in, 403, "refused")
	b.wants(b.reader, "POST", "/enterprise-servers?dry_run=true", in, 403, "refused")
	if p := made[apitypes.Effect](b, b.operator, "POST", "/enterprise-servers?dry_run=true", in); p.Summary != "The server Shop will be created." || b.serverNames(b.reader, "") != "" {
		t.Errorf("a dry run says %q, and the list has %s", p.Summary, b.serverNames(b.reader, ""))
	}
	one := made[apitypes.EnterpriseServer](b, b.operator, "POST", "/enterprise-servers", in)
	b.wants(b.operator, "POST", "/enterprise-servers", in, 409, "taken")
	path := "/enterprise-servers/" + text(one.Id)
	in.Name = "Web shop"
	b.wants(b.reader, "PUT", path+"?revision=1", in, 403, "refused")
	made[apitypes.EnterpriseServer](b, b.operator, "PUT", path+"?revision=1", in)
	b.wants(b.operator, "PUT", path+"?revision=1", in, 409, "wrong_revision")
	in.To = time.Now().Add(-time.Minute)
	ended := made[apitypes.EnterpriseServer](b, b.operator, "PUT", path+"?revision=2", in)
	if ended.To.IsZero() || len(ended.Entries) != 2 || b.serverNames(b.reader, "") != "" || b.serverNames(b.reader, "?ended=true") != "Web shop" {
		t.Errorf("an ended server is %+v", ended)
	}
	for _, x := range made[listOf[apitypes.PublishedServer]](b, b.reader, "GET", "/published-servers", nil).Items {
		if x.Name != "Web shop" || x.Server.Id != text(ended.Id) || x.Server.Name != "Web shop" || !x.To.Equal(ended.To) || !x.From.IsZero() {
			t.Errorf("its public address is %+v", x)
		}
	}
	b.wants(b.reader, "DELETE", path+"?revision=3", nil, 403, "refused")
	b.wants(b.operator, "DELETE", path+"?revision=3", nil, 403, "refused")
	if got := made[apitypes.EnterpriseServer](b, b.reader, "GET", path, nil); got.Name != "Web shop" || got.BytesDay != nil || got.CountedSince != nil || got.Reached != nil {
		t.Errorf("before anything is counted: %+v", got)
	}
	if r := b.send(b.admin, "DELETE", path+"?revision=3", nil); r.status != 204 {
		t.Errorf("%d %s", r.status, r.body)
	}
	b.wants(b.reader, "GET", path, nil, 404, "not_found")
	got := ""
	for _, line := range made[listOf[apitypes.AuditEntry]](b, b.admin, "GET", "/audit?kind=server", nil).Items {
		got = line.By + " " + line.Action + " " + line.Name + "\n" + got
	}
	if want := "Example operator created Shop\nExample operator changed Web shop\nExample operator changed Web shop\nExample admin deleted Web shop\n"; got != want {
		t.Errorf("the audit has\n%swant\n%s", got, want)
	}
	for method, path := range map[string]string{"POST": "/published-servers", "PUT": "/published-servers/100?revision=1", "DELETE": "/published-servers/100?revision=1"} { // the form of a server does it
		if r := b.send(b.admin, method, path, apitypes.PublishedServerInput{}); r.status != 405 {
			t.Errorf("%s %s: %d %s", method, path, r.status, r.body)
		}
	}
}

// TestAServerThatADashboardNames is in use: it cannot be deleted. What a server only shows can.
func TestAServerThatADashboardNames(t *testing.T) {
	w := newWorld(t)
	x := w.addServer("Payroll", entry("198.18.3.5", 6, 443, ""))
	board := made[apitypes.Dashboard](w.bench, w.operator, "POST", "/dashboards", apitypes.DashboardInput{Name: "Mine", Shared: true, Enabled: true, Content: apitypes.DashboardContent{
		Panels: []apitypes.Panel{{Id: "a", Title: "Payroll", Visual: "number", Width: 1, Height: 1, Query: apitypes.Query{View: "counted", Kind: "total", Time: apitypes.TimeRange{Last: "24h"}, Selection: []apitypes.Term{{Field: "near.server", Op: "is", Values: []string{text(x.Id)}}}}}}}})
	path := "/enterprise-servers/" + text(x.Id) + "?revision=1"
	w.wants(w.admin, "DELETE", path, nil, 409, "in_use")
	made[apitypes.Dashboard](w.bench, w.operator, "PUT", "/dashboards/"+text(board.Id)+"?revision=1", apitypes.DashboardInput{Name: "Mine", Shared: true, Enabled: true, Content: apitypes.DashboardContent{Panels: []apitypes.Panel{}}})
	made[apitypes.Label](w.bench, w.operator, "POST", "/labels", apitypes.LabelInput{Name: "Servers", Ranges: []string{"198.18.3.0/24"}, Enabled: true})
	if e := made[apitypes.EnterpriseServer](w.bench, w.reader, "GET", "/enterprise-servers/"+text(x.Id), nil).Entries[0]; e.Label.Name != "Servers" || e.Site.Name != "DC1" {
		t.Errorf("the entry is %+v", e)
	}
	for _, l := range made[listOf[apitypes.Label]](w.bench, w.admin, "GET", "/labels", nil).Items {
		if r := w.send(w.admin, "DELETE", "/labels/"+text(l.Id)+"?revision="+text(l.Revision), nil); r.status != 204 {
			t.Errorf("a label that only a server shows: %d %s", r.status, r.body)
		}
	}
	if r := w.send(w.admin, "DELETE", path, nil); r.status != 204 {
		t.Errorf("%d %s", r.status, r.body)
	}
}

// TestWhatFloKnowsOfAServer comes from the merged ranges and the names of hosts, and changes with them. A search looks in all of it.
func TestWhatFloKnowsOfAServer(t *testing.T) {
	w := newWorld(t)
	made[apitypes.RangeEntry](w.bench, w.admin, "POST", "/range-entries", apitypes.RangeEntryInput{Prefix: "198.18.3.0/28", Site: "DC1", Organization: "ops", Function: "servers", Tags: map[string]string{"env": "prod"}})
	made[apitypes.RangeEntry](w.bench, w.admin, "POST", "/range-entries", apitypes.RangeEntryInput{Prefix: "2001:db8:1::/48", Site: "S01"})
	w.names(map[string]string{"198.18.3.5": "payroll01.example.com"}, nil)
	w.watches("198.18.1.7/32")
	w.addServer("Payroll 10", entry("198.18.3.5", 6, 443, "203.0.113.20"), entry("2001:db8:1::5", 6, 443, "same"))
	w.addServer("payroll 9", entry("198.18.1.7", 0, 0, ""))
	w.addServer("Backup", entry("198.18.1.128/25", 0, 0, ""))
	w.addServer("Nowhere", entry("192.0.2.200", 0, 0, ""))
	w.addServer("Empty")
	x := made[listOf[apitypes.EnterpriseServer]](w.bench, w.reader, "GET", "/enterprise-servers?find=203.0.113.20", nil)
	if x.Total != 1 {
		t.Fatalf("the public address finds %+v", x.Items)
	}
	raw, _ := json.Marshal(x.Items[0].Entries)
	want := fmt.Sprintf(`[{"class":"internal","function":"servers","host_name":"payroll01.example.com","organization":{"detail":"ops","id":"%s","kind":"organization","name":"Operations"},"ports":[{"from":443,"to":443}],"protocol":6,"public":"other","public_address":"203.0.113.20","public_port":443,"range":"198.18.3.5","site":{"detail":"Example DC1","id":"%d","kind":"site","name":"DC1"},"source":"flo","tags":{"env":"prod"}},`+
		`{"class":"internal","ports":[{"from":443,"to":443}],"protocol":6,"public":"same","range":"2001:db8:1::5","site":{"detail":"Example S01","id":"%d","kind":"site","name":"S01"},"source":"flo","tags":{}}]`, x.Items[0].Entries[0].Organization.Id, w.site["DC1"], w.site["S01"])
	if string(raw) != want {
		t.Errorf("its entries are\n%s\nwant\n%s", raw, want)
	}
	for query, want := range map[string]string{
		"": "Backup, Empty, Nowhere, payroll 9, Payroll 10", "?find=PAYROLL": "payroll 9, Payroll 10", "?find=payroll-10": "Payroll 10", "?find=env=prod": "Payroll 10", "?find=contractors": "Backup", "?find=field+operations": "Backup, payroll 9",
		"?find=198.18.0.0/22": "Backup, payroll 9, Payroll 10", "?find=198.18.1.200": "Backup", "?find=2001:db8:1::/64": "Payroll 10", "?find=nothing": "", "?find=servers": "Payroll 10",
		"?public=yes": "Payroll 10", "?public=no": "Backup, Empty, Nowhere, payroll 9", "?public=finding": "",
		"?site=" + text(w.site["S01"]): "Backup, payroll 9, Payroll 10", "?site=0": "Empty, Nowhere", "?organization=0": "Nowhere, Payroll 10",
		"?order=-name": "Payroll 10, payroll 9, Nowhere, Empty, Backup", "?order=organization": "Backup, payroll 9, Payroll 10, Empty, Nowhere", "?order=-changed_at": "Empty, Nowhere, Backup, payroll 9, Payroll 10",
		"?limit=2&order=changed_at": "Payroll 10, payroll 9",
	} {
		if got := w.serverNames(w.reader, query); got != want {
			t.Errorf("%s gives %q, want %q", query, got, want)
		}
	}
	lines := ""
	for _, x := range made[apitypes.ServerSiteList](w.bench, w.reader, "GET", "/enterprise-servers/sites", nil).Items {
		lines += fmt.Sprintf("%s %d %v, ", x.Site.Name, x.Servers, x.BytesDay == nil)
	}
	if lines != "DC1 1 true, S01 3 true, No known site 2 true, " {
		t.Errorf("the lines by site: %s", lines)
	}
	// Nothing tells a read-only account that somebody watches an address. An operator sees it, and the audit has that look.
	class := func(who person) string {
		return made[listOf[apitypes.EnterpriseServer]](w.bench, who, "GET", "/enterprise-servers?find=payroll+9", nil).Items[0].Entries[0].Class
	}
	looks := func() int64 {
		return made[listOf[apitypes.AuditEntry]](w.bench, w.admin, "GET", "/audit?kind=watch&action=viewed", nil).Total
	}
	before := looks()
	if got := class(w.reader); got != "internal" || looks() != before {
		t.Errorf("a reader sees the class %s", got)
	}
	if got := class(w.operator); !strings.Contains(got, "watched") || looks() != before+1 {
		t.Errorf("an operator sees the class %s", got)
	}
}

// counts writes rows of server_5m as flo-worker does: src and dst say the server and its site, such as "101 DC1", or nothing.
func (w *world) counts(mark uint64, until time.Time) func(src, dst string, bytes int) {
	w.t.Helper()
	flows := w.flows
	must(w.t, chdb.Exec(w.t.Context(), flows, fmt.Sprintf("INSERT INTO server_counted (collector, batch, taken, oldest, until, servers, version) VALUES (1, 9, 9, 0, %d, %d, 1)", until.Unix(), mark)))
	return func(src, dst string, bytes int) {
		end := func(text string) (id int64, site int64) {
			var code string
			_, _ = fmt.Sscan(text, &id, &code)
			return id, w.site[code]
		}
		a, at := end(src)
		b, bt := end(dst)
		at5 := until.Add(-time.Hour).Truncate(5 * time.Minute).Unix()
		for _, row := range [][5]int64{{a, 2, at, b, bt}, {b, 1, bt, a, at}} {
			if row[0] != 0 {
				must(w.t, chdb.Exec(w.t.Context(), flows, fmt.Sprintf("INSERT INTO server_5m (time, server, direction, site, far_server, far_site, category, initiator, collector, bytes, packets, flows, batch) VALUES (%d, %d, %d, %d, %d, %d, 1, 1, 1, %d, 1, 1, 9)", at5, row[0], row[1], row[2], row[3], row[4], bytes)))
			}
		}
	}
}

// TestTheTrafficOfServers: what two addresses of one server exchange counts once for it, and what two servers exchange once for their site. A server that
// is not counted yet has no figure, and never zero.
func TestTheTrafficOfServers(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...) // else the flow database holds nothing
	a := w.addServer("A", entry("198.18.3.5", 0, 0, ""), entry("198.18.1.5", 0, 0, ""))
	b := w.addServer("B", entry("198.18.3.6", 0, 0, ""))
	c := w.addServer("C", entry("198.18.3.7", 0, 0, ""))
	table, _, err := w.store.Servers(t.Context())
	must(t, err)
	must(t, w.store.ServersCounted(t.Context(), table, w.end.AddDate(0, 0, -10)))
	put := w.counts(table.Mark(), w.end)
	id := func(x apitypes.EnterpriseServer, site string) string { return text(x.Id) + " " + site }
	put(id(a, "DC1"), "0 S02", 1000)
	put("0 S02", id(a, "S01"), 200)
	put(id(a, "DC1"), id(a, "S01"), 30)
	put(id(a, "DC1"), id(b, "DC1"), 4000)
	put(id(b, "DC1"), id(a, "S01"), 50000)
	// Each answer to a change says whether the days are counted again: flo servers tells it to the person.
	if x := made[apitypes.EnterpriseServer](w.bench, w.operator, "PUT", "/enterprise-servers/"+text(c.Id)+"?revision=1", apitypes.EnterpriseServerInput{Name: "C", Note: "Ask first", Entries: []apitypes.ServerEntryInput{entry("198.18.3.7", 0, 0, "")}}); x.Counting {
		t.Error("a new note has the days counted again")
	}
	if x := w.addServer("New", entry("198.18.3.8", 0, 0, "")); !x.Counting {
		t.Error("a new server has no day counted again")
	}
	list := func(query string) string {
		got := ""
		for _, x := range made[listOf[apitypes.EnterpriseServer]](w.bench, w.reader, "GET", "/enterprise-servers"+query, nil).Items {
			amount := "null"
			if x.BytesDay != nil {
				amount = fmt.Sprint(*x.BytesDay)
			}
			got += fmt.Sprintf("%s %s %v, ", x.Name, amount, x.Counting)
		}
		return got
	}
	// New is not in the servers that were counted last, so the days are counted again.
	if got, want := list("?order=-bytes_day"), "A 55230 true, B 54000 true, C 0 true, New null true, "; got != want {
		t.Errorf("the servers have %s want %s", got, want)
	}
	lines := func(query string) string {
		got := ""
		for _, x := range made[apitypes.ServerSiteList](w.bench, w.reader, "GET", "/enterprise-servers/sites"+query, nil).Items {
			got += fmt.Sprintf("%s %d %v, ", x.Site.Name, x.Servers, *x.BytesDay)
		}
		return got
	}
	if got, want := lines(""), "DC1 4 55030, S01 1 50230, "; got != want {
		t.Errorf("the sites have %s want %s", got, want)
	}
	if got, want := lines("?find=198.18.3.6"), "DC1 1 54000, "; got != want {
		t.Errorf("B alone has %s want %s", got, want)
	}
}

// TestTheFirstCount: flo counts from the first flow record on, and says so until the stored days are counted once. Before that nothing is counted.
func TestTheFirstCount(t *testing.T) {
	w := newWorld(t)
	w.addServer("A", entry("198.18.3.5", 0, 0, ""))
	says := func(when string, want bool) {
		t.Helper()
		w.clock.Add(figuresKept)
		if x := made[listOf[apitypes.EnterpriseServer]](w.bench, w.reader, "GET", "/enterprise-servers", nil).Items[0]; x.Counting != want || x.BytesDay != nil {
			t.Errorf("%s: counting is %v and not %v, and the amount is %v", when, x.Counting, want, x.BytesDay)
		}
	}
	says("no flow record is stored", false)
	w.carry(usual...)
	says("flo-worker has not looked yet", true)
	w.counts(0, time.Unix(0, 0))
	says("the first count runs", true)
}

// TestAServerThatIsNotCounted has no address yet, for example. Nobody knows whether it was reached, and 0 would say that nobody came.
func TestAServerThatIsNotCounted(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	c := w.addServer("C", entry("198.18.3.7", 0, 0, ""))
	table, _, err := w.store.Servers(t.Context())
	must(t, err)
	must(t, w.store.ServersCounted(t.Context(), table, w.end.AddDate(0, 0, -10)))
	w.counts(table.Mark(), w.end)(text(c.Id)+" DC1", "0 S02", 1000)
	bare := w.addServer("Bare")
	if x := made[apitypes.EnterpriseServer](w.bench, w.reader, "GET", "/enterprise-servers/"+text(bare.Id), nil); x.Reached != nil || x.BytesDay != nil {
		t.Errorf("a server that is not counted is %+v", x)
	}
	if x := made[apitypes.EnterpriseServer](w.bench, w.reader, "GET", "/enterprise-servers/"+text(c.Id), nil); x.Reached == nil || *x.Reached != 0 {
		t.Error("nobody reached C, and flo does not say so")
	}
}

// TestTheTrafficOfManySites: all lines come from one look at the pairs of servers, however many sites there are.
func TestTheTrafficOfManySites(t *testing.T) {
	const sites, servers = 1000, 20
	d := &serverDay{at: map[serverSite]float64{}, twice: map[serverPair]double{}}
	at := map[uint32][]*apitypes.EnterpriseServer{}
	for site := range uint32(sites) {
		for i := range uint32(servers) {
			x := &apitypes.EnterpriseServer{Id: int64(site*servers + i + 1), CountedSince: new(time.Time)}
			at[site] = append(at[site], x)
			d.at[serverSite{uint32(x.Id), site}] = 1000
			for j := range uint32(servers) {
				d.twice[serverPair{uint32(x.Id), site, site*servers + j + 1}] = double{here: 1, all: 1}
			}
		}
	}
	at[sites] = []*apitypes.EnterpriseServer{{Id: 1}} // not counted yet
	begin := time.Now()
	sums := d.bySite(at)
	if took := time.Since(begin); took > time.Second { // it takes 0.03 s. With one look for each site, 2.5 s
		t.Errorf("%d pairs at %d sites take %v", len(d.twice), sites, took)
	}
	if len(sums) != sites || *sums[0] != servers*1000-servers*servers || *sums[sites-1] != *sums[0] {
		t.Errorf("%d sites have traffic, and the first one %v", len(sums), *sums[0])
	}
}

// TestTooManyPairsOfServers: beyond the limit no amount is known. It is never a part of the truth.
func TestTooManyPairsOfServers(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	w.addServer("A", entry("198.18.3.5", 0, 0, ""))
	table, _, err := w.store.Servers(t.Context())
	must(t, err)
	must(t, w.store.ServersCounted(t.Context(), table, w.end.AddDate(0, 0, -10)))
	w.counts(table.Mark(), w.end)
	must(t, chdb.Exec(t.Context(), w.flows, fmt.Sprintf("INSERT INTO server_5m (time, server, direction, site, far_server, far_site, category, initiator, collector, bytes, packets, flows, batch) SELECT toDateTime(%d), 1000 + number %% 1000, 1, 101, 1000 + intDiv(number, 1000), 101, 1, 1, 1, 1, 1, 1, 9 FROM numbers(%d)", w.end.Add(-time.Hour).Unix()/300*300, maxServerSums+1)))
	if x := made[listOf[apitypes.EnterpriseServer]](w.bench, w.reader, "GET", "/enterprise-servers", nil).Items[0]; x.BytesDay != nil {
		t.Errorf("a server shows %g bytes, and flo did not read all pairs", *x.BytesDay)
	}
}

// TestManyServersInAList: each order and each filter, with as many servers as flo takes.
func TestManyServersInAList(t *testing.T) {
	w := newWorld(t)
	_, err := w.store.Change(t.Context(), audit.System, false, func(ctx context.Context, tx *settings.Tx) error {
		tx.Source = "csv"
		list := make([]settings.ServerWrite, 5000)
		for i := range list {
			list[i].Name = fmt.Sprintf("Server %d", i)
			for j := range 4 {
				list[i].Entries = append(list[i].Entries, entry(fmt.Sprintf("198.18.%d.%d", i/60, i%60*4+j), 6, 443, ""))
			}
		}
		_, err := tx.PutServers(ctx, "servers.csv", list)
		return err
	})
	must(t, err)
	w.serverNames(w.reader, "") // the first look after a change reads all of them
	for _, query := range []string{"", "?order=-name", "?order=organization", "?order=-bytes_day", "?order=source", "?order=-changed_at", "?find=server+49", "?find=198.18.1.0/24", "?find=field", "?public=no", "?public=finding", "?site=0", "?organization=0", "/sites", "/sites?find=server"} {
		begin := time.Now()
		if r := w.send(w.reader, "GET", "/enterprise-servers"+query, nil); r.status != 200 {
			t.Errorf("%s: %d %s", query, r.status, r.body)
		}
		took := time.Since(begin)
		t.Logf("%s takes %v", query, took)
		if took > 3*time.Second { // the aim is 300 ms. A slow machine that runs other tests too is no fault
			t.Errorf("%s takes %v", query, took)
		}
	}
}
