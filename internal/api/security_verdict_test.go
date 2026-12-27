package api

import (
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// refusal is the port of a flow that holds only a reset.
const refusal = 9999

// verdicts gives each contact as "threat tried 200", by "host direction address".
func (w *world) verdicts(in apitypes.Focus) (map[string]string, apitypes.Contacts) {
	w.t.Helper()
	by, got := map[string]string{}, made[apitypes.Contacts](w.bench, w.operator, "POST", "/security/contacts", in)
	for _, c := range got.Items {
		by[c.Host.Address+" "+string(c.Direction)+" "+c.Far.Address] = string(c.Watch.Class) + " " + string(c.Verdict) + " " + text(int64(c.Bytes))
	}
	return by, got
}

func (w *world) expects(name string, got, want map[string]string) {
	w.t.Helper()
	for key, verdict := range want {
		if got[key] != verdict {
			w.t.Errorf("%s: %s is %q, and not %q", name, key, got[key], verdict)
		}
	}
}

const one, two, public = "198.18.1.10", "198.18.1.200", "198.51.100.1" // two hosts of S01, and the address that the firewall gives them

// contested has a scan that the firewall refuses, hosts that it stops with and without a refusal, and contacts that get through.
func contested(t *testing.T) *world {
	w, _ := guarded(t)
	made[apitypes.WatchRange](w.bench, w.operator, "POST", "/watch-ranges", apitypes.WatchRangeInput{Prefix: "203.0.113.128/29", Class: "watched", Owner: "Security desk", Reason: "Partner", Enabled: true})
	tries := func(host, far string, port uint16, bytes uint64) []flow {
		return []flow{{host, far, "S01 hosts", port, bytes}, {host, far, "DC1 hosts", port, bytes}}
	}
	flows := []flow{{"203.0.113.8", public, "EDG hosts", 22, 60}, {public, "203.0.113.8", "EDG hosts", refusal, 40}, // a scan that the firewall refuses
		{"203.0.113.9", public, "EDG hosts", 22, 60}, {public, "203.0.113.9", "EDG hosts", refusal, 40},
		{"203.0.113.10", public, "EDG hosts", 22, 60}, {"203.0.113.10", one, "DC1 wan", refusal, 40}, // the firewall refuses the host inside
		{public, "203.0.113.11", "EDG hosts", 443, 200},
		{public, "203.0.113.12", "EDG hosts", 443, 200}, {"203.0.113.12", public, "EDG hosts", 50000, 900}, {"203.0.113.12", one, "DC1 wan", 50000, 900},
		{public, "203.0.113.130", "EDG hosts", 443, 200}}
	flows = append(flows, tries(one, "203.0.113.9", 443, 200)...)
	flows = append(flows, tries(one, "203.0.113.10", 443, 200)...)
	flows = append(flows, tries(one, "203.0.113.11", 443, 200)...)
	flows = append(flows, tries(one, "203.0.113.11", 22, 70)...)
	flows = append(flows, tries(one, "203.0.113.12", 443, 200)...)
	flows = append(flows, tries(two, "203.0.113.12", 443, 300)...)
	flows = append(flows, tries(one, "203.0.113.130", 443, 200)...)
	w.carry(flows...)
	w.sql("ALTER TABLE flow UPDATE tcp_flags = 20 WHERE dst_port = %d", refusal)
	return w
}

// TestVerdictsHoldWhateverIsSelected: the evidence for a verdict is all that the routers saw. A refusal proves nothing, and the selection
// of a router, a service or a direction never changes what happened.
func TestVerdictsHoldWhateverIsSelected(t *testing.T) {
	w := contested(t)
	got, all := w.verdicts(hour1)
	w.expects("everything", got, map[string]string{
		public + " in 203.0.113.8": "threat blocked 60", public + " out 203.0.113.8": "threat blocked 40",
		one + " out 203.0.113.9": "threat tried 200", public + " in 203.0.113.9": "threat blocked 60",
		one + " out 203.0.113.10": "threat tried 200", one + " in 203.0.113.10": "threat blocked 40", public + " in 203.0.113.10": "threat blocked 60",
		one + " out 203.0.113.11": "threat through 270",
		one + " out 203.0.113.12": "threat through 200", one + " in 203.0.113.12": "threat through 900", two + " out 203.0.113.12": "threat not-known 300",
		one + " out 203.0.113.130": "watched through 200"})
	if len(got) != 13 || all.Ranges != 2 || all.Items[len(all.Items)-1].Watch.Class != "watched" {
		t.Errorf("%d contacts of %d ranges, and the watched one is not the last: %v", len(got), all.Ranges, got)
	}
	chosen := func(field, value string) apitypes.Focus {
		in := hour1
		in.Selection = []apitypes.Term{{Field: field, Values: []string{value}}}
		return in
	}
	got, _ = w.verdicts(chosen("service", "tcp/22"))
	w.expects("the service that was stopped", got, map[string]string{one + " out 203.0.113.11": "threat tried 70"})
	got, _ = w.verdicts(chosen("service", "tcp/443"))
	w.expects("the service that got through", got, map[string]string{one + " out 203.0.113.11": "threat through 200"})
	got, _ = w.verdicts(chosen("dscp", "0"))
	w.expects("a part of the traffic", got, map[string]string{one + " out 203.0.113.11": "threat not-known 270", one + " out 203.0.113.9": "threat tried 200"})
	got, _ = w.verdicts(chosen("router", text(w.router["S01"])))
	w.expects("the router of the site", got, map[string]string{one + " out 203.0.113.9": "threat tried 200", one + " out 203.0.113.12": "threat through 200"})
	got, _ = w.verdicts(chosen("router", text(w.router["EDG"])))
	w.expects("the router outside", got, map[string]string{public + " out 203.0.113.11": "threat through 200"})
	in := hour1
	in.Direction = "out"
	got, _ = w.verdicts(in)
	w.expects("only what hosts sent", got, map[string]string{one + " out 203.0.113.12": "threat through 200", two + " out 203.0.113.12": "threat not-known 300", one + " in 203.0.113.12": ""})
	in.Direction = "in"
	got, _ = w.verdicts(in)
	w.expects("only what came", got, map[string]string{one + " in 203.0.113.10": "threat blocked 40", one + " out 203.0.113.12": "", one + " in 203.0.113.12": "threat through 900"})

	made[apitypes.WatchRange](w.bench, w.operator, "POST", "/watch-ranges", apitypes.WatchRangeInput{Prefix: one + "/32", Class: "watched", Owner: "Security desk", Reason: "Ticket 9", Enabled: true, Confirm: true})
	got, _ = w.verdicts(hour1)
	w.expects("the host is watched too", got, map[string]string{one + " out 203.0.113.9": "threat tried 200", "203.0.113.9 in " + one: "watched not-known 200"})
	w.clock.Add(figuresKept)
	for _, x := range made[listOf[apitypes.WatchRange]](w.bench, w.operator, "GET", "/watch-ranges", nil).Items {
		if x.ContactsWeek == nil || *x.ContactsWeek == 0 {
			t.Errorf("%s has records in the past week: %v", x.Prefix, x.ContactsWeek)
		}
	}
}

// TestContactsKnowWhatTheRouterOutsideMissed: a scan that the firewall stops is seen outside only. While that router is silent, no contact is
// no proof, and with no router there at all the page says so.
func TestContactsKnowWhatTheRouterOutsideMissed(t *testing.T) {
	w, _ := guarded(t)
	w.carry(flow{"198.18.1.10", "198.51.100.77", "S01 hosts", 443, 200})
	w.sql("ALTER TABLE coverage_1m UPDATE share = 1 WHERE 1")
	w.sql("ALTER TABLE router_1m UPDATE lost_records = 0 WHERE 1")
	if got, all := w.verdicts(hour1); len(got) != 0 || all.Info.Coverage.Status != "complete" {
		t.Errorf("all is well: %+v", all)
	}
	w.sql("ALTER TABLE router_1m UPDATE reporting = false WHERE router = %d", w.router["EDG"])
	_, all := w.verdicts(hour1)
	if c := all.Info.Coverage; c.Status != "incomplete" || len(c.Silent) != 1 || c.Silent[0].Router.Name != "EDG-r01" {
		t.Errorf("the router outside is silent: %+v", c)
	}
	for _, x := range made[listOf[apitypes.Interface]](w.bench, w.admin, "GET", "/interfaces?limit=100", nil).Items {
		if x.Router.Name == "EDG-r01" {
			made[apitypes.Interface](w.bench, w.admin, "PUT", "/interfaces/"+text(x.Id)+"?revision="+text(x.Revision), apitypes.InterfaceInput{Role: "router"})
		}
	}
	if _, all = w.verdicts(hour1); !strings.Contains(strings.Join(all.Info.Coverage.Notes, " "), "no router outside the firewall") {
		t.Errorf("no router outside: %+v", all.Info.Coverage)
	}
}
