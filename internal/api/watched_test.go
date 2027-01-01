package api

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/alerts"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// views gives the ranges that the audit says somebody saw.
func (w *world) views() []string {
	rows, err := w.db.Query(w.t.Context(), "SELECT coalesce(name, '') FROM audit WHERE action = 'viewed' AND kind = 'watch' ORDER BY id")
	must(w.t, err)
	list, err := pgx.CollectRows(rows, pgx.RowTo[string])
	must(w.t, err)
	return list
}

// keptContacts pins a list of contacts and one of conversations, and opens an alert about the range 203.0.113.0/24.
func (w *world) keptContacts() (contacts, talks apitypes.Investigation) {
	contacts, talks = w.investigation("INC-0043"), w.investigation("INC-0044")
	made[apitypes.Investigation](w.bench, w.operator, "POST", pinPath(contacts), pinOf("listContacts", object{"time": object{"last": "24h"}}))
	made[apitypes.Investigation](w.bench, w.operator, "POST", pinPath(talks), pinOf("listConversations", object{"view": "counted", "time": object{"last": "24h"}}))
	w.s.Alerts.List = alerts.List
	_, err := w.db.Exec(w.t.Context(), `WITH r AS (INSERT INTO alert_rule (name, kind, restricted, content) VALUES ('Contact', 'contact', true, '{}') RETURNING id)
		INSERT INTO alert (rule_id, cause_key, restricted, severity, opened_at, last_at, title, detail) SELECT r.id, 'range:203.0.113.0/24', true, 'critical', now(), now(), 'Contact with the threat range 203.0.113.0/24',
		'{"why":"It is on the list because: Ticket 1234.","about":[{"kind":"range","id":"203.0.113.0/24","name":"203.0.113.0/24"}]}' FROM r`)
	must(w.t, err)
	return contacts, talks
}

// TestWhoSawAThreat: each way to see a watched or threat range is one line in the audit for a person, a range and an hour.
func TestWhoSawAThreat(t *testing.T) {
	w := newWorld(t)
	watch := apitypes.WatchRangeInput{Prefix: "203.0.113.0/24", Class: "threat", Owner: "Example", Reason: "Ticket 1234", Confirm: true, Enabled: true}
	_, _, err := w.store.Watched.Create(t.Context(), w.actor(w.operator), watch, false)
	must(t, err)
	w.old()
	w.carry(usual...)
	w.older("198.18.1.10", "198.51.100.9", 3, 1) // so that flo can tell which network is new
	when, class := apitypes.TimeRange{Last: "24h"}, []model.Term{{Field: "far.class", Values: []string{"threat"}}}
	const prefix, threat = "203.0.113.0/24", "the class threat"
	pinned := w.investigation("INC-0042")
	pinned = made[apitypes.Investigation](w.bench, w.operator, "POST", pinPath(pinned), pinOf("query", pinAsk(object{"selection": class})))
	contacts, talks := w.keptContacts()
	for _, x := range []sighting{
		{"the page of an address", "GET", "/explain/address/203.0.113.9", nil, []string{prefix}},
		{"the search", "POST", "/search/parse", apitypes.SearchText{Text: "class:threat 203.0.113.0/24"}, []string{threat, prefix}},
		{"a ranking of the class", "POST", "/query", model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"near.host"}, Selection: class, Time: when}, []string{threat}},
		{"a typed text", "POST", "/query", model.Query{View: "counted", Kind: "total", Search: "threat", Time: when}, []string{threat}},
		{"a host in the range", "POST", "/query", model.Query{View: "counted", Kind: "total", Selection: []model.Term{{Field: "host", Values: []string{"203.0.113.9"}}}, Time: when}, []string{prefix}},
		{"a list of all flows", "POST", "/flows", model.FlowQuery{View: "all", Time: when}, []string{prefix}},
		{"a list of all conversations", "POST", "/conversations", model.ConversationQuery{View: "counted", Time: when}, []string{prefix}},
		{"an export", "POST", "/exports", apitypes.ExportRequest{Format: "csv", Flows: model.FlowQuery{View: "all", Selection: class, Time: when}}, []string{threat, prefix}},
		{"the page of a host", "POST", "/hosts/203.0.113.9", apitypes.Focus{Time: when}, []string{prefix}},
		{"the page of a server", "POST", "/servers/203.0.113.9", apitypes.Focus{Time: when}, []string{prefix}},
		{"the path to a host", "POST", "/path", apitypes.PathQuery{Near: "198.18.1.10", Far: "203.0.113.9", Time: when}, []string{prefix}},
		{"the path to a host by gateway", "POST", "/path/gateways", apitypes.PathQuery{Near: "198.18.1.10", Far: "203.0.113.9", Time: when}, []string{prefix}},
		{"the graph of a host", "POST", "/relations/graph", apitypes.GraphQuery{Open: []string{"203.0.113.9"}, Time: when}, []string{prefix}},
		{"host pairs", "POST", "/relations/pairs", apitypes.HostPairsQuery{Time: when}, []string{prefix}},
		{"new networks", "POST", "/security/new-destinations", apitypes.Focus{Time: apitypes.TimeRange{From: w.end.Add(-2 * time.Hour), To: w.end}}, []string{prefix}},
		{"an investigation", "GET", "/investigations/" + text(pinned.Id), nil, []string{threat}},
		{"pinned contacts", "GET", "/investigations/" + text(contacts.Id), nil, []string{prefix}},
		{"pinned conversations", "GET", "/investigations/" + text(talks.Id), nil, []string{prefix}},
		{"the list of alerts", "GET", "/alerts", nil, []string{prefix}},
		{"other traffic", "POST", "/query", model.Query{View: "counted", Kind: "total", Time: when}, nil},
	} {
		w.audited(x)
	}
	if n := w.count("SELECT count(*) FROM audit WHERE action = 'viewed' AND kind = 'watch' AND account_id IS DISTINCT FROM $1", w.operator.id); n != 0 {
		t.Errorf("%d views by a reader, who sees none", n)
	}
}

// sighting is one way to see a watched range, and what the audit has to say of it.
type sighting struct {
	name, method, path string
	in                 any
	want               []string
}

// audited looks twice, as an operator and as a reader. The audit has each range once.
func (w *world) audited(x sighting) {
	w.t.Helper()
	w.clock.Add(time.Hour)
	before := len(w.views())
	for range 2 {
		if r := w.send(w.reader, x.method, x.path, x.in); r.status >= 500 {
			w.t.Errorf("%s for a reader: %d %s", x.name, r.status, r.body)
		}
		if r := w.send(w.operator, x.method, x.path, x.in); r.status >= 300 {
			w.t.Errorf("%s: %d %s", x.name, r.status, r.body)
		}
		eventually(w.t, "the files", func() bool {
			return w.count("SELECT count(*) FROM job WHERE kind = 'export' AND state IN ('waiting', 'running')") == 0
		})
	}
	if got := w.views()[before:]; !slices.Equal(got, x.want) {
		w.t.Errorf("%s: the audit has %q, want %q", x.name, got, x.want)
	}
}

// TestARankingOfRanges names them in its rows, also in a pin and in a file.
func TestARankingOfRanges(t *testing.T) {
	w := newWorld(t)
	w.watch()
	when := apitypes.TimeRange{Last: "24h"}
	const prefix, threat = watched + "/32", "the class threat"
	ranges := model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"far.range", "far.class"}, Limit: 50, Time: when}
	pinned := w.investigation("INC-0045")
	pinned = made[apitypes.Investigation](w.bench, w.operator, "POST", pinPath(pinned), pinOf("query", pinAsk(object{"group_by": []string{"far.range"}, "limit": 50, "time": object{"last": "24h"}})))
	for _, x := range []sighting{
		{"a ranking of ranges and classes", "POST", "/query", ranges, []string{prefix, threat}},
		{"a pinned ranking of ranges", "GET", "/investigations/" + text(pinned.Id), nil, []string{prefix}},
		{"a file of a ranking", "POST", "/exports", apitypes.ExportRequest{Format: "csv", Query: ranges}, []string{prefix, threat}},
		{"a file of all flows", "POST", "/exports", apitypes.ExportRequest{Format: "csv", Flows: model.FlowQuery{View: "all", Time: when}}, []string{prefix}},
		{"a file of all conversations", "POST", "/exports", apitypes.ExportRequest{Format: "csv", Conversations: model.ConversationQuery{View: "counted", Time: when}}, []string{prefix}},
	} {
		w.audited(x)
	}
}

// TestTheVersionsNameARange: the list of versions says in words that a watched range was made.
func TestTheVersionsNameARange(t *testing.T) {
	w := newWorld(t)
	w.watch()
	made[apitypes.SettingsVersionList](w.bench, w.admin, "GET", "/settings-versions", nil)
	if got := w.views(); !slices.Equal(got, []string{watched + "/32"}) {
		t.Errorf("the audit has %q", got)
	}
}

// TestFindAnAddress: a search for an address, or for a range however it is written, finds what holds it and what is inside.
func TestFindAnAddress(t *testing.T) {
	w := newWorld(t)
	for _, p := range []string{"203.0.113.216/30", "2001:db8:1:5::/64"} {
		made[apitypes.RangeEntry](w.bench, w.admin, "POST", "/range-entries", apitypes.RangeEntryInput{Prefix: p, Function: "example"})
	}
	for find, want := range map[string]string{"198.18.1.225": "198.18.1.0/24 198.18.1.128/25", "203.0.113.217": "203.0.113.216/30", "203.0.113.0/24": "203.0.113.216/30",
		"2001:db8:1:5::1": "2001:db8:1:5::/64", "2001:0DB8:1:5::/64": "2001:db8:1:5::/64", "198.51.100.1": "", "198.18.1.5": "198.18.1.0/24"} {
		var got, entries []string
		for _, x := range made[listOf[apitypes.Range]](w.bench, w.admin, "GET", "/ranges?find="+find, nil).Items {
			got = append(got, x.Prefix)
		}
		for _, x := range made[listOf[apitypes.RangeEntry]](w.bench, w.admin, "GET", "/range-entries?find="+find, nil).Items {
			entries = append(entries, x.Prefix)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s finds the ranges %q, want %s", find, got, want)
		}
		if strings.HasPrefix(want, "2") && strings.Join(entries, " ") != want {
			t.Errorf("%s finds the entries %q, want %s", find, entries, want)
		}
	}
}

// TestOneLargeBodyAtATime: a second large import waits until the first is done. A small request does not.
func TestOneLargeBodyAtATime(t *testing.T) {
	b := newBench(t)
	b.s.large <- struct{}{} // the first one
	large := apitypes.ImportInput{Kind: "labels", Name: "labels.csv", Content: "label,range\n" + strings.Repeat("#\n", usualBody)}
	ended := make(chan int, 1)
	go func() { ended <- b.send(b.operator, "POST", "/imports", large).status }()
	made[apitypes.Import](b, b.operator, "POST", "/imports", apitypes.ImportInput{Kind: "labels", Name: "labels.csv", Content: "label,range\n"})
	select {
	case status := <-ended:
		t.Fatalf("a second large body did not wait: %d", status)
	case <-time.After(100 * time.Millisecond): // it can only pass too early
	}
	<-b.s.large
	if status := <-ended; status != 202 {
		t.Errorf("after the first one: %d", status)
	}
	if len(b.s.large) != 0 {
		t.Error("the place is not free again")
	}
}
