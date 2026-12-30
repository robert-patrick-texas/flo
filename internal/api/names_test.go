package api

import (
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// names stores what name servers said, and gives other hosts their names.
func (b *bench) names(lookedUp, given map[string]string) {
	b.t.Helper()
	for address, name := range lookedUp {
		_, err := b.db.Exec(b.t.Context(), "INSERT INTO host_name (address, name, looked_up_at) VALUES ($1, $2, now())", address, name)
		must(b.t, err)
	}
	for address, name := range given {
		made[apitypes.HostName](b, b.operator, "POST", "/host-names", apitypes.HostNameInput{Address: address, Name: name})
	}
}

// TestWhoMayDoWhatWithNames: everybody reads the names, an operator gives and changes them, and the rest is for admins.
func TestWhoMayDoWhatWithNames(t *testing.T) {
	b := newBench(t)
	b.names(map[string]string{"198.18.0.7": "dns.example.com"}, nil)
	in := apitypes.HostNameInput{Address: "198.18.0.7", Name: "Given.example.com"}
	list := func(of string) string {
		var out []string
		for _, x := range made[listOf[apitypes.HostName]](b, b.reader, "GET", "/host-names"+of, nil).Items {
			out = append(out, x.Name+" "+string(x.Source))
		}
		return strings.Join(out, ", ")
	}
	dns := made[listOf[apitypes.HostName]](b, b.reader, "GET", "/host-names", nil).Items[0]
	b.wants(b.reader, "POST", "/host-names", in, 403, "refused")
	if p := made[apitypes.Effect](b, b.operator, "POST", "/host-names?dry_run=true", in); p.Summary != "The host name given.example.com will be created." || list("") != "dns.example.com dns" {
		t.Errorf("a dry run says %q, and the list has %s", p.Summary, list(""))
	}
	one := made[apitypes.HostName](b, b.operator, "POST", "/host-names", in)
	b.wants(b.operator, "POST", "/host-names", in, 409, "taken")
	if list("") != "given.example.com flo" || list("?given=true") != "given.example.com flo" || list("?given=false") != "" {
		t.Errorf("the list has %s", list(""))
	}
	path := "/host-names/" + text(one.Id)
	in.Name = "other.example.com"
	b.wants(b.reader, "PUT", path+"?revision=1", in, 403, "refused")
	made[apitypes.HostName](b, b.operator, "PUT", path+"?revision=1", in)
	b.wants(b.operator, "PUT", path+"?revision=1", in, 409, "wrong_revision")
	b.wants(b.admin, "PUT", "/host-names/"+text(dns.Id)+"?revision=1", in, 404, "not_found")
	b.wants(b.admin, "DELETE", "/host-names/"+text(dns.Id)+"?revision=1", nil, 404, "not_found")
	b.wants(b.operator, "DELETE", path+"?revision=2", nil, 403, "refused")
	for _, dry := range []string{"", "?dry_run=true"} {
		b.wants(b.reader, "POST", "/host-names/clear"+dry, apitypes.HostNameClearing{}, 403, "refused")
		b.wants(b.operator, "POST", "/host-names/clear"+dry, apitypes.HostNameClearing{}, 403, "refused")
	}
	// It counts the name that the given one hides, and that one shows again when the given one is gone.
	if x := made[apitypes.HostNamesCleared](b, b.admin, "POST", "/host-names/clear?dry_run=true", apitypes.HostNameClearing{Range: "198.18.0.0/24"}); x.Names != 1 {
		t.Errorf("%d names would go", x.Names)
	}
	if r := b.send(b.admin, "DELETE", path+"?revision=2", nil); r.status != 204 {
		t.Errorf("%d %s", r.status, r.body)
	}
	if got := list(""); got != "dns.example.com dns" {
		t.Errorf("without the given name the list has %s", got)
	}
	b.wants(b.admin, "POST", "/host-names/clear", apitypes.HostNameClearing{Range: "everything"}, 400, "invalid")
	made[apitypes.HostNamesCleared](b, b.admin, "POST", "/host-names/clear", apitypes.HostNameClearing{})
	if got := list(""); got != "" {
		t.Errorf("after clearing the list has %s", got)
	}
}

// TestTheFileOfNames has the given ones only, and an apostrophe before a name that a spreadsheet would run.
func TestTheFileOfNames(t *testing.T) {
	b := newBench(t)
	b.names(map[string]string{"198.18.0.7": "dns.example.com"}, map[string]string{"198.18.0.8": "-1-1.example.com", "198.18.0.10": "pc.example.com", "2001:db8::8": "v6.example.com"})
	b.wants(b.operator, "GET", "/csv/hosts", nil, 403, "refused")
	if got, want := string(b.send(b.admin, "GET", "/csv/hosts", nil).body), "address,name\n198.18.0.8,'-1-1.example.com\n198.18.0.10,pc.example.com\n2001:db8::8,v6.example.com\n"; got != want {
		t.Errorf("the file is\n%swant\n%s", got, want)
	}
}

// TestAnAnswerHasTheGivenName: a table of hosts, a search and the answer about an address have the given name, and not the one of a name server.
func TestAnAnswerHasTheGivenName(t *testing.T) {
	w := newWorld(t)
	w.carry(flow{"198.18.1.10", "198.18.3.5", "S01 hosts", 50000, 700})
	w.names(map[string]string{"198.18.1.10": "dns.example.com", "198.18.3.5": "srv.example.com"}, map[string]string{"198.18.1.10": "given.example.com"})
	ask := model.Query{View: "counted", Kind: "ranking", Measure: "bytes", GroupBy: []string{"near.host"}, Time: model.TimeRange{Last: "6h"}}
	for _, x := range []struct{ search, has, hasNot string }{{"", "given.example.com", "dns.example.com"}, {"given.exa", "given.example.com", "srv.example.com"}, {"dns.exa", "", "example.com"}} {
		ask.Search = x.search
		if got := string(w.send(w.reader, "POST", "/query", ask).body); !strings.Contains(got, x.has) || strings.Contains(got, x.hasNot) {
			t.Errorf("the search %q gives %s", x.search, got)
		}
	}
	for address, given := range map[string]bool{"198.18.1.10": true, "198.18.3.5": false} {
		if x := made[model.AddressExplained](w.bench, w.reader, "GET", "/explain/address/"+address, nil); x.NameGiven != given || x.Name == "" {
			t.Errorf("%s has the name %s, given: %v", address, x.Name, x.NameGiven)
		}
	}
}
