package api

import (
	"encoding/csv"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestTheCSVFiles: each file has the columns of contract/csv.md, and no cell that a spreadsheet would run.
func TestTheCSVFiles(t *testing.T) {
	w := newWorld(t)
	made[apitypes.Organization](w.bench, w.admin, "POST", "/organizations", apitypes.OrganizationInput{Code: "x", Name: "=HYPERLINK(1)", Enabled: true})
	made[apitypes.RangeEntry](w.bench, w.admin, "POST", "/range-entries", apitypes.RangeEntryInput{Prefix: "203.0.113.64/27", Scope: "internet", Class: "extranet", Tags: map[string]string{"owner": "a", "zone": "b"}, Overrule: "fields", Expires: "2099-06-30", Reason: "A partner"})
	for _, p := range []string{"203.0.113.64/27", "203.0.113.9/32"} {
		_, _, err := w.store.Watched.Create(t.Context(), w.actor(w.operator), apitypes.WatchRangeInput{Prefix: p, Class: "threat", Owner: "Example", Reason: "Ticket 1234", Enabled: true}, false)
		must(t, err)
	}
	made[apitypes.Site](w.bench, w.admin, "POST", "/sites", apitypes.SiteInput{Code: "S03", Name: "Example S03", Kind: "field", Latitude: new(33.5), Longitude: new(-84.25), BehindIds: []int64{w.site["DC1"]}, Enabled: true})
	ports := entry("2001:db8:d001::20", 6, 443, "same")
	ports.Ports = append(ports.Ports, apitypes.PortSpan{From: 8000, To: 8100})
	w.addServer("Shop", entry("198.18.3.5", 6, 8443, "203.0.113.20"), ports, entry("198.18.3.16/28", 0, 0, ""), entry("198.18.3.6", 47, 0, ""))
	w.addServer("=1+2", entry("198.18.3.7", 17, 53, ""))
	_, err := w.db.Exec(t.Context(), `WITH c AS (INSERT INTO connection (name, kind, ranges, hides) VALUES ('Example partner', 'partner', '{192.0.2.40/32}', true) RETURNING id)
		INSERT INTO tunnel (connection_id, place, outside, other_end, ends_at_id, use, ports) SELECT id, 1, '{203.0.113.92,2001:db8:90::1}'::inet[], '{198.51.100.44/32}'::cidr[], $1::integer, 'main', '{udp/10000}' FROM c`, w.site["DC1"])
	must(t, err)
	made[apitypes.Label](w.bench, w.operator, "POST", "/labels", apitypes.LabelInput{Name: "#net", Ranges: []string{"192.0.2.0/27"}, Enabled: true})
	for kind, want := range map[string][]string{
		"sites":             {"code,name,region,kind,latitude,longitude,behind", "S01,Example S01,West,field,,,", "S03,Example S03,,field,33.5,-84.25,DC1"},
		"routers":           {"name,address,site,location,position,interfaces_from", "S01-r01,192.0.2.1,S01,,,router"},
		"interfaces":        {"router,name,index,description,speed,role,class,addresses,measured,only_sites", "S01-r01,Gi1,1,users LAN,,hosts,,,,"},
		"circuits":          {"name,router,interface,rate_in,rate_out,carrier,backup,internet", "S01 main,S01-r01,Te2,1000000,1000000,Example carrier,no,no"},
		"organizations":     {"code,name,parent", "ops-field,Field operations,ops", "x,'=HYPERLINK(1),"},
		"labels":            {"label,range", "Contractors,198.18.1.128/25", "'#net,192.0.2.0/27"},
		"published-servers": {"application,protocol,public_address,public_port,server_address,server_port,site", "Shop,tcp,203.0.113.20,443,198.18.3.5,8443,"},
		"servers":           {"server,address,protocol,ports,public,public_address,public_port", "'=1+2,198.18.3.7,udp,53,no,,", "Shop,198.18.3.5,tcp,8443,other,203.0.113.20,443", "Shop,2001:db8:d001::20,tcp,443 8000-8100,same,,", "Shop,198.18.3.16/28,,,no,,", "Shop,198.18.3.6,47,,no,,"},
		"connections":       {"name,kind,outside,other_end,ends_at,use,site,ranges,hides,ports", "Example partner,partner,203.0.113.92 2001:db8:90::1,198.51.100.44/32,DC1,main,,192.0.2.40/32,yes,udp/10000"},
		"ranges": {"prefix,site,scope,class,organization,function,tags,overrule,expires,reason", "198.18.1.0/24,S01,,,ops-field,,,,,", "203.0.113.64/27,,internet,extranet;threat,,,owner=a;zone=b,fields,2099-06-30,A partner",
			"203.0.113.9/32,,,threat,,,,,,Ticket 1234"},
	} {
		r := w.send(w.admin, "GET", "/csv/"+kind, nil)
		if r.status != 200 || !strings.HasPrefix(r.header.Get("Content-Type"), "text/csv") {
			t.Errorf("%s: %d %s", kind, r.status, r.body)
			continue
		}
		if _, err := csv.NewReader(strings.NewReader(string(r.body))).ReadAll(); err != nil {
			t.Errorf("%s is no CSV: %v", kind, err)
		}
		lines := strings.Split(string(r.body), "\n")
		if lines[0] != want[0] {
			t.Errorf("%s begins with %s", kind, lines[0])
		}
		for _, line := range want[1:] {
			if !strings.Contains("\n"+string(r.body), "\n"+line+"\n") {
				t.Errorf("%s lacks %s:\n%s", kind, line, r.body)
			}
		}
		for _, who := range []person{w.reader, w.operator} {
			if got, open := w.send(who, "GET", "/csv/"+kind, nil).status, kind == "organizations" || kind == "labels"; (got == 200) != open {
				t.Errorf("%s for another role than admin: %d", kind, got)
			}
		}
	}
	w.wants(w.admin, "GET", "/csv/accounts", nil, 404, "not_found")
}

// TestTheSearchLog: a search that names a host is one line for a person in ten minutes, whichever route it takes.
func TestTheSearchLog(t *testing.T) {
	b := newBench(t)
	day := model.TimeRange{Last: "24h"}
	for range 2 {
		made[model.Parsed](b, b.reader, "POST", "/search/parse", apitypes.SearchText{Text: "192.0.2.25 port:445"})
		made[model.Answer](b, b.reader, "POST", "/query", model.Query{View: "counted", Kind: "total", Time: day, Selection: []model.Term{{Field: "far.host", Values: []string{"192.0.2.26"}}}})
		made[model.FlowPage](b, b.operator, "POST", "/flows", model.FlowQuery{View: "all", Time: day, Search: "192.0.2.25 port:445"})
		made[model.Suggestions](b, b.reader, "POST", "/search/suggest", apitypes.SearchText{Text: "192.0"})
		made[model.AddressExplained](b, b.reader, "GET", "/explain/address/192.0.2.27", nil)
		made[model.Answer](b, b.reader, "POST", "/query", model.Query{View: "counted", Kind: "total", Time: day}) // names nobody
	}
	rows, err := b.db.Query(t.Context(), "SELECT actor || ': ' || text FROM search_log ORDER BY id")
	must(t, err)
	defer rows.Close()
	got := ""
	for rows.Next() {
		var line string
		must(t, rows.Scan(&line))
		got += line + "\n"
	}
	if want := "Example read-only: 192.0.2.25 port:445\nExample read-only: far.host:192.0.2.26\nExample operator: 192.0.2.25 port:445\nExample read-only: 192.0.2.27\n"; got != want {
		t.Errorf("the log has\n%swant\n%s", got, want)
	}
	// An admin reads it in the audit, and only when he asks for it.
	list := made[listOf[apitypes.AuditEntry]](b, b.admin, "GET", "/audit?action=searched&limit=1&by="+text(b.operator.id), nil)
	if list.Total != 1 || list.Items[0].Name != "192.0.2.25 port:445" || list.Items[0].By != "Example operator" || list.Items[0].Kind != "search" {
		t.Errorf("%+v", list)
	}
	list = made[listOf[apitypes.AuditEntry]](b, b.admin, "GET", "/audit?action=searched&find=192.0.2.2&limit=3", nil)
	if next := made[listOf[apitypes.AuditEntry]](b, b.admin, "GET", "/audit?action=searched&find=192.0.2.2&limit=3&cursor="+list.Next, nil); list.Total != 4 || len(next.Items) != 1 || next.Items[0].Name != "192.0.2.25 port:445" {
		t.Errorf("%+v, and then %+v", list, next)
	}
	for _, x := range made[listOf[apitypes.AuditEntry]](b, b.admin, "GET", "/audit?limit=1000", nil).Items {
		if x.Kind == "search" {
			t.Errorf("a search stands among the changes: %+v", x)
		}
	}
	b.wants(b.operator, "GET", "/audit?action=searched", nil, 403, "refused")
}

// TestALinkAndADisabledLabel: a link opens for whoever signs in. A question about a disabled thing counts as a use of it.
func TestALinkAndADisabledLabel(t *testing.T) {
	b := newBench(t)
	l := made[apitypes.Label](b, b.operator, "POST", "/labels", apitypes.LabelInput{Name: "Old", Ranges: []string{"192.0.2.0/24"}, Enabled: true})
	focus := apitypes.Focus{Time: model.TimeRange{Last: "1h"}, Selection: []model.Term{{Field: "label", Values: []string{text(l.Id)}}}}
	share := made[apitypes.Share](b, b.operator, "POST", "/shares", apitypes.ShareInput{Page: "/explore", Focus: focus})
	if got := made[apitypes.Share](b, b.reader, "GET", "/shares/"+share.Code, nil); got.Page != "/explore" || len(got.Changed) != 0 {
		t.Errorf("%+v", got)
	}
	threat := made[apitypes.Share](b, b.operator, "POST", "/shares", apitypes.ShareInput{Page: "/explore", Focus: apitypes.Focus{Search: "threat", Time: focus.Time}})
	b.wants(b.reader, "GET", "/shares/"+threat.Code, nil, 404, "not_found")
	made[apitypes.Label](b, b.operator, "PUT", "/labels/"+text(l.Id)+"?revision=1", apitypes.LabelInput{Name: "Old", Ranges: []string{"192.0.2.0/24"}})
	b.wants(b.reader, "POST", "/query", model.Query{View: "counted", Kind: "total", Time: focus.Time, Selection: focus.Selection}, 422, "disabled")
	report := made[listOf[apitypes.Disabled]](b, b.admin, "GET", "/disabled?kind=label", nil)
	if report.Total != 1 || report.Items[0].Uses30Days != 1 {
		t.Errorf("%+v", report)
	}
}

func TestTheOptionsAsInTheFile(t *testing.T) {
	b := newBench(t, `retention.flow_days = 15`)
	got := map[string]apitypes.Option{}
	for _, o := range made[listOf[apitypes.Option]](b, b.admin, "GET", "/options", nil).Items {
		got[o.Key] = o
		if o.From == "default" && o.Value != o.Default {
			t.Errorf("%s is %q, and its default is %q", o.Key, o.Value, o.Default)
		}
	}
	if o := got["retention.flow_days"]; o.Value != "15" || o.Default != "10" || !strings.HasSuffix(o.From, "config.toml:5") {
		t.Errorf("%+v", o)
	}
}
