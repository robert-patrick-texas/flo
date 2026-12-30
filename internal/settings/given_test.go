package settings

import (
	"context"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
)

// lookedUp writes what a name server said. An empty name is none.
func (b *bench) lookedUp(address, name string) {
	b.t.Helper()
	_, err := b.db.Exec(b.ctx, "INSERT INTO host_name (address, name, looked_up_at) VALUES ($1, nullif($2, ''), now())", address, name)
	must(b.t, err)
}

func (b *bench) give(address, name string) *apitypes.HostName {
	b.t.Helper()
	out, _, err := b.GivenNames.Create(b.ctx, b.operator, apitypes.HostNameInput{Address: address, Name: name}, false)
	must(b.t, err)
	return out
}

// listed gives the rows of the list as text.
func (b *bench) listed(f Filter) string {
	b.t.Helper()
	p, err := b.Names.List(b.ctx, b.readOnly, f)
	must(b.t, err)
	if p.Total != int64(len(p.Items)) {
		b.t.Errorf("%d rows, and a total of %d", len(p.Items), p.Total)
	}
	var out []string
	for _, x := range p.Items {
		if x.Id < 1 || x.Given != (x.Revision != nil) || x.ChangedAt.IsZero() {
			b.t.Errorf("%+v", x)
		}
		out = append(out, x.Address+" "+x.Name+" "+string(x.Source))
	}
	return strings.Join(out, ", ")
}

// A name is looked up, somebody gives another one, changes it, and deletes it. At each step every way to ask has the name that holds, and no other.
func TestWhichNameHolds(t *testing.T) {
	b := newBench(t)
	const address = "198.18.0.7"
	a := netip.MustParseAddr(address)
	b.lookedUp(address, "dns.example.com")
	holds := func(name, source string) {
		t.Helper()
		if names, err := b.HostNames(b.ctx, []netip.Addr{a}); err != nil || names[a] != name {
			t.Errorf("the name is %q, want %q: %v", names[a], name, err)
		}
		if given, err := b.NameGiven(b.ctx, a); err != nil || given != (source == "flo") {
			t.Errorf("given is %v with the name %s: %v", given, name, err)
		}
		if got := b.listed(Filter{}); got != address+" "+name+" "+source {
			t.Errorf("the list has %s, want %s from %s", got, name, source)
		}
		for _, begin := range []string{"dns", "given", "other"} {
			found, err := b.FindHosts(b.ctx, begin)
			if must(t, err); slices.Contains(found, a) != strings.HasPrefix(name, begin) {
				t.Errorf("the search for %s finds %v while the name is %s", begin, found, name)
			}
		}
	}
	holds("dns.example.com", "dns")
	one := b.give(address, "Given.Example.com.")
	if one.Name != "given.example.com" || !one.Given || *one.Revision != 1 || one.UpdatedBy != b.operator.Name {
		t.Errorf("%+v", one)
	}
	holds("given.example.com", "flo")
	_, _, err := b.GivenNames.Update(b.ctx, b.operator, one.Id, 1, apitypes.HostNameInput{Address: address, Name: "other.example.com"}, false)
	must(t, err)
	holds("other.example.com", "flo")
	must(t, b.GivenNames.Delete(b.ctx, b.admin, one.Id, 2))
	holds("dns.example.com", "dns")
	dns := int64(b.count("SELECT id FROM host_name"))
	_, _, err = b.GivenNames.Update(b.ctx, b.operator, dns, 1, apitypes.HostNameInput{Address: address, Name: "x"}, false)
	b.wants(err, "not_found")
	b.wants(b.GivenNames.Delete(b.ctx, b.admin, dns, 1), "not_found")
}

func TestWhatAGivenNameCanBe(t *testing.T) {
	b := newBench(t)
	for _, x := range []struct{ address, name, want string }{
		{"203.0.113.9", "partner.example.net", "203.0.113.9 partner.example.net"}, // an outside address may have one: nobody is asked about it
		{"::ffff:192.0.2.1", "a_b-c.example.com", "192.0.2.1 a_b-c.example.com"},
		{"2001:DB8:0::7", " PC7 ", "2001:db8::7 pc7"},
	} {
		if got := b.give(x.address, x.name); got.Address+" "+got.Name != x.want {
			t.Errorf("%s %s is stored as %s %s", x.address, x.name, got.Address, got.Name)
		}
	}
	for _, x := range []struct{ address, name, code string }{
		{"192.0.2.1", "again.example.com", "taken"}, {"192.0.2.0/24", "net.example.com", "invalid"}, {"fe80::1%eth0", "zone.example.com", "invalid"}, {"", "none.example.com", "invalid"},
		{"192.0.2.2", "", "invalid"}, {"192.0.2.2", ".", "invalid"}, {"192.0.2.2", "two words", "invalid"}, {"192.0.2.2", "<script>", "invalid"}, {"192.0.2.2", "é.example.com", "invalid"},
		{"192.0.2.2", "2.2.0.192.in-addr.arpa", "invalid"}, {"192.0.2.2", strings.Repeat("a", 254), "invalid"},
		{"192.0.2.2", "..", "invalid"}, {"192.0.2.2", "...", "invalid"}, {"192.0.2.2", "-", "invalid"}, {"192.0.2.2", "_", "invalid"}, {"192.0.2.2", "-._", "invalid"},
		{"192.0.2.2", "pc7..example.com", "invalid"}, {"192.0.2.2", ".example.com", "invalid"}, {"192.0.2.2", "pc7.example.com..", "invalid"},
	} {
		_, _, err := b.GivenNames.Create(b.ctx, b.operator, apitypes.HostNameInput{Address: x.address, Name: x.name}, false)
		b.wants(err, x.code)
	}
	_, _, err := b.GivenNames.Create(b.ctx, b.operator, apitypes.HostNameInput{Address: "192.0.2.2", Name: "2.2.0.192.in-addr.arpa"}, false)
	if !strings.Contains(fmt.Sprintf("%+v", err), "does not end in .arpa") {
		t.Errorf("the refusal does not say why: %+v", err)
	}
	if got := b.count("SELECT count(*) FROM given_name"); got != 3 {
		t.Errorf("%d names are stored", got)
	}
}

func TestTheListOfNames(t *testing.T) {
	b := newBench(t)
	b.lookedUp("198.18.0.1", "pc-1.example.com")
	b.lookedUp("198.18.0.2", "")
	b.lookedUp("2001:db8::1", "pc-6.example.com")
	b.give("198.18.1.1", "srv.example.com")
	const pc1, pc6, srv = "198.18.0.1 pc-1.example.com dns", "2001:db8::1 pc-6.example.com dns", "198.18.1.1 srv.example.com flo"
	for _, x := range []struct {
		f    Filter
		want string
	}{
		{Filter{}, pc1 + ", " + pc6 + ", " + srv}, {Filter{Order: "-address"}, pc6 + ", " + srv + ", " + pc1}, {Filter{Find: "SRV"}, srv}, {Filter{Find: "198.18.0.0/16"}, pc1 + ", " + srv},
		{Filter{Find: "198.18.0.0/24"}, pc1}, {Filter{Find: "198.18.1.1"}, srv}, {Filter{Find: "2001:db8::/32"}, pc6}, {Filter{Find: "198.18.0.2"}, ""},
		{Filter{By: map[string]any{"given": true}}, srv}, {Filter{By: map[string]any{"given": false}, Order: "-name"}, pc6 + ", " + pc1},
	} {
		if got := b.listed(x.f); got != x.want {
			t.Errorf("%+v gives %s, want %s", x.f, got, x.want)
		}
	}
}

func (b *bench) clearsNames(who audit.Actor) error {
	_, err := b.ClearHostNames(b.ctx, who, apitypes.HostNameClearing{}, true)
	return err
}

// Clearing forgets what the name servers said, also that they had no name. What somebody gave stays.
func TestForgettingLookedUpNames(t *testing.T) {
	b := newBench(t)
	for address, name := range map[string]string{"198.18.0.1": "a.example.com", "198.18.0.2": "", "198.18.1.1": "b.example.com", "2001:db8::1": "c.example.com"} {
		b.lookedUp(address, name)
	}
	b.give("198.18.1.1", "given.example.com")
	left := func() int { return b.count("SELECT count(*) FROM host_name") }
	clear := func(inside string, dry bool, names int64, stay int) {
		t.Helper()
		out, err := b.ClearHostNames(b.ctx, b.admin, apitypes.HostNameClearing{Range: inside}, dry)
		if must(t, err); out.Names != names || left() != stay {
			t.Errorf("clearing %q takes %d names, want %d, and %d rows stay, want %d", inside, out.Names, names, left(), stay)
		}
	}
	clear("", true, 3, 4)
	clear("198.18.0.0/24", true, 1, 4)
	clear("198.18.0.0/24", false, 1, 2)
	clear("198.18.0.0/24", false, 0, 2)
	clear("", false, 2, 0)
	if got := b.listed(Filter{}); got != "198.18.1.1 given.example.com flo" {
		t.Errorf("the list has %s", got)
	}
	for _, inside := range []string{"198.18.0.7/24", "S01", "::ffff:198.18.0.0/120"} {
		_, err := b.ClearHostNames(b.ctx, b.admin, apitypes.HostNameClearing{Range: inside}, false)
		b.wants(err, "invalid")
	}
	lines, err := listOfTexts(b, "SELECT to_jsonb(actor || ' ' || action || ' ' || name || ' ' || after) FROM audit WHERE kind = 'host-name' AND action <> $1 ORDER BY id", audit.Created)
	must(t, err)
	if want := []string{`Example admin deleted Looked-up names in 198.18.0.0/24 {"names_removed": 1}`, `Example admin deleted Looked-up names {"names_removed": 2}`}; !slices.Equal(lines, want) {
		t.Errorf("the audit has %q, want %q", lines, want)
	}
}

// An import gives names to all the hosts that a name server named too, and the first given names are the whole answer of a search. It must not read
// the looked-up names that they hide.
func TestASearchDoesNotReadHiddenNames(t *testing.T) {
	b := newBench(t)
	const hosts = 20000
	for _, sql := range []string{
		"INSERT INTO host_name (address, name, looked_up_at) SELECT '198.18.0.0'::inet + i, 'pc-' || i || '.example.com', now() FROM generate_series(1, $1::int) i",
		"INSERT INTO given_name (address, name) SELECT '198.18.0.0'::inet + i, 'pc-' || i || '.example.net' FROM generate_series(1, $1::int) i",
	} {
		_, err := b.db.Exec(b.ctx, sql, hosts)
		must(t, err)
	}
	_, err := b.db.Exec(b.ctx, "ANALYZE host_name, given_name")
	must(t, err)
	rows, err := b.db.Query(b.ctx, "EXPLAIN (ANALYZE, COSTS OFF, TIMING OFF) "+foundHosts, "pc", "pd", maxFound)
	must(t, err)
	plan, err := pgx.CollectRows(rows, pgx.RowTo[string])
	must(t, err)
	for _, n := range regexp.MustCompile(`(?:loops=|Removed by Filter: )(\d+)`).FindAllStringSubmatch(strings.Join(plan, "\n"), -1) {
		if steps, _ := strconv.Atoi(n[1]); steps > 2*maxFound {
			t.Fatalf("the search reads %d names for %d hosts:\n%s", steps, maxFound, strings.Join(plan, "\n"))
		}
	}
	found, err := b.FindHosts(b.ctx, "pc")
	must(t, err)
	want, err := listOfTexts(b, "SELECT to_jsonb(host(address)) FROM given_name ORDER BY name, address LIMIT $1", maxFound)
	must(t, err)
	if got := strings.Fields(strings.Trim(fmt.Sprint(found), "[]")); !slices.Equal(got, want) {
		t.Errorf("the search finds %v, want %v", got, want)
	}
}

// TestTheSizeAfterAFile: PostgreSQL knows how large the table is as soon as a file is in. It plans by that, and it kept the plans for an empty
// table: with 200,000 names the answers by host then took 1.6 s, and the list ended with an error after a minute. A dry run leaves the space of its
// rows behind, so the same holds for it.
func TestTheSizeAfterAFile(t *testing.T) {
	b := newBench(t)
	_, err := b.db.Exec(b.ctx, "ANALYZE given_name")
	must(t, err)
	var rows []GivenName
	for i, a := 0, netip.MustParseAddr("198.18.0.1"); i < 3000; i, a = i+1, a.Next() {
		rows = append(rows, GivenName{a, fmt.Sprintf("pc-%d.example.com", i)})
	}
	put := func(dry bool, rows []GivenName, remove []netip.Addr, want int) {
		t.Helper()
		_, err := b.Change(b.ctx, b.admin, dry, func(ctx context.Context, tx *Tx) error { return tx.PutHostNames(ctx, "hosts.csv", rows, remove) })
		must(t, err)
		var n int
		if must(t, b.db.QueryRow(b.ctx, "SELECT reltuples::int FROM pg_class WHERE oid = 'given_name'::regclass").Scan(&n)); n != want {
			t.Errorf("PostgreSQL plans for %d names, want %d", n, want)
		}
	}
	put(true, rows, nil, 3000)
	put(false, rows, nil, 3000)
	put(false, nil, []netip.Addr{rows[0].Address}, 2999)
}
