package discover

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/counting"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/snmp"
	"github.com/robert-patrick-texas/flo/internal/snmp/snmptest"
)

func address(list ...string) (out []netip.Addr) {
	for _, a := range list {
		out = append(out, netip.MustParseAddr(a))
	}
	return out
}

func (b *bench) role(router int64, name, role string) {
	b.t.Helper()
	i := b.interfaces(router)[name]
	_, _, err := b.store.Interfaces.Update(b.ctx, root, i.Id, i.Revision, apitypes.InterfaceInput{Role: apitypes.InterfaceRole(role)}, false)
	must(b.t, err)
}

// hourAgo makes the last question an hour old, so that a restart is after it.
func (b *bench) hourAgo() {
	b.t.Helper()
	b.exec("UPDATE router_asked SET at = now() - interval '1 hour'")
	b.exec("UPDATE router SET discovered_at = now() - interval '1 hour' WHERE discovered_at IS NOT NULL")
}

// rebuilds gives the moments from which rebuilds count again.
func (b *bench) rebuilds() []time.Time {
	b.t.Helper()
	return one[[]time.Time](b, "SELECT coalesce(array_agg((input->>'from')::timestamptz ORDER BY id), '{}') FROM job WHERE kind = 'rebuild'")
}

// first is a router with one interface, which has the role hosts.
func first(t *testing.T, i snmptest.Interface) (*bench, *snmptest.Agent, int64) {
	b := newBench(t)
	a := snmptest.Start(t, snmptest.Options{Community: community}, i)
	id := b.router("s01-wan-r01", "snmp", a)
	b.v2c()
	b.ask(id)
	b.role(id, i.Name, "hosts")
	return b, a, id
}

// The flows since the restart came with a number that nobody had, so they have no role yet.
func TestARestartWithAFreshNumber(t *testing.T) {
	b, a, id := first(t, snmptest.Interface{Index: 1, Name: "Gi0/1"})
	b.hourAgo()
	a.Restart(20*time.Minute, snmptest.Interface{Index: 9, Name: "Gi0/1"})
	b.ask(id)
	if got := b.rebuilds(); len(got) != 1 || !near(got[0], time.Now().Add(-20*time.Minute)) {
		t.Errorf("the rebuilds begin at %v, want one from the restart on", got)
	}
}

// The address of an interface that is gone is that of another device now, and the other router of the site counts what goes there.
func TestAnInterfaceThatIsGone(t *testing.T) {
	lo := snmptest.Interface{Index: 1, Name: "Lo0", Addresses: address("192.0.2.200")}
	b, one, r1 := first(t, snmptest.Interface{Index: 5, Name: "Gi0/5", Addresses: address("192.0.2.1")})
	two := snmptest.Start(t, snmptest.Options{Community: community, Address: "127.0.0.2"}, snmptest.Interface{Index: 1, Name: "Gi0/1", Addresses: address("192.0.2.2")})
	r2 := b.router("s01-wan-r02", "snmp", two)
	b.ask(r2)
	b.role(r2, "Gi0/1", "hosts")
	mark := func() model.Mark {
		now := time.Now().UnixMilli()
		r := &model.Record{Router: uint32(r2), InIf: 1, OutIf: 1, NextHop: netip.MustParseAddr("192.0.2.1"), Exported: now, Received: now}
		return counting.New(b.store.Current()).Mark(r, nil, model.RoleHosts, model.Facts{Scope: model.ScopePrivate}, model.Facts{})
	}
	if got := mark(); got != model.Kept {
		t.Fatalf("while the first router has the address, the mark is %v", got)
	}
	b.hourAgo()
	one.Restart(20*time.Minute, lo)
	r := b.ask(r1, r2)
	has(t, r.Summary, "No longer there: 1 interface.")
	gone := b.interfaces(r1)["Gi0/5"]
	if gone.Index != nil || len(gone.Addresses) != 0 || gone.Role != "hosts" || r.Gone != 1 || !near(gone.Indexes[0].To, time.Now().Add(-20*time.Minute)) {
		t.Errorf("got %+v and %+v", gone, r)
	}
	if got := mark(); got != model.Counted {
		t.Errorf("no router counts the record: its mark is %v", got)
	}
	if n := b.ask(r1, r2); n.Gone+n.Changed+n.Added != 0 {
		t.Errorf("nothing is new, and flo says %+v", n)
	}
}

// A slow card comes up after flo asked. Its interface had its number since the restart, and no flow of it is lost.
func TestACardThatComesUpLate(t *testing.T) {
	card := snmptest.Interface{Index: 5, Name: "Gi0/5", Addresses: address("192.0.2.1")}
	b, a, id := first(t, card)
	b.hourAgo()
	boot := time.Now().Add(-20 * time.Minute)
	a.Restart(20*time.Minute, snmptest.Interface{Index: 1, Name: "Lo0"})
	b.ask(id)
	a.Set(snmptest.Interface{Index: 1, Name: "Lo0"}, card)
	b.ask(id)
	got := b.interfaces(id)["Gi0/5"]
	if got.Index == nil || got.Role != "hosts" || len(got.Addresses) != 1 || !near(got.Indexes[0].From, boot) || !got.Indexes[0].From.Equal(got.Indexes[1].To) {
		t.Errorf("got %+v", got)
	}
	if from := b.rebuilds(); len(from) != 2 || !near(from[1], boot) {
		t.Errorf("the rebuilds begin at %v, want the last one at %v", from, boot)
	}

	// With another interface in between, the number is its own only from now on.
	a.Set(snmptest.Interface{Index: 5, Name: "Gi0/9"})
	b.ask(id)
	b.exec("UPDATE interface_index SET valid = tstzrange(lower(valid), now() - interval '10 minutes') WHERE index = 5 AND lower(valid) < now() - interval '15 minutes' AND upper(valid) > now() - interval '5 minutes'")
	b.exec("UPDATE interface_index SET valid = tstzrange(now() - interval '10 minutes', NULL) WHERE index = 5 AND upper_inf(valid)")
	a.Set(card)
	b.ask(id)
	if got = b.interfaces(id)["Gi0/5"]; got.Index == nil || !near(got.Indexes[0].From, time.Now()) {
		t.Errorf("got %+v", got)
	}
}

// Two interfaces share a name. flo tells it, and the number of an interface that is gone does not keep its role.
func TestInterfacesThatAreLeftOut(t *testing.T) {
	b, a, id := first(t, snmptest.Interface{Index: 5, Name: "Gi0/5"})
	a.Set(snmptest.Interface{Index: 5, Name: "x"}, snmptest.Interface{Index: 6, Name: "x"}, snmptest.Interface{Index: 7, Name: "Gi0/7"})
	r := b.ask(id)
	has(t, r.Summary, "Left out: 2 interfaces")
	has(t, b.find(id).DiscoverError, "flo leaves out 2 interfaces of this router")
	if got := b.interfaces(id)["Gi0/5"]; got.Index != nil || b.find(id).DiscoveredAt.IsZero() {
		t.Errorf("the number 5 is that of x, and flo has %+v", got)
	}
	if due := b.due(time.Now().Add(20 * time.Minute)); due != nil {
		t.Errorf("the answer was good, and due is %v", due)
	}

	// One that flo knows already keeps its number: it still has its name.
	b.role(id, "Gi0/7", "wan")
	a.Set(snmptest.Interface{Index: 7, Name: "Gi0/7"}, snmptest.Interface{Index: 8, Name: "Gi0/7"})
	b.ask(id)
	if got := b.interfaces(id)["Gi0/7"]; got.Index == nil || *got.Index != 7 || got.Role != "wan" {
		t.Errorf("got %+v", got)
	}
	a.Set(snmptest.Interface{Index: 7, Name: "Gi0/7"})
	b.ask(id)
	if text := b.find(id).DiscoverError; text != "" {
		t.Errorf("every interface has a name of its own, and the page says %q", text)
	}
}

func TestWhatTheRouterHasNoMore(t *testing.T) {
	b, a, id := first(t, snmptest.Interface{Index: 1, Name: "Gi0/1", Alias: "To the WAN", Addresses: address("192.0.2.1")})
	a.Set(snmptest.Interface{Index: 1, Name: "Gi0/1", NoAlias: true, Addresses: address("192.0.2.1")})
	b.ask(id)
	if got := b.interfaces(id)["Gi0/1"]; got.Description != "To the WAN" {
		t.Errorf("the router does not have the column, and flo takes the description away: %+v", got)
	}
	a.Set(snmptest.Interface{Index: 1, Name: "Gi0/1"})
	r := b.ask(id)
	if got := b.interfaces(id)["Gi0/1"]; got.Description != "" || len(got.Addresses) != 0 || got.Role != "hosts" || r.Changed != 1 {
		t.Errorf("got %+v and %+v", got, r)
	}
}

// Without a word about addresses from the router, those that a person gave stay.
func TestAddressesThatTheRouterDoesNotShow(t *testing.T) {
	b, _, id := first(t, snmptest.Interface{Index: 1, Name: "Gi0/1"})
	b.exec("UPDATE interface SET addresses = '{192.0.2.1}'")
	b.ask(id)
	if got := b.interfaces(id)["Gi0/1"]; len(got.Addresses) != 1 {
		t.Errorf("got %+v", got)
	}
}

// The CSV had the long names, and the router uses the short ones.
func TestFromACSVToSNMP(t *testing.T) {
	b, a, id := first(t, snmptest.Interface{Index: 7, Name: "TenGigabitEthernet0/0/0"})
	a.Set(snmptest.Interface{Index: 7, Name: "Te0/0/0", Descr: "TenGigabitEthernet0/0/0"}, snmptest.Interface{Index: 8, Name: "Te0/0/1", Descr: "TenGigabitEthernet0/0/1"})
	r := b.ask(id)
	if got := b.interfaces(id); len(got) != 2 || got["Te0/0/0"].Role != "hosts" || *got["Te0/0/0"].Index != 7 || r.Added != 1 || r.Changed != 1 || r.Gone != 0 {
		t.Errorf("got %+v and %+v", got, r)
	}
}

func TestAnOlderAnswerThatComesLate(t *testing.T) {
	b, a, id := first(t, snmptest.Interface{Index: 1, Name: "Gi0/1"})
	list, err := b.targets(b.ctx, "r.id = $1", id)
	must(t, err)
	old := b.Service.ask(b.ctx, list[0])
	a.Set(snmptest.Interface{Index: 2, Name: "Gi0/1"})
	b.ask(id)
	r := &Result{}
	must(t, b.save(b.ctx, []answer{old}, r))
	if got := b.interfaces(id)["Gi0/1"]; *got.Index != 2 || r.Answered != 0 {
		t.Errorf("the older answer won: %+v", got)
	}
}

// Whoever only reads sees the page of a router, and nothing of its credential.
// A question from a time when the clock was ahead is not the newest one: the router is asked again, and its answer counts.
func TestAfterAClockThatWasAhead(t *testing.T) {
	b := newBench(t)
	b.v2c()
	id := b.router("s01-wan-r01", "snmp", snmptest.Start(t, snmptest.Options{Community: community}, snmptest.Interface{Index: 1, Name: "Gi0/1"}))
	b.exec("INSERT INTO router_asked (router_id, at, failures) VALUES ($1, now() + interval '30 days', 0)", id)
	b.learned(id, time.Now().Add(30*24*time.Hour))
	if due := b.due(time.Now()); !slices.Equal(due, []int64{id}) {
		t.Fatalf("due is %v", due)
	}
	b.ask(id)
	if len(b.interfaces(id)) != 1 {
		t.Error("the answer was thrown away")
	}
	if due := b.due(time.Now().Add(16 * time.Minute)); due != nil {
		t.Errorf("after a good answer, due is %v", due)
	}
}

func TestAReaderSeesNoCredential(t *testing.T) {
	b := newBench(t)
	broken := b.router("s01-wan-r01", "snmp", snmptest.Start(t, snmptest.Options{Community: community, Spoil: true}, snmptest.Interface{Index: 1, Name: "Gi0/1"}))
	user := b.router("s01-wan-r02", "snmp", snmptest.Start(t, snmptest.Options{Address: "127.0.0.2", User: snmptest.User{Name: "another"}}))
	b.v2c()
	v3 := b.credential(apitypes.SnmpCredentialInput{Name: "v3", Version: "v3", UserName: "typo-user", Level: "noAuthNoPriv"})
	b.exec("UPDATE router SET snmp_credential_id = $1 WHERE id = $2", v3.Id, user)
	r := b.ask(broken, user)
	reader := audit.Actor{Viewer: model.Viewer{Key: "reader", Name: "reader", Role: model.ReadOnly}}
	for id, want := range map[int64]string{broken: "an answer that flo cannot read", user: "does not know the SNMP user of its credential"} {
		got, err := b.store.Routers.Get(b.ctx, reader, id)
		must(t, err)
		has(t, got.DiscoverError, want)
		for _, secret := range []string{community, fmt.Sprintf("%x", community), "typo-user"} {
			if strings.Contains(got.DiscoverError+fmt.Sprint(r)+b.log.String(), secret) {
				t.Errorf("a reader sees %q in %q", secret, got.DiscoverError)
			}
		}
	}
}

func TestTheSummaryTellsWhoWasNotAsked(t *testing.T) {
	b, _, id := first(t, snmptest.Interface{Index: 1, Name: "Gi0/1"})
	vakr := b.router("s01-wan-r02", "vakr", snmptest.Start(t, snmptest.Options{Address: "127.0.0.2"}))
	csv := b.router("s01-wan-r03", "csv", snmptest.Start(t, snmptest.Options{Address: "127.0.0.3"}))
	r := b.ask(id, vakr, csv)
	if want := "1 interface found on 1 router: 0 new, 0 changed. Not asked: 2 routers. The list of failures says why."; r.Summary != want || r.NotAsked != 2 || len(r.Failed) != 2 {
		t.Errorf("got %+v, want %q", r, want)
	}
}

func TestSince(t *testing.T) {
	now := time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC)
	ago := func(minutes int) time.Time { return now.Add(-time.Duration(minutes) * time.Minute) }
	for name, x := range map[string]struct {
		t    target
		want bool // the restart 30 minutes ago is when the numbers began
	}{
		"asked before the restart":                   {target{Created: ago(900), Good: ago(60), Asked: ago(61)}, true},
		"asked after it":                             {target{Created: ago(900), Good: ago(10), Asked: ago(11)}, false},
		"it restarted while the answer was stored":   {target{Created: ago(900), Good: ago(29), Asked: ago(31)}, true},
		"the last question failed after the restart": {target{Created: ago(900), Good: ago(60), Asked: ago(10), Failures: 1}, true},
		"never asked, and known for long":            {target{Created: ago(900)}, true},
		"never asked, and new":                       {target{Created: ago(20)}, false},
	} {
		a := answer{target: x.t, said: &snmp.Answer{At: now, Up: 30 * time.Minute}}
		if got := a.since(); got.IsZero() == x.want || x.want && !got.Equal(ago(30)) {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

func TestLimitsOfAJob(t *testing.T) {
	r := &Result{Failed: make([]Failed, maxFailed+20)}
	if r.sum(nil, 0); len(r.Failed) != maxFailed || !strings.HasPrefix(r.Summary, "120 routers gave no answer") {
		t.Errorf("%d failures are kept, and the summary is %q", len(r.Failed), r.Summary)
	}
	with := func(n int) answer { return answer{said: &snmp.Answer{Interfaces: make([]snmp.Interface, n)}} }
	for name, x := range map[string]struct {
		batch []answer
		want  bool
	}{
		"few":             {[]answer{with(batchInterfaces - 1), {}}, false},
		"many interfaces": {[]answer{with(batchInterfaces - 1), with(1)}, true},
		"almost":          {slices.Repeat([]answer{{}}, batchRouters-1), false},
		"many routers":    {slices.Repeat([]answer{{}}, batchRouters), true},
	} {
		if got := enough(x.batch); got != x.want {
			t.Errorf("%s: enough is %v", name, got)
		}
	}
}
