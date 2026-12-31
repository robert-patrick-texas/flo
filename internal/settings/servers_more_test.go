package settings

import (
	"context"
	"fmt"
	"io/fs"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/migrate"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// publish does what an import does with one public address.
func (b *bench) publish(source, name, inside string, port int64, public string) *apitypes.PublishedServer {
	b.t.Helper()
	var out *apitypes.PublishedServer
	_, err := b.Change(b.ctx, b.admin, false, func(ctx context.Context, tx *Tx) (err error) {
		tx.Source = source
		_, out, err = b.PublishedServers.CreateIn(ctx, tx, apitypes.PublishedServerInput{Name: name, Protocol: 6, PublicAddress: public, PublicPort: 443, ServerAddress: inside, ServerPort: port})
		return err
	})
	must(b.t, err)
	return out
}

func (b *bench) endPublished(x *apitypes.PublishedServer) {
	b.t.Helper()
	_, err := b.Change(b.ctx, b.admin, false, func(ctx context.Context, tx *Tx) error {
		tx.Source = "palo-alto"
		_, err := b.PublishedServers.UpdateIn(ctx, tx, x.Id, Newest, apitypes.PublishedServerInput{Name: x.Name, Protocol: x.Protocol, PublicAddress: x.PublicAddress, PublicPort: x.PublicPort, ServerAddress: x.ServerAddress, ServerPort: x.ServerPort, From: x.From, To: time.Now()})
		return err
	})
	must(b.t, err)
}

// TestAPublicAddressFromAnImport: it joins the server with its name, in any case of its letters, and makes one when there is none. That one goes with
// its last public address. One that a person has made or changed stays.
func TestAPublicAddressFromAnImport(t *testing.T) {
	b := newBench(t)
	x := b.server(apitypes.EnterpriseServerInput{Name: "Payroll", Entries: []apitypes.ServerEntryInput{{Range: "192.0.2.20", Protocol: 6, Ports: []apitypes.PortSpan{{From: 8000, To: 9000}}, Public: "no"}}})
	first := b.publish("palo-alto", "PAYROLL", "192.0.2.20", 8443, "203.0.113.80")
	b.publish("csv", "Web shop", "192.0.2.30", 8443, "203.0.113.81")
	last := b.publish("palo-alto", "web-shop", "192.0.2.31", 8443, "203.0.113.82")
	names := func() string { return b.texts("SELECT name || ' ' || source FROM server ORDER BY id") }
	if got := names(); got != "Payroll flo\nWeb shop csv" {
		t.Fatalf("the servers are %q", got)
	}
	table, _, err := b.Servers(b.ctx)
	must(t, err)
	now := time.Now().Add(time.Second).UnixMilli()
	for port, public := range map[uint16]bool{8443: true, 8000: false} { // its own entry has the port too, and says No
		if e := table.Entry(netip.MustParseAddr("192.0.2.20"), 6, port, now); e == nil || e.Server != uint32(x.Id) || e.Public != public || !e.Own {
			t.Errorf("port %d: %+v", port, e)
		}
	}
	x, err = b.EnterpriseServers.Get(b.ctx, b.readOnly, x.Id)
	if err != nil || entriesOf(x) != "192.0.2.20 tcp 8000-9000 no, 192.0.2.20 tcp 8443 other 203.0.113.80" || x.Entries[1].Source != "palo-alto" || x.Entries[0].Source != "flo" {
		t.Errorf("%+v, %v", x, err)
	}
	// A person claims what only an import has. The person's entry wins.
	mine := b.server(apitypes.EnterpriseServerInput{Name: "Shop", Entries: []apitypes.ServerEntryInput{inside("192.0.2.31", 6, 8443)}})
	if got := b.find("192.0.2.31", 8443, time.Now().Add(time.Second)); got != uint32(mine.Id) {
		t.Errorf("192.0.2.31 belongs to %d, want %d", got, mine.Id)
	}
	b.endPublished(last)
	if got := names(); !strings.Contains(got, "Web shop") {
		t.Errorf("a server went that has a public address: %q", got)
	}
	_, err = b.Change(b.ctx, b.admin, false, func(ctx context.Context, tx *Tx) error {
		tx.Source = "csv" // the same import ends an address and brings it at another place: the server stays
		var id int64
		if err := tx.QueryRow(ctx, "SELECT id FROM published_server WHERE host(server_address) = '192.0.2.30'").Scan(&id); err != nil {
			return err
		}
		if err := b.PublishedServers.DeleteIn(ctx, tx, id, Newest); err != nil {
			return err
		}
		_, last, err = b.PublishedServers.CreateIn(ctx, tx, apitypes.PublishedServerInput{Name: "Web shop", Protocol: 6, PublicAddress: "203.0.113.81", PublicPort: 443, ServerAddress: "192.0.2.33", ServerPort: 8443})
		return err
	})
	must(t, err)
	shop := b.texts("SELECT id FROM server WHERE name = 'Web shop'")
	if shop == "" || b.texts("SELECT server_id FROM published_server WHERE host(server_address) = '192.0.2.33'") != shop {
		t.Errorf("the server is another one now: %q", shop)
	}
	b.endPublished(first)
	b.endPublished(last)
	if got := names(); got != "Payroll flo\nShop flo" {
		t.Errorf("the servers are %q", got)
	}
	if got := b.texts("SELECT concat_ws(' ', action, name) FROM audit WHERE kind = 'server' ORDER BY id"); got != "created Payroll\ncreated Web shop\ncreated Shop\ndeleted Web shop" {
		t.Errorf("the audit has %q", got)
	}
}

// TestAnImportWinsOverTheEndOfAServer is D-69: the import adds the public address again from that moment on, and in between it stays ended. A later
// change of the server does not take it away.
func TestAnImportWinsOverTheEndOfAServer(t *testing.T) {
	b := newBench(t)
	b.publish("palo-alto", "Portal", "192.0.2.20", 8443, "203.0.113.80")
	_, err := b.db.Exec(b.ctx, "UPDATE published_server SET valid = tstzrange(now() - interval '9 days', NULL)")
	must(t, err)
	all, _, err := b.EveryServer(b.ctx)
	must(t, err)
	x := &all[0]
	in := apitypes.EnterpriseServerInput{Name: "Portal", To: time.Now().Add(-time.Hour), Entries: []apitypes.ServerEntryInput{Typed(x.Entries[0]), inside("192.0.2.21", 0)}}
	x = b.change(x, in)
	if n := b.find("192.0.2.20", 8443, time.Now()); n != 0 {
		t.Errorf("the server has ended, and the address belongs to %d", n)
	}
	if _, inForce, err := b.EveryServer(b.ctx); err != nil || inForce(x.Id, time.Now()) || !inForce(x.Id, time.Now().Add(-2*time.Hour)) {
		t.Errorf("an ended server is in force: %v", err)
	}
	b.publish("palo-alto", "Portal", "192.0.2.20", 8443, "203.0.113.80")
	x, err = b.EnterpriseServers.Get(b.ctx, b.readOnly, x.Id)
	must(t, err)
	in.Note = "Looks odd"
	if x = b.change(x, in); x.Source != "flo" || x.Entries[0].Source != "palo-alto" {
		t.Errorf("a person changed the server, and it is of %s, with an address of %s", x.Source, x.Entries[0].Source)
	}
	if entriesOf(x) != "192.0.2.20 tcp 8443 other 203.0.113.80, 192.0.2.21 no" {
		t.Errorf("its form has %s", entriesOf(x))
	}
	if _, inForce, err := b.EveryServer(b.ctx); err != nil || !inForce(x.Id, time.Now()) {
		t.Errorf("a firewall publishes the server, and it is not in force: %v", err)
	}
	for at, want := range map[string]uint32{"192.0.2.20": uint32(x.Id), "192.0.2.21": 0} {
		if n := b.find(at, 8443, time.Now().Add(time.Second)); n != want {
			t.Errorf("%s belongs to %d now, want %d", at, n, want)
		}
	}
	if n := b.find("192.0.2.20", 8443, time.Now().Add(-30*time.Minute)); n != 0 {
		t.Errorf("in between it belongs to %d", n)
	}
	in.To = time.Time{} // it goes on: the address is there once
	if x = b.change(x, in); entriesOf(x) != "192.0.2.20 tcp 8443 other 203.0.113.80, 192.0.2.21 no" || b.find("192.0.2.20", 8443, time.Now().Add(-30*time.Minute)) != uint32(x.Id) {
		t.Errorf("the server has %s", entriesOf(x))
	}
}

// TestASiteThatOnlyAServerNames can go. A file said where the server stands, and nobody could take that away on a page.
func TestASiteThatOnlyAServerNames(t *testing.T) {
	b := newBench(t)
	id := b.site("S01")
	x := b.publish("csv", "Portal", "192.0.2.20", 8443, "203.0.113.80")
	_, err := b.db.Exec(b.ctx, "UPDATE published_server SET site_id = $1", id)
	must(t, err)
	must(t, b.Sites.Delete(b.ctx, b.admin, id, 1))
	if x, err = b.PublishedServers.Get(b.ctx, b.readOnly, x.Id); err != nil || x.SiteId != nil || x.Site.Name != "" {
		t.Errorf("%+v, %v", x, err)
	}
}

// TestTwoPeopleSaveAtOnce: one of them is told, and nothing is mixed.
func TestTwoPeopleSaveAtOnce(t *testing.T) {
	b := newBench(t)
	x := b.server(apitypes.EnterpriseServerInput{Name: "Payroll", Entries: []apitypes.ServerEntryInput{inside("192.0.2.1", 0)}})
	var all sync.WaitGroup
	said, made := make([]string, 8), make([]string, 8)
	for i := range said {
		all.Go(func() {
			at := fmt.Sprintf("192.0.2.%d", 10+i)
			_, _, err := b.EnterpriseServers.Update(b.ctx, b.operator, x.Id, x.Revision, apitypes.EnterpriseServerInput{Name: "Payroll", Note: at, Entries: []apitypes.ServerEntryInput{inside(at, 0), outside(at, 443, "203.0.113.80", 443)}}, false)
			said[i] = codeOf(err)
			_, _, err = b.EnterpriseServers.Create(b.ctx, b.operator, apitypes.EnterpriseServerInput{Name: "Backup", Entries: []apitypes.ServerEntryInput{inside("192.0.2.99", 0)}}, false)
			made[i] = codeOf(err)
		})
	}
	all.Wait()
	for word, list := range map[string][]string{"wrong_revision": said, "taken": made} {
		if n := strings.Count(strings.Join(list, " ")+" ", word+" "); n != 7 {
			t.Errorf("%q, want seven times %s", list, word)
		}
	}
	x, err := b.EnterpriseServers.Get(b.ctx, b.readOnly, x.Id)
	if err != nil || entriesOf(x) != x.Note+" no, "+x.Note+" tcp 443 other 203.0.113.80" {
		t.Errorf("%s with the note %s, %v", entriesOf(x), x.Note, err)
	}
}

// before is the folder of the migrations without those of this release.
func before(t *testing.T, number string) fs.FS {
	t.Helper()
	out := fstest.MapFS{}
	files, err := fs.Glob(contract.Postgres, "postgres/*.sql")
	must(t, err)
	for _, name := range files {
		if strings.TrimPrefix(name, "postgres/") < number {
			raw, err := fs.ReadFile(contract.Postgres, name)
			must(t, err)
			out[name] = &fstest.MapFile{Data: raw}
		}
	}
	return out
}

// updated gives flo after its update from a release without servers. published has the rows of published_server: the name, the public address, the
// address inside and its port, the time, the source, and when it was deleted.
func updated(t *testing.T, published string) *bench {
	t.Helper()
	t.Parallel()
	db := testdb.EmptyPostgres(t)
	conn, err := db.Acquire(t.Context())
	must(t, err)
	defer conn.Release()
	_, err = migrate.Postgres(t.Context(), conn.Conn(), before(t, "0460"))
	must(t, err)
	_, err = conn.Exec(t.Context(), `INSERT INTO published_server (name, protocol, public_address, public_port, server_address, server_port, valid, source, deleted_at)
		SELECT name, 6, public::inet, 443, inside::inet, port, valid::tstzrange, source, deleted::timestamptz FROM (VALUES `+published+`) v (name, public, inside, port, valid, source, deleted)`)
	must(t, err)
	_, err = migrate.Postgres(t.Context(), conn.Conn(), contract.Postgres)
	must(t, err)
	return &bench{t: t, ctx: t.Context(), Store: New(db, Options{Directory: t.TempDir()}), operator: audit.Actor{Viewer: model.Viewer{Key: "operator", Name: "Example operator", Role: model.Operator}}}
}

// TestTheServersOfTheUpdate: each published server of an older flo gets the server with its name. Its numbers are above those that a server got at an
// earlier update, when flo went back to the older release in between.
func TestTheServersOfTheUpdate(t *testing.T) {
	b := updated(t, `
		('Portal', '203.0.113.80', '192.0.2.20', 8443, '[2026-01-01,)', 'csv', NULL),
		('Portal', '2001:db8:1::80', '2001:db8:d001::20', 8443, '[2026-01-01,)', 'csv', NULL),
		('portal', '203.0.113.81', '192.0.2.120', 0, '[2026-01-01,)', 'palo-alto', NULL),
		('Long gone', '203.0.113.82', '192.0.2.30', 443, '[2026-01-01,2026-02-01)', 'csv', NULL),
		('Ended by hand', '203.0.113.83', '192.0.2.31', 443, '[2026-01-01,2026-02-01)', 'flo', NULL),
		('Ended by hand', '203.0.113.83', '192.0.2.32', 443, '[2026-02-01,2026-03-01)', 'csv', NULL),
		('Still to come', '203.0.113.84', '192.0.2.33', 443, '[2090-01-01,)', 'flo', NULL),
		('Éxample  shop!', '203.0.113.85', '192.0.2.34', 443, '[2026-01-01,)', 'flo', NULL),
		('Moved', '203.0.113.86', '192.0.2.35', 443, '[2026-01-01,2026-02-01)', 'csv', NULL),
		('Moved', '203.0.113.86', '192.0.2.36', 443, '[2026-02-01,)', 'csv', NULL),
		('---', '203.0.113.87', '192.0.2.37', 443, '[2026-01-01,)', 'flo', NULL),
		('Deleted', '203.0.113.88', '192.0.2.38', 443, '[2026-01-01,)', 'flo', '2026-02-01')`)
	const want = `Portal csv f 3
Ended by hand flo t 2
Still to come flo f 1
Éxample  shop! flo f 1
Moved csv f 2
--- flo f 1`
	if got := b.texts("SELECT concat_ws(' ', name, source, to_at IS NOT NULL, (SELECT count(*) FROM published_server p WHERE p.server_id = s.id)) FROM server s ORDER BY id"); got != want {
		t.Errorf("the servers are\n%s\nwant\n%s", got, want)
	}
	all, _, err := b.EveryServer(b.ctx)
	must(t, err)
	now := time.Now().Unix() - time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Unix()
	for _, x := range all {
		if slug := model.Slug(x.Name); x.Slug != slug && x.Name != "---" || x.Id < now-60 || x.Id > now+60 {
			t.Errorf("%s has the slug %s and the number %d, want %s and about %d", x.Name, x.Slug, x.Id, slug, now)
		}
		if x.Name == "Portal" && entriesOf(&x) != "192.0.2.20 tcp 8443 other 203.0.113.80, 192.0.2.120 tcp other 203.0.113.81, 2001:db8:d001::20 tcp 8443 other 2001:db8:1::80" || x.Name == "Ended by hand" && entriesOf(&x) != "192.0.2.32 tcp 443 other 203.0.113.83" {
			t.Errorf("%s has %s", x.Name, entriesOf(&x))
		}
	}
	january := time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)
	table, _, err := b.Servers(b.ctx)
	must(t, err)
	for at, name := range map[string]string{"192.0.2.31": "Ended by hand", "192.0.2.35": "Moved", "192.0.2.36": "", "192.0.2.30": "", "192.0.2.38": ""} {
		got := ""
		for _, x := range all {
			if uint32(x.Id) == table.Find(netip.MustParseAddr(at), 6, 443, january.UnixMilli()) {
				got = x.Name
			}
		}
		if got != name {
			t.Errorf("in January %s belonged to %q, want %q", at, got, name)
		}
	}
}

// TestTwoPublishedServersOfOneAddress: an older flo let two of them lead to one address and port inside. The update makes two servers of them, and
// only one can keep it. The other one can give it up, or end.
func TestTwoPublishedServersOfOneAddress(t *testing.T) {
	b := updated(t, `('Shop 1', '203.0.113.81', '192.0.2.20', 8443, '[2026-01-01,)', 'flo', NULL), ('Shop 2', '203.0.113.82', '192.0.2.20', 8443, '[2026-01-01,)', 'flo', NULL)`)
	all, _, err := b.EveryServer(b.ctx)
	if err != nil || len(all) != 2 {
		t.Fatalf("%+v, %v", all, err)
	}
	try := func(x *apitypes.EnterpriseServer, in apitypes.EnterpriseServerInput) error {
		in.Name = x.Name
		_, _, err := b.EnterpriseServers.Update(b.ctx, b.operator, x.Id, x.Revision, in, true)
		return err
	}
	one, two := &all[0], &all[1]
	has := []apitypes.ServerEntryInput{Typed(two.Entries[0])}
	b.wants(try(two, apitypes.EnterpriseServerInput{Note: "Ask first", Entries: has}), "taken")
	b.wants(try(two, apitypes.EnterpriseServerInput{Entries: []apitypes.ServerEntryInput{inside("192.0.2.99", 0)}}), "")
	b.wants(try(two, apitypes.EnterpriseServerInput{To: time.Now().Add(-time.Second), Entries: has}), "")
	b.change(two, apitypes.EnterpriseServerInput{Name: two.Name})
	b.wants(try(one, apitypes.EnterpriseServerInput{Note: "Ask first", Entries: []apitypes.ServerEntryInput{Typed(one.Entries[0])}}), "")
}

// TestManyServers: the limits, and how long the largest table takes. A change of one server must not be slow either.
func TestManyServers(t *testing.T) {
	b := newBench(t)
	list := make([]ServerWrite, maxServers)
	for i := range list {
		list[i] = ServerWrite{Name: fmt.Sprintf("Server %d", i)}
		for j := range maxServerParts / maxServers {
			at := netip.AddrFrom4([4]byte{198, 18, byte(i / 60), byte(i%60*4 + j)}).String()
			e := inside(at, 6, 443, 8000)
			if j == 0 {
				e = outside(at, 443, "203.0.113."+fmt.Sprint(i%250), int64(1000+i/250))
			}
			list[i].Entries = append(list[i].Entries, e)
		}
	}
	put := func(list []ServerWrite) (clashes []ServerClash, err error) {
		_, err = b.Change(b.ctx, b.admin, false, func(ctx context.Context, tx *Tx) (err error) {
			tx.Source = "csv"
			clashes, err = tx.PutServers(ctx, "servers.csv", list)
			return err
		})
		return clashes, err
	}
	begin := time.Now()
	clashes, err := put(list)
	if err != nil || len(clashes) > 0 {
		t.Fatalf("%v, %v", clashes, err)
	}
	t.Logf("%d servers are written in %v", len(list), time.Since(begin))
	begin = time.Now()
	all, _, err := b.EveryServer(b.ctx)
	if err != nil || len(all) != maxServers || all[1].Name != "Server 1" || all[2].Name != "Server 2" {
		t.Fatalf("%d servers, %v", len(all), err)
	}
	t.Logf("they are read in %v", time.Since(begin))
	begin = time.Now()
	_, err = serverParts(b.ctx, b.db, "true")
	must(t, err)
	t.Logf("of that the entries take %v", time.Since(begin))
	begin = time.Now()
	b.change(&all[7], apitypes.EnterpriseServerInput{Name: "Other", Entries: []apitypes.ServerEntryInput{inside("192.0.2.7", 6, 80)}})
	t.Logf("one is changed in %v", time.Since(begin))
	_, _, err = b.EnterpriseServers.Create(b.ctx, b.operator, apitypes.EnterpriseServerInput{Name: "One more"}, false)
	b.wants(err, "not_possible")
	b.wants(change(b, &all[8], apitypes.EnterpriseServerInput{Name: all[8].Name, Entries: append(typedOf(&all[8]), inside("192.0.2.8", 6, 80), inside("192.0.2.9", 6, 80), inside("192.0.2.10", 6, 80), inside("192.0.2.11", 6, 80))}), "not_possible")
	// An update, or a file of published servers, can bring more than the limits. Who then ends a server, or takes addresses away, is still right.
	_, err = b.db.Exec(b.ctx, "WITH s AS (INSERT INTO server (name, slug) SELECT 'Old ' || n, 'old-' || n FROM generate_series(1, 9) n RETURNING id) INSERT INTO server_entry SELECT id, '192.0.2.99', 6, '{}', false FROM s")
	must(t, err)
	b.wants(change(b, &all[9], apitypes.EnterpriseServerInput{Name: all[9].Name, Entries: typedOf(&all[9]), To: time.Now()}), "")
	b.wants(change(b, &all[10], apitypes.EnterpriseServerInput{Name: all[10].Name, Entries: typedOf(&all[10])[1:]}), "")
	b.wants(change(b, &all[11], apitypes.EnterpriseServerInput{Name: all[11].Name, Entries: append(typedOf(&all[11]), inside("192.0.2.8", 6, 80))}), "not_possible")
	_, _, err = b.EnterpriseServers.Create(b.ctx, b.operator, apitypes.EnterpriseServerInput{Name: "One more"}, false)
	b.wants(err, "not_possible")
}

func change(b *bench, x *apitypes.EnterpriseServer, in apitypes.EnterpriseServerInput) error {
	b.t.Helper()
	_, _, err := b.EnterpriseServers.Update(b.ctx, b.operator, x.Id, x.Revision, in, false)
	return err
}

func typedOf(x *apitypes.EnterpriseServer) (out []apitypes.ServerEntryInput) {
	for _, e := range x.Entries {
		out = append(out, Typed(e))
	}
	return out
}
