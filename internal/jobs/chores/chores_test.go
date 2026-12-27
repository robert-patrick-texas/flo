package chores

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/chstore"
	"github.com/robert-patrick-texas/flo/internal/imports"
	"github.com/robert-patrick-texas/flo/internal/jobs"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

var must = testdb.Must

var ten = time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)

type bench struct {
	*Chores
	t      *testing.T
	db     *pgxpool.Pool
	flows  *chpool.Pool
	store  *settings.Store
	keep   *chstore.Store
	clock  *model.TestClock
	batch  uint64
	router int64
}

func newBench(t *testing.T) *bench {
	t.Helper()
	b := &bench{t: t, db: testdb.Postgres(t), flows: testdb.ClickHouse(t), clock: new(model.TestClock)}
	b.clock.Set(ten)
	folder := t.TempDir()
	b.store = settings.New(b.db, settings.Options{Directory: folder})
	b.Chores = New(Options{DB: b.db, Flows: func(context.Context) (*chpool.Pool, error) { return b.flows, nil }, Store: b.store, Clock: b.clock, ByName: func() bool { return true },
		Imports: imports.New(imports.Options{DB: b.db, Store: b.store, Folder: folder, Stop: func() int { return 5 }})})
	b.keep = chstore.New(chstore.Options{Options: chdb.Options{Address: os.Getenv("FLO_TEST_CLICKHOUSE"), Database: b.text("SELECT currentDatabase() AS n"), User: "default"}, Clock: b.clock, WithoutTables: true, Keep: func() chstore.Keep { return chstore.Keep{} }})
	t.Cleanup(b.keep.Close)
	site, _, err := b.store.Sites.Create(t.Context(), audit.System, apitypes.SiteInput{Code: "S01", Name: "Example", Kind: "field", Enabled: true}, false)
	must(t, err)
	r, _, err := b.store.Routers.Create(t.Context(), audit.System, apitypes.RouterInput{Name: "s01-wan-r01", Address: "192.0.2.1", SiteId: site.Id, InterfacesFrom: "router", Enabled: true}, false)
	must(t, err)
	b.router = r.Id
	return b
}

func (b *bench) text(sql string) (out string) {
	b.t.Helper()
	var n proto.ColStr
	must(b.t, b.flows.Do(b.t.Context(), ch.Query{Body: sql, Result: proto.Results{{Name: "n", Data: &n}}, OnResult: func(context.Context, proto.Block) error {
		for i := range n.Rows() {
			out += n.Row(i)
		}
		return nil
	}}))
	return out
}

func (b *bench) pg(sql string, args ...any) (out string) {
	b.t.Helper()
	must(b.t, b.db.QueryRow(b.t.Context(), "SELECT coalesce(("+sql+")::text, '')", args...).Scan(&out))
	return out
}

// flow stores one counted record, and what the collector measured with it.
func (b *bench) flow(at time.Time, src, dst string, scope model.Scope, in uint32, health ...model.Health) {
	b.t.Helper()
	b.batch++
	b.keepAll(health, b.record(at, src, dst, scope, in))
}

func (b *bench) keepAll(health []model.Health, flows ...model.Flow) {
	b.t.Helper()
	must(b.t, b.keep.Prepare(&spool.Batch{Number: b.batch, Collector: 1, Flows: flows, Health: health})(b.t.Context(), false))
}

func (b *bench) record(at time.Time, src, dst string, scope model.Scope, in uint32) model.Flow {
	return model.Flow{Record: model.Record{Router: uint32(b.router), Start: at.UnixMilli(), End: at.UnixMilli() + 1000, Exported: at.UnixMilli() + 1000, Received: at.UnixMilli() + 1000,
		Src: netip.MustParseAddr(src), Dst: netip.MustParseAddr(dst), Protocol: 6, SrcPort: 50000, DstPort: 443, Bytes: 1000, Packets: 2, InIf: in, OutIf: 9},
		SrcFacts: model.Facts{Range: 2, Site: 100, Scope: scope, Class: model.ClassInternal}, DstFacts: model.Facts{Range: 1, Site: 1, Scope: model.ScopeInternet, Class: model.ClassInternet},
		InRole: model.RoleHosts, Mark: model.Counted, Category: 1, Rule: 1, Initiator: 1, Settings: 1}
}

// hosts stores one record for each of n hosts of a /16.
func (b *bench) hosts(at time.Time, begin string, n int) {
	b.t.Helper()
	var list []model.Flow
	for i := range n {
		list = append(list, b.record(at, fmt.Sprintf("%s.%d.%d", begin, i/250, i%250+1), "203.0.113.9", model.ScopePrivate, 1))
	}
	b.batch++
	b.keepAll(nil, list...)
}

// Only enterprise hosts get a name: a question about any other address would tell its owner that somebody looks.
func TestNamesOfHosts(t *testing.T) {
	b := newBench(t)
	_, _, err := b.store.Entries.Create(t.Context(), audit.System, apitypes.RangeEntryInput{Prefix: "198.18.0.0/16", Site: "S01", Scope: "private"}, false)
	must(t, err)
	for _, src := range []string{"198.18.0.1", "198.18.0.2", "198.18.0.3", "198.18.0.4", "2001:db8::7"} {
		b.flow(ten.Add(-10*time.Minute), src, "203.0.113.9", model.ScopePrivate, 1)
	}
	b.flow(ten.Add(-10*time.Minute), "203.0.113.77", "198.18.0.1", model.ScopePrivate, 1) // it was ours when the flow came, and is not now
	b.flow(ten.Add(-3*time.Hour), "198.18.0.5", "203.0.113.9", model.ScopePrivate, 1)
	var mu sync.Mutex
	var asked []string
	b.o.lookup = func(_ context.Context, a netip.Addr) ([]string, error) {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, a.String())
		switch {
		case a.String() == "198.18.0.1":
			return []string{"WS-1.Example.com.", "b.example.com."}, nil
		case a.String() == "198.18.0.2":
			return nil, &net.DNSError{IsNotFound: true}
		case a.String() == "198.18.0.3":
			return []string{"<script>.example.com."}, nil
		}
		return nil, errors.New("timeout")
	}
	run := func() (any, error) {
		slices.Sort(asked)
		asked = nil
		return b.names(t.Context(), nil, func(float64) {})
	}
	_, err = run()
	must(t, err)
	if slices.Sort(asked); strings.Join(asked, " ") != "198.18.0.1 198.18.0.2 198.18.0.3 198.18.0.4" {
		t.Errorf("asked for %v", asked)
	}
	if got := b.pg("SELECT string_agg(host(address) || ' ' || coalesce(name, '-'), ', ' ORDER BY address) FROM host_name"); got != "198.18.0.1 b.example.com, 198.18.0.2 -, 198.18.0.3 -" {
		t.Error(got)
	}
	// Two hours later only those that nobody answered for.
	_, err = run()
	must(t, err)
	if len(asked) != 0 {
		t.Errorf("asked at once again for %v", asked)
	}
	b.clock.Add(failedKept)
	for _, src := range []string{"198.18.0.1", "198.18.0.2", "198.18.0.4"} {
		b.flow(b.clock.Now().Add(-time.Minute), src, "203.0.113.9", model.ScopePrivate, 1)
	}
	_, err = run()
	must(t, err)
	if strings.Join(asked, " ") != "198.18.0.4" {
		t.Errorf("asked again for %v", asked)
	}
}

// One run looks at so many hosts, and asks for fewer. The others wait for the next one.
func TestNamesOfTooManyHosts(t *testing.T) {
	b := newBench(t)
	_, _, err := b.store.Entries.Create(t.Context(), audit.System, apitypes.RangeEntryInput{Prefix: "2001:db8::/32", Site: "S01", Scope: "private"}, false)
	must(t, err)
	must(t, chdb.Exec(t.Context(), b.flows, fmt.Sprintf(`INSERT INTO host_5m (time, site, far_site, host, direction, collector, bytes, packets, flows, batch)
		SELECT toDateTime(%d), 101, 0, toIPv6(format('2001:db8::{}:{}', hex(intDiv(number, 65536)), hex(number %% 65536))), 1, 1, 100, 1, 1, 1 FROM numbers(%d)`, ten.Add(-10*time.Minute).Unix(), mostHosts+1)))
	hosts, err := b.active(t.Context())
	must(t, err)
	if len(hosts) != mostHosts {
		t.Errorf("one run looks at %d hosts", len(hosts))
	}
	var asked atomic.Int64
	b.o.lookup = func(context.Context, netip.Addr) ([]string, error) {
		asked.Add(1)
		return nil, &net.DNSError{IsNotFound: true}
	}
	got, err := b.names(t.Context(), nil, func(float64) {})
	must(t, err)
	if want := fmt.Sprintf("%d more wait for the next run", mostHosts-mostNames); asked.Load() != mostNames || !strings.Contains(fmt.Sprint(got), want) {
		t.Errorf("flo asks for %d hosts, and says %v", asked.Load(), got)
	}
}

// When no name server answers at all, flo asks no more than it must to know that.
func TestSilentNameServers(t *testing.T) {
	b := newBench(t)
	_, _, err := b.store.Entries.Create(t.Context(), audit.System, apitypes.RangeEntryInput{Prefix: "198.18.0.0/16", Site: "S01", Scope: "private"}, false)
	must(t, err)
	b.hosts(ten.Add(-time.Minute), "198.18", giveUp+askAtOnce)
	asked := atomic.Int32{}
	b.o.lookup = func(context.Context, netip.Addr) ([]string, error) { asked.Add(1); return nil, errors.New("no server") }
	if _, err := b.names(t.Context(), nil, func(float64) {}); err == nil || asked.Load() != giveUp || !strings.Contains(err.Error(), "no answer for 400 hosts") {
		t.Errorf("no server answers, and %d questions were asked: %v", asked.Load(), err)
	}
}

// A zone whose servers are broken holds nobody else up, and the next run asks others first.
func TestABrokenZone(t *testing.T) {
	b := newBench(t)
	_, _, err := b.store.Entries.Create(t.Context(), audit.System, apitypes.RangeEntryInput{Prefix: "198.18.0.0/15", Site: "S01", Scope: "private"}, false)
	must(t, err)
	for range 2 { // the busiest hosts are in the broken zone
		b.hosts(ten.Add(-10*time.Minute), "198.18", 60)
	}
	b.hosts(ten.Add(-10*time.Minute), "198.19", 30)
	fault := error(&net.DNSError{Err: cannotTell, IsTemporary: true})
	asked := atomic.Int32{}
	b.o.lookup = func(_ context.Context, a netip.Addr) ([]string, error) {
		if asked.Add(1); strings.HasPrefix(a.String(), "198.18.") {
			return nil, fault
		}
		return []string{"h.example.com."}, nil
	}
	out, err := b.names(t.Context(), nil, func(float64) {})
	must(t, err)
	if got := b.pg("SELECT count(*) FROM host_name WHERE name = 'h.example.com'"); got != "30" || !strings.Contains(fmt.Sprint(out), "For 60 the name servers failed") {
		t.Errorf("%s of 30 hosts have a name: %v", got, out)
	}
	for _, x := range []struct {
		wait time.Duration
		want int32
	}{{10 * time.Minute, 0}, {failedKept - 10*time.Minute, 60}} {
		b.clock.Add(x.wait)
		b.hosts(b.clock.Now().Add(-time.Minute), "198.18", 60)
		asked.Store(0)
		_, err = b.names(t.Context(), nil, func(float64) {})
		must(t, err)
		if asked.Load() != x.want {
			t.Errorf("%s later flo asked for %d hosts, want %d", x.wait, asked.Load(), x.want)
		}
	}
	// A server that is silent for the busiest hosts gives the others their turn in the next run.
	fault = &net.DNSError{Err: "i/o timeout", IsTimeout: true, IsTemporary: true}
	b.clock.Add(48 * time.Hour)
	for range 2 {
		b.hosts(b.clock.Now().Add(-time.Minute), "198.18", giveUp)
	}
	b.hosts(b.clock.Now().Add(-time.Minute), "198.19", 50)
	if _, err = b.names(t.Context(), nil, func(float64) {}); err == nil {
		t.Error("nobody answers, and nobody learns of it")
	}
	b.clock.Add(10 * time.Minute)
	_, err = b.names(t.Context(), nil, func(float64) {})
	must(t, err)
	if got := b.pg("SELECT count(*) FROM host_name WHERE name = 'h.example.com'"); got != "50" {
		t.Errorf("%s of 50 hosts have a name", got)
	}
}

func TestEarlierContact(t *testing.T) {
	b := newBench(t)
	add := func(prefix string) int64 {
		w, _, err := b.store.Watched.Create(t.Context(), audit.System, apitypes.WatchRangeInput{Prefix: prefix, Class: "threat", Owner: "x", Reason: "x", Enabled: true}, false)
		must(t, err)
		return w.Id
	}
	b.flow(ten.Add(-50*time.Hour), "198.18.0.1", "203.0.113.9", model.ScopePrivate, 1)
	b.flow(ten.Add(-2*time.Hour), "203.0.113.9", "198.18.0.1", model.ScopePrivate, 1)
	b.flow(ten.Add(-time.Hour), "198.18.0.2", "203.0.113.8", model.ScopePrivate, 1)
	b.flow(ten.Add(-time.Hour), "198.18.0.2", "203.0.113.200", model.ScopePrivate, 1)
	id := add("203.0.113.8/31")
	search := func(id int64, prefix string) string {
		raw, _ := json.Marshal(map[string]any{"watch_range": id, "prefix": prefix})
		out, err := b.backward(t.Context(), raw, func(float64) {})
		must(t, err)
		text, err := json.Marshal(out)
		must(t, err)
		return string(text)
	}
	newYork, err := time.LoadLocation("America/New_York")
	must(t, err)
	b.o.Zone = func() *time.Location { return newYork }
	got := search(id, "203.0.113.8/31")
	if !strings.Contains(got, `"summary":"Records that show contact with 203.0.113.8/31: 3, of 2 hosts, from 2026-12-24 03:00 EST to 2026-12-26 04:00 EST. The records go back to 2026-12-24."`) ||
		!strings.Contains(got, `{"host":"198.18.0.1","records":2,"first":"2026-12-24T08:00:00Z","last":"2026-12-26T08:00:00Z"}`) {
		t.Error(got)
	}
	if got := search(add("2001:db8:bad::/48"), "2001:db8:bad::/48"); !strings.Contains(got, "No stored flow has contact") || !strings.Contains(got, "go back to 2026-12-24") {
		t.Error(got)
	}
	// A day can have more hosts than flo looks at by name. Their records count all the same.
	must(t, chdb.Exec(t.Context(), b.flows, fmt.Sprintf(`INSERT INTO flow (time, start, end, received, exported, router, src_addr, dst_addr, ip_version, protocol, in_if, out_if, in_role, mark, bytes, packets, batch, collector, settings)
		SELECT toDateTime(%[1]d), toDateTime64(%[1]d, 3), toDateTime64(%[1]d, 3), toDateTime64(%[1]d, 3), toDateTime64(%[1]d, 3), 1, toIPv6(IPv4NumToString(toUInt32(3323068416 + number))), toIPv6('203.0.113.60'), 4, 6, 1, 2, 1, 1, 1, 1, 9, 1, 1 FROM numbers(%[2]d)`, ten.Add(-time.Hour).Unix(), mostADay+1000)))
	if got := search(add("203.0.113.60/32"), "203.0.113.60/32"); !strings.Contains(got, `"summary":"Records that show contact with 203.0.113.60/32: 101,000, of at least 100,000 hosts, from`) || !strings.Contains(got, `"at_least":true`) {
		t.Errorf("%.400s", got)
	}
	flows := b.o.Flows
	b.o.Flows = func(context.Context) (*chpool.Pool, error) { return nil, errors.New("connection refused") }
	raw, _ := json.Marshal(map[string]any{"watch_range": id, "prefix": "203.0.113.8/31"})
	if _, err := b.backward(t.Context(), raw, func(float64) {}); err == nil || err != jobs.IfAway(err) || reflect.TypeOf(err) != reflect.TypeOf(jobs.Away(err, 0)) {
		t.Errorf("the search does not wait for the flow database: %v", err)
	}
	b.o.Flows = flows
	if got := search(id, "203.0.113.0/31"); !strings.Contains(got, "this search ended") {
		t.Errorf("the range has another prefix by now: %s", got)
	}
}

// What flows name gets a row at once, the router's own table gives it its name, and a restart with other numbers takes the role along.
func TestInterfacesThatFlowsName(t *testing.T) {
	b := newBench(t)
	step := func() {
		t.Helper()
		must(t, b.store.Refresh(t.Context()))
		must(t, b.Interfaces(t.Context()))
	}
	names := func() string {
		return b.pg("SELECT string_agg(concat_ws(' ', i.name, p.index, i.description, i.role), ', ' ORDER BY i.name) FROM interface i LEFT JOIN interface_index p ON p.interface_id = i.id AND upper_inf(p.valid) WHERE i.deleted_at IS NULL")
	}
	b.flow(ten.Add(-time.Minute), "198.18.0.1", "203.0.113.9", model.ScopePrivate, 3)
	step()
	if got := names(); got != "ifIndex3 3  not-set, ifIndex9 9  not-set" {
		t.Fatal(got)
	}
	must(t, second(b.store.SetRoles(t.Context(), audit.System, apitypes.RoleChange{Interfaces: []int64{mustID(b, "ifIndex3")}, Role: "hosts"}, false)))
	said := func(at time.Time, list ...model.RouterInterface) model.Health {
		for i := range list {
			list[i].Router, list[i].Time = uint32(b.router), at.Unix()
		}
		return model.Health{Interfaces: list}
	}
	b.flow(ten, "198.18.0.1", "203.0.113.9", model.ScopePrivate, 3, said(ten, model.RouterInterface{Index: 3, Name: "Te0/0/1", Description: "Users"}, model.RouterInterface{Index: 9, Name: "Te0/0/0"}))
	step()
	if got := names(); got != "Te0/0/0 9  not-set, Te0/0/1 3 Users hosts" {
		t.Fatal(got)
	}
	version := b.pg("SELECT max(version) FROM settings_version")
	step()
	if b.pg("SELECT max(version) FROM settings_version") != version {
		t.Error("the same table again makes a new version")
	}
	must(t, second(b.db.Exec(t.Context(), "UPDATE interface_index SET valid = tstzrange(now() - interval '2 days', NULL)"))) // flo has known them for longer
	restart := time.Now().Add(-20 * time.Minute).UTC().Truncate(time.Second)
	h := said(restart.Add(5*time.Minute), model.RouterInterface{Index: 43, Name: "Te0/0/1", Description: "Users"}, model.RouterInterface{Index: 49, Name: "Te0/0/0"})
	h.Events = []model.RouterEvent{{Time: restart.Unix(), Router: uint32(b.router), Kind: model.EventRestart}}
	b.flow(ten, "198.18.0.1", "203.0.113.9", model.ScopePrivate, 43, h)
	step()
	if got := names(); got != "Te0/0/0 49  not-set, Te0/0/1 43 Users hosts" {
		t.Fatal(got)
	}
	if got := b.pg("SELECT to_char((input->>'from')::timestamptz AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS') FROM job WHERE kind = 'rebuild' ORDER BY id DESC LIMIT 1"); got != restart.Format(time.DateTime) {
		t.Errorf("the flows since the restart at %s are counted again from %q on", restart.Format(time.DateTime), got)
	}
}

// A module is taken out and put back: its interface gets another index, and then the first one again.
func TestAnIndexThatComesBack(t *testing.T) {
	b := newBench(t)
	must(t, second(b.db.Exec(t.Context(), "UPDATE router SET created_at = now() - interval '2 days'")))
	now := time.Now().UTC().Truncate(time.Second)
	b.clock.Set(now)
	say := func(ago time.Duration, index uint32) {
		t.Helper()
		at := now.Add(-ago)
		b.flow(at, "198.18.0.1", "203.0.113.9", model.ScopePrivate, index, model.Health{Interfaces: []model.RouterInterface{{Router: uint32(b.router), Time: at.Unix(), Index: index, Name: "Te0/0/1", Description: "Users"}},
			Events: []model.RouterEvent{{Time: at.Add(-time.Minute).Unix(), Router: uint32(b.router), Kind: model.EventRestart}}})
		for range 2 {
			must(t, b.store.Refresh(t.Context()))
			must(t, b.Interfaces(t.Context()))
		}
	}
	say(40*time.Minute, 3)
	must(t, second(b.store.SetRoles(t.Context(), audit.System, apitypes.RoleChange{Interfaces: []int64{mustID(b, "Te0/0/1")}, Role: "hosts"}, false)))
	say(20*time.Minute, 43)
	b.flow(now.Add(-3*time.Minute), "198.18.0.1", "203.0.113.9", model.ScopePrivate, 3) // a flow is faster than the router's table
	must(t, b.store.Refresh(t.Context()))
	must(t, b.Interfaces(t.Context()))
	if got := b.pg("SELECT count(*) FROM interface WHERE name = 'ifIndex3' AND deleted_at IS NULL"); got != "1" {
		t.Error("the index has no stand-in")
	}
	say(2*time.Minute, 3)
	if got := b.pg("SELECT string_agg(i.name || ' ' || i.role, ', ') FROM interface i JOIN interface_index p ON p.interface_id = i.id WHERE p.index = 3 AND upper_inf(p.valid)"); got != "Te0/0/1 hosts" {
		t.Errorf("the index 3 is that of %q", got)
	}
}

// A router with more interfaces than flo keeps is left out, and the others get their names.
func TestOneRouterTooMany(t *testing.T) {
	b := newBench(t)
	site := mustSite(b)
	other, _, err := b.store.Routers.Create(t.Context(), audit.System, apitypes.RouterInput{Name: "s01-wan-r02", Address: "192.0.2.2", SiteId: site, InterfacesFrom: "router", Enabled: true}, false)
	must(t, err)
	h := model.Health{Interfaces: []model.RouterInterface{{Router: uint32(other.Id), Time: ten.Unix(), Index: 1, Name: "Gi1"}}}
	for i := range uint32(5001) {
		h.Interfaces = append(h.Interfaces, model.RouterInterface{Router: uint32(b.router), Time: ten.Unix(), Index: i + 1, Name: fmt.Sprint("Vi", i)})
	}
	b.flow(ten, "198.18.0.1", "203.0.113.9", model.ScopePrivate, 3, h)
	must(t, b.store.Refresh(t.Context()))
	if err := b.Interfaces(t.Context()); err == nil || !strings.Contains(err.Error(), "s01-wan-r01") {
		t.Errorf("nobody learns of it: %v", err)
	}
	if got := b.pg("SELECT string_agg(r.name || ' ' || i.name, ', ' ORDER BY r.name, i.name) FROM interface i JOIN router r ON r.id = i.router_id"); got != "s01-wan-r01 ifIndex3, s01-wan-r01 ifIndex9, s01-wan-r02 Gi1" {
		t.Error(got)
	}
}

func mustSite(b *bench) (id int64) {
	must(b.t, b.db.QueryRow(b.t.Context(), "SELECT id FROM site WHERE code = 'S01'").Scan(&id))
	return id
}

func second[T any](_ T, err error) error { return err }

func mustID(b *bench, name string) int64 {
	var id int64
	must(b.t, b.db.QueryRow(b.t.Context(), "SELECT id FROM interface WHERE name = $1", name).Scan(&id))
	return id
}
