package discover

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/snmp/snmptest"
)

var v3user = snmptest.User{Name: "flo", Auth: "SHA-256", AuthSecret: "made-up-auth", Priv: "AES", PrivSecret: "made-up-priv"}

func v3input() apitypes.SnmpCredentialInput {
	return apitypes.SnmpCredentialInput{Name: "default", Version: "v3", UserName: "flo", Level: "authPriv", AuthProtocol: "SHA-256", AuthSecret: "made-up-auth", PrivProtocol: "AES", PrivSecret: "made-up-priv", Default: true}
}

func TestARouterThatRenumbers(t *testing.T) {
	for name, x := range map[string]struct {
		agent snmptest.Options
		input apitypes.SnmpCredentialInput
	}{
		"v2c over IPv4": {snmptest.Options{Community: community}, apitypes.SnmpCredentialInput{Name: "default", Version: "v2c", Community: community, Default: true}},
		"v3 over IPv6":  {snmptest.Options{Address: "::1", User: v3user}, v3input()},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t)
			a := snmptest.Start(t, x.agent, snmptest.Interface{Index: 1, Name: "Gi0/1", Alias: "LAN users", Mbps: 1000}, snmptest.Interface{Index: 2, Name: "Te0/0/0", Alias: "To the WAN", Mbps: 10000})
			id := b.router("s01-wan-r01", "snmp", a)
			b.credential(x.input)
			r := b.ask(id)
			if r.Asked != 1 || r.Answered != 1 || r.Found != 2 || r.Added != 2 || len(r.Failed) != 0 {
				t.Fatalf("got %+v", r)
			}
			has(t, r.Summary, "2 interfaces found on s01-wan-r01: 2 new, 0 changed.")
			first := b.interfaces(id)
			lan, wan := first["Gi0/1"], first["Te0/0/0"]
			if lan.Index == nil || *lan.Index != 1 || lan.SuggestedRole != "hosts" || wan.SuggestedRole != "wan" || lan.Source != "snmp" || *wan.Speed != 1e10 || lan.Description != "LAN users" {
				t.Errorf("got %+v and %+v", lan, wan)
			}
			if shown := b.find(id); shown.DiscoveredAt.IsZero() || shown.DiscoverError != "" {
				t.Errorf("the page of the router says %+v", shown)
			}
			_, _, err := b.store.Interfaces.Update(b.ctx, root, lan.Id, lan.Revision, apitypes.InterfaceInput{Role: "hosts"}, false)
			must(t, err)

			// It restarts 20 minutes ago, and flo asked it an hour ago.
			b.exec("UPDATE router_asked SET at = now() - interval '1 hour'")
			b.exec("UPDATE router SET discovered_at = now() - interval '1 hour'")
			boot := time.Now().Add(-20 * time.Minute)
			a.Restart(20*time.Minute, snmptest.Interface{Index: 2, Name: "Gi0/1", Alias: "LAN users", Mbps: 1000}, snmptest.Interface{Index: 3, Name: "Te0/0/0", Alias: "To the WAN", Mbps: 10000}, snmptest.Interface{Index: 1, Name: "Lo0"})
			if r = b.ask(id); r.Added != 1 || r.Changed != 2 {
				t.Fatalf("got %+v, want 1 new and 2 changed", r)
			}
			second := b.interfaces(id)
			if got := second["Gi0/1"]; got.Id != lan.Id || got.Role != "hosts" || *got.Index != 2 || len(got.Indexes) != 2 {
				t.Fatalf("got %+v", got)
			}
			now, before := second["Gi0/1"].Indexes[0], second["Gi0/1"].Indexes[1]
			if before.Index != 1 || !near(before.To, boot) || !near(now.From, boot) {
				t.Errorf("the numbers are %+v and %+v, want them to change at %v", now, before, boot)
			}
			var in settings.RoleRebuild
			must(t, json.Unmarshal(one[[]byte](b, "SELECT input FROM job WHERE kind = 'rebuild' AND run_at > now()"), &in))
			if in.Kind != "role" || !near(in.From, boot) || !in.To.After(time.Now()) || !slices.Contains(in.Interfaces, lan.Id) || !slices.Contains(in.Interfaces, second["Lo0"].Id) || len(in.Interfaces) != 3 {
				t.Errorf("the rebuild is %+v", in)
			}
			if r = b.ask(id); r.Added+r.Changed != 0 || one[int](b, "SELECT count(*) FROM job WHERE kind = 'rebuild'") != 1 {
				t.Errorf("nothing is new, and flo says %+v", r)
			}
		})
	}
}

func near(a, b time.Time) bool { return a.Sub(b).Abs() < 30*time.Second }

// A number that changes without a restart is dated from now: nobody knows better.
func TestANewNumberWithoutARestart(t *testing.T) {
	b := newBench(t)
	a := snmptest.Start(t, snmptest.Options{Community: community}, snmptest.Interface{Index: 1, Name: "Gi0/1"}, snmptest.Interface{Index: 2, Name: "Gi0/2"})
	id := b.router("s01-wan-r01", "snmp", a)
	b.v2c()
	b.ask(id)
	a.Set(snmptest.Interface{Index: 2, Name: "Gi0/1"}, snmptest.Interface{Index: 3, Name: "Gi0/2"})
	b.ask(id)
	if got := b.interfaces(id)["Gi0/1"].Indexes; len(got) != 2 || got[0].Index != 2 || !near(got[0].From, time.Now()) {
		t.Errorf("got %+v", got)
	}
	if n := one[int](b, "SELECT count(*) FROM job WHERE kind = 'rebuild' AND (input->>'from')::timestamptz < now() - interval '1 minute'"); n != 0 {
		t.Errorf("%d rebuilds of older flows, and none of them is wrong as far as flo knows", n)
	}
}

func TestManyRouters(t *testing.T) {
	b := newBench(t)
	b.v2c()
	var ids []int64
	const good = 57
	for n := range good + 3 {
		o := snmptest.Options{Community: community, Address: fmt.Sprintf("127.0.1.%d", n+1)}
		if n == good {
			o.Community = "another"
		}
		a := snmptest.Start(t, o, snmptest.Interface{Index: 1, Name: "Gi0/1"}, snmptest.Interface{Index: 2, Name: "Gi0/2"})
		source := "snmp"
		if n == good+1 {
			source = "vakr"
		}
		ids = append(ids, b.router(fmt.Sprintf("s01-r%02d", n), source, a))
	}
	// The last one has as many interfaces as flo keeps, and brings two more: the database refuses its answer.
	b.exec("INSERT INTO interface (router_id, name) SELECT $1, 'old' || n FROM generate_series(1, 4999) n", ids[good+2])
	versions := one[int](b, "SELECT count(*) FROM settings_version")
	r := b.ask(ids...)
	if r.Asked != good+2 || r.Answered != good || r.Added != 2*good || len(r.Failed) != 3 {
		t.Errorf("got %+v", r)
	}
	has(t, r.Summary, fmt.Sprintf("%d interfaces found on %d routers", 2*good, good))
	has(t, r.Summary, "2 routers gave no answer that flo can use. Not asked: 1 router.")
	for n, want := range map[int]string{good: "a router is silent when it is wrong", good + 1: "", good + 2: "would have 5001 interfaces"} {
		has(t, b.find(ids[n]).DiscoverError, want)
	}
	// One change for all, or one for each of the batch with the bad answer.
	if n := one[int](b, "SELECT count(*) FROM settings_version") - versions; n > batchRouters+1 {
		t.Errorf("%d new versions", n)
	}
	for _, secret := range []string{community, "another"} {
		if text := b.log.String() + fmt.Sprint(r); strings.Contains(text, secret) {
			t.Errorf("a secret shows: %s", text)
		}
	}
}

func TestARouterThatIsGone(t *testing.T) {
	b := newBench(t)
	b.v2c()
	id := b.router("s01-wan-r01", "snmp", snmptest.Start(t, snmptest.Options{Community: community}, snmptest.Interface{Index: 1, Name: "Gi0/1"}))
	b.exec("UPDATE router SET state = 'retired' WHERE id = $1", id)
	input, err := json.Marshal(apitypes.Discover{Routers: []int64{id, id + 1}})
	must(t, err)
	out, err := b.discover(b.ctx, input, func(float64) {})
	must(t, err)
	if r := out.(*Result); r.Asked != 0 || r.Summary != "Not asked, because disabled or deleted: 2 routers." {
		t.Errorf("got %+v", r)
	}
}

// Whoever changes a router while flo asks it wins.
func TestTheSourceChangesMeanwhile(t *testing.T) {
	b := newBench(t)
	a := snmptest.Start(t, snmptest.Options{Community: community}, snmptest.Interface{Index: 1, Name: "Gi0/1"})
	id := b.router("s01-wan-r01", "snmp", a)
	b.v2c()
	list, err := b.targets(b.ctx, "r.id = $1", id)
	must(t, err)
	got := b.Service.ask(b.ctx, list[0])
	b.exec("UPDATE router SET interfaces_from = 'csv' WHERE id = $1", id)
	r := &Result{}
	must(t, b.save(b.ctx, []answer{got}, r))
	if len(b.interfaces(id)) != 0 || r.Answered != 0 {
		t.Errorf("flo stored an answer that nobody wants: %+v", r)
	}
}

func TestBadInput(t *testing.T) {
	s := New(Options{})
	for _, in := range []string{"", "{}", `{"routers":[]}`, `{"routers":[` + strings.Repeat("1,", 1000) + `1]}`} {
		if _, err := s.discover(t.Context(), []byte(in), func(float64) {}); err == nil {
			t.Errorf("no error for %.40q", in)
		}
	}
}
