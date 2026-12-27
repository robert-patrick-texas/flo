package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

const watchedRange = "203.0.113.8/29"

// guarded is the small network with a firewall at DC1: its router stands inside, and a second one outside. A threat range is watched.
func guarded(t *testing.T) (*world, apitypes.WatchRange) {
	w := newWorld(t)
	w.site["EDG"] = w.site["DC1"]
	w.router["EDG"] = made[apitypes.Router](w.bench, w.admin, "POST", "/routers", apitypes.RouterInput{Name: "EDG-r01", Address: "192.0.2.9", SiteId: w.site["DC1"], InterfacesFrom: "router", Enabled: true}).Id
	w.interfaces()
	for _, x := range made[listOf[apitypes.Interface]](w.bench, w.admin, "GET", "/interfaces?limit=100", nil).Items {
		role := map[string]string{"DC1-r01 Gi1": "router", "DC1-r01 Te2": "firewall", "EDG-r01 Gi1": "outside", "EDG-r01 Te2": "outside"}[x.Router.Name+" "+x.Name]
		if role != "" {
			made[apitypes.Interface](w.bench, w.admin, "PUT", "/interfaces/"+text(x.Id)+"?revision="+text(x.Revision), apitypes.InterfaceInput{Role: apitypes.InterfaceRole(role)})
		}
	}
	in := made[apitypes.WatchRange](w.bench, w.operator, "POST", "/watch-ranges", apitypes.WatchRangeInput{Prefix: watchedRange, Class: "threat", Owner: "Security desk", Reason: "Ticket 1234", Enabled: true})
	return w, in
}

var hour1 = apitypes.Focus{Time: apitypes.TimeRange{Last: "3h"}}

func (w *world) contacts() map[string]apitypes.Contact {
	w.t.Helper()
	by := map[string]apitypes.Contact{}
	for _, c := range made[apitypes.Contacts](w.bench, w.operator, "POST", "/security/contacts", hour1).Items {
		by[c.Host.Address+" "+string(c.Direction)+" "+c.Far.Address] = c
	}
	return by
}

// TestDidTheBlockWork: a host tried and was stopped, a scan was stopped, and a third one got through. While the router outside is silent,
// nobody knows about the first. The scan stays blocked: that verdict needs the router inside.
func TestDidTheBlockWork(t *testing.T) {
	w, entry := guarded(t)
	w.carry(flow{"198.18.1.10", "203.0.113.9", "S01 hosts", 443, 200}, flow{"198.18.1.10", "203.0.113.9", "DC1 hosts", 443, 200},
		flow{"203.0.113.10", "198.51.100.1", "EDG hosts", 22, 60},
		flow{"198.18.1.200", "203.0.113.11", "S01 hosts", 443, 300}, flow{"198.18.1.200", "203.0.113.11", "DC1 hosts", 443, 300}, flow{"198.51.100.1", "203.0.113.11", "EDG hosts", 443, 300})
	const try, probe, pass = "198.18.1.10 out 203.0.113.9", "198.51.100.1 in 203.0.113.10", "198.18.1.200 out 203.0.113.11"
	want := map[string]apitypes.ContactVerdict{try: "tried", probe: "blocked", pass: "through"}
	got := w.contacts()
	for key, verdict := range want {
		if c := got[key]; c.Verdict != verdict || c.Watch.Id != entry.Id || c.Watch.Reason != "Ticket 1234" || c.Flows != 1 {
			t.Errorf("%s: want %s, got %+v", key, verdict, c)
		}
	}
	if len(got) != len(want) || got[try].Bytes != 200 {
		t.Errorf("%d contacts: %+v", len(got), got)
	}
	w.sql("ALTER TABLE router_1m UPDATE reporting = false WHERE router = %d", w.router["EDG"])
	got = w.contacts()
	if c := got[try]; c.Verdict != "not-known" || !strings.Contains(c.Why, "EDG-r01 was silent") {
		t.Errorf("while the router outside is silent: %+v", c)
	}
	if c := got[probe]; c.Verdict != "blocked" {
		t.Errorf("the scan: %+v", c)
	}
}

// TestTheListOfWatchedRanges: the figures and the search backward stand beside each range. An operator adds, changes and disables, only an
// admin deletes, and each view is in the audit (D-26).
func TestTheListOfWatchedRanges(t *testing.T) {
	w, entry := guarded(t)
	list := func() apitypes.WatchRange {
		t.Helper()
		items := made[listOf[apitypes.WatchRange]](w.bench, w.operator, "GET", "/watch-ranges", nil).Items
		if len(items) != 1 {
			t.Fatalf("%+v", items)
		}
		return items[0]
	}
	for range 12 { // an open page, while the search waits: one look
		list()
	}
	if x := list(); x.ContactsWeek != nil || x.Search.State != "waiting" || x.Search.Summary != "" {
		t.Errorf("before anything was measured: %+v", x)
	}
	w.carry(usual...)
	_, err := w.db.Exec(t.Context(), `UPDATE job SET state = 'done', progress = 1, result = '{"summary": "No stored flow has contact with it."}' WHERE kind = 'backward-search'`)
	must(t, err)
	w.clock.Add(figuresKept)
	x := list()
	if x.ContactsWeek == nil || *x.ContactsWeek != 1 || !x.LastContact.Equal(w.end.Add(-60*60*1e9)) || x.Search.Summary != "No stored flow has contact with it." {
		t.Errorf("after a contact: %+v, %v", x, x.ContactsWeek)
	}
	path := "/watch-ranges/" + text(entry.Id) + "?revision="
	off := made[apitypes.WatchRange](w.bench, w.operator, "PUT", path+text(x.Revision), apitypes.WatchRangeInput{Prefix: watchedRange, Class: "threat", Owner: "Security desk", Reason: "Ticket 1234"})
	if off.Enabled || len(w.contacts()) != 0 {
		t.Errorf("a range that is disabled: %+v", off)
	}
	w.wants(w.operator, "DELETE", path+text(off.Revision), nil, http.StatusForbidden, "refused")
	if r := w.send(w.admin, "DELETE", path+text(off.Revision), nil); r.status != http.StatusNoContent {
		t.Errorf("an admin deletes it: %d %s", r.status, r.body)
	}
	var views int
	must(t, w.db.QueryRow(t.Context(), "SELECT count(*) FROM audit WHERE kind = 'watch' AND action = 'viewed'").Scan(&views))
	if views != 2 { // the list, and Contacts
		t.Errorf("%d views are in the audit", views)
	}
}

// TestAReaderOnThePageSecurity: a read-only account gets the patterns, without a word about who is watched.
func TestAReaderOnThePageSecurity(t *testing.T) {
	w, _ := guarded(t)
	w.old()
	w.carry(usual...)
	for _, route := range []string{"GET /watch-ranges", "POST /security/contacts"} {
		method, path, _ := strings.Cut(route, " ")
		var body any
		if method == "POST" {
			body = hour1
		}
		w.wants(w.reader, method, path, body, http.StatusForbidden, "refused")
	}
	for _, path := range []string{"/security/fan-out", "/security/new-destinations", "/security/rare-ports"} {
		mine, theirs := w.send(w.reader, "POST", path, hour1), w.send(w.operator, "POST", path, hour1)
		if mine.status != http.StatusOK || theirs.status != http.StatusOK {
			t.Errorf("%s: %d %s, %d %s", path, mine.status, mine.body, theirs.status, theirs.body)
		}
		for _, word := range []string{"threat", "watched", "Ticket", watchedRange} {
			if strings.Contains(string(mine.body), word) {
				t.Errorf("%s tells a reader %q: %s", path, word, mine.body)
			}
		}
	}
	fans := made[apitypes.FanOuts](w.bench, w.reader, "POST", "/security/fan-out", hour1)
	if len(fans.Items) == 0 || fans.Items[0].Host.Address != "198.18.1.10" || fans.Items[0].Hosts != 2 {
		t.Errorf("%+v", fans.Items)
	}
}
