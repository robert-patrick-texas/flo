package settings

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// TestSortWords holds the order of PostgreSQL against the list that the test of web/src/lib/table/sort.ts reads too.
func TestSortWords(t *testing.T) {
	b := newBench(t)
	raw, err := os.ReadFile("../../testdata/sort-words.json")
	must(t, err)
	var list struct{ Words, Sorted []string }
	must(t, json.Unmarshal(raw, &list))
	got, err := listOfTexts(b, "SELECT to_jsonb(w) FROM unnest($1::text[]) WITH ORDINALITY AS l (w, n) ORDER BY "+natural("w")+", n", list.Words)
	must(t, err)
	if len(got) < 40 || !slices.Equal(got, list.Sorted) {
		t.Errorf("PostgreSQL sorts them as\n%q, want\n%q", got, list.Sorted)
	}
}

func listOfTexts(b *bench, sql string, args ...any) ([]string, error) {
	return list[string](b.ctx, b.db, sql, args...)
}

// sortable is a Set of any kind.
type sortable interface {
	about() (op string, sorts []string)
	ids(b *bench, f Filter) (ids []int64, rows []map[string]any, next string)
}

func (t *Set[In, Out]) about() (string, []string) {
	return "list" + plural(t.op), slices.Sorted(maps.Keys(t.sorts))
}

func (t *Set[In, Out]) ids(b *bench, f Filter) (ids []int64, rows []map[string]any, next string) {
	b.t.Helper()
	f.State = "all"
	p, err := t.List(b.ctx, b.admin, f)
	if err != nil {
		b.t.Fatalf("%s with %+v: %v", plural(t.op), f, err)
	}
	raw, err := json.Marshal(p.Items)
	must(b.t, err)
	must(b.t, json.Unmarshal(raw, &rows))
	for _, r := range rows {
		ids = append(ids, int64(r["id"].(float64)))
	}
	return ids, rows, p.Next
}

// sets gives every Set of a store by the name of its list, so that a new one cannot be forgotten.
func (b *bench) sets() map[string]sortable {
	out := map[string]sortable{}
	v := reflect.ValueOf(b.Store).Elem()
	for i := range v.NumField() {
		if !v.Type().Field(i).IsExported() {
			continue
		}
		if s, ok := v.Field(i).Interface().(sortable); ok {
			name, _ := s.about()
			out[name] = s
		}
	}
	return out
}

// TestOrdersOfTheContract: each column that the contract lets a person sort by has its SQL, and no other one has.
func TestOrdersOfTheContract(t *testing.T) {
	b := newBench(t)
	inGo := map[string][]string{ // the settings database does not have them: internal/api
		"listRouters": {"state"}, "listInterfaces": {"bytes_day", "counted_day", "traffic"}, "listWatchRanges": {"contacts_week"},
		"listRanges":            {"prefix", "site", "organization", "class", "bytes_day"},      // the merged table is in memory
		"listEnterpriseServers": {"name", "organization", "bytes_day", "source", "changed_at"}, // and so are all servers
	}
	want := map[string][]string{}
	routes, err := contract.Routes()
	must(t, err)
	for _, r := range routes {
		names := map[string]bool{}
		for _, o := range r.Orders {
			names[strings.TrimPrefix(o, "-")] = true
		}
		for _, name := range inGo[r.Operation] {
			if !names[name] {
				t.Errorf("%s has no order %s any more", r.Operation, name)
			}
			delete(names, name)
		}
		if len(names) > 0 {
			want[r.Operation] = slices.Sorted(maps.Keys(names))
		}
	}
	got := map[string][]string{}
	for list, s := range b.sets() {
		if _, sorts := s.about(); len(sorts) > 0 {
			got[list] = sorts
		}
	}
	if !maps.EqualFunc(got, want, slices.Equal) {
		t.Errorf("the lists sort by\n%v, and the contract says\n%v", got, want)
	}
}

// alike fills each list with 23 rows. Most values are there several times, and what can be unknown is unknown in some. The times of the two lists of host
// names differ in the digits of their fractions.
const alike = `
INSERT INTO region (name, code) SELECT (ARRAY['West', 'west 2', 'West 10', 'Ost'])[1 + i % 4] || repeat(' ', i) || i, CASE WHEN i % 3 > 0 THEN (ARRAY['r2', 'R10', 'r02'])[1 + i % 3] END FROM generate_series(1, 23) i;
INSERT INTO site (code, name, kind, region_id, source) SELECT 'S' || i, 'Example', (ARRAY['field', 'data-center', 'gateway'])[1 + i % 3], CASE WHEN i % 4 > 0 THEN (SELECT min(id) FROM region) + i % 5 END, (ARRAY['flo', 'hirdir'])[1 + i % 2] FROM generate_series(1, 23) i;
INSERT INTO site_gateway SELECT id, (SELECT min(id) FROM site) + id % 2, 1 FROM site WHERE id % 3 = 0 AND id > (SELECT min(id) + 1 FROM site);
INSERT INTO location (name, site_id, updated_at) SELECT 'Room ' || i % 4, (SELECT min(id) FROM site) + i % 3, now() - i % 5 * interval '1 day' FROM generate_series(1, 23) i;
INSERT INTO snmp_credential (name, version, secrets, updated_at) SELECT 'credential ' || i, (ARRAY['v2c', 'v3'])[1 + i % 2], '', now() - i % 5 * interval '1 day' FROM generate_series(1, 23) i;
INSERT INTO router (name, address, site_id, interfaces_from, snmp_credential_id, discovered_at) SELECT 's' || i % 3 || '-R' || i, '192.0.2.0'::inet + i, (SELECT min(id) FROM site) + i % 3, (ARRAY['vakr', 'snmp', 'csv'])[1 + i % 3],
	CASE WHEN i % 2 = 0 THEN (SELECT min(id) FROM snmp_credential) + i % 5 END, CASE WHEN i % 3 > 0 THEN now() - i % 5 * interval '1 hour' END FROM generate_series(1, 23) i;
INSERT INTO interface (router_id, name, role) SELECT (SELECT min(id) FROM router) + i % 4, 'Te0/' || i, (ARRAY['hosts', 'wan', 'not-set', 'unused'])[1 + i % 4] FROM generate_series(1, 23) i;
INSERT INTO circuit (name, interface_id, rate_in, rate_out, source) SELECT 'Circuit ' || i, CASE WHEN i % 3 > 0 THEN (SELECT min(id) FROM interface) + i - 1 END, 1 + i % 4, 100 - i % 3, (ARRAY['flo', 'csv'])[1 + i % 2] FROM generate_series(1, 23) i;
INSERT INTO source (kind, name) VALUES ('infoblox', 'Infoblox'), ('hirdir', 'hirdir');
INSERT INTO range_entry (source_id, prefix, site, expires, updated_by) SELECT o.id, set_masklen('198.18.0.0'::inet + (i % 11) * 256, 24 + i % 5)::cidr, 'S1', CASE WHEN i % 3 > 0 THEN current_date + i % 4 END, CASE WHEN i % 4 > 0 THEN (SELECT min(id) FROM account) + i % 2 END
	FROM generate_series(1, 23) i, source o WHERE o.kind IN ('csv', 'infoblox') ON CONFLICT DO NOTHING;
INSERT INTO watch_range (prefix, class, owner, reason, expires) SELECT set_masklen('203.0.113.0'::inet + i, 32)::cidr, 'watched', 'Example', 'Ticket ' || i % 4, CASE WHEN i % 3 > 0 THEN current_date + i % 4 END FROM generate_series(1, 23) i;
INSERT INTO published_server (name, protocol, public_address, public_port, server_address, server_port, site_id, valid, source) SELECT 'Server ' || i % 4, 6, '203.0.113.0'::inet + i % 5 * 9, i, '198.18.0.0'::inet + i % 7 * 9, 443,
	CASE WHEN i % 3 > 0 THEN (SELECT min(id) FROM site) + i % 3 END, tstzrange(now() - i % 4 * interval '1 day', NULL), (ARRAY['flo', 'csv'])[1 + i % 2] FROM generate_series(1, 23) i;
INSERT INTO host_name (address, name, looked_up_at) SELECT '198.18.0.0'::inet + i * 9, CASE WHEN i % 5 > 0 THEN (ARRAY['pc-2', 'pc-10', 'pc-02'])[1 + i % 3] || '.example.com' END, date_trunc('day', now()) + '0.54208 s' - i % 4 * interval '1 day' FROM generate_series(1, 20) i;
INSERT INTO given_name (address, name, source, updated_at) SELECT '198.18.0.0'::inet + i * 9, (ARRAY['pc-1', 'pc-10', 'srv'])[1 + i % 3] || '.example.com', (ARRAY['flo', 'csv'])[1 + i % 2], date_trunc('day', now()) + '0.520475 s' - i % 4 * interval '1 day' FROM generate_series(15, 38) i;
INSERT INTO conflict (kind, object, field, winner_source, winner_value, loser_source, loser_value, first_at) SELECT 'range', '198.18.' || i % 5 || '.0/24', 'field ' || i, 'csv', CASE WHEN i % 3 > 0 THEN 'S' || i % 4 END, 'Infoblox', repeat('S' || i % 3, 400), now() - i % 4 * interval '1 day' FROM generate_series(1, 23) i;
INSERT INTO account (sign_in, name, role, password_hash, last_sign_in) SELECT 'person' || i, 'Person ' || i % 4, (ARRAY['admin', 'operator', 'read-only'])[1 + i % 3], '!', CASE WHEN i % 3 > 0 THEN now() - i % 4 * interval '1 day' END FROM generate_series(1, 20) i;
INSERT INTO dashboard (name, owner_id, shared, content, opened_at) SELECT 'Board ' || i % 4, (SELECT min(id) FROM account) + i % 3, i % 2 = 0, '{"panels": []}', CASE WHEN i % 3 > 0 THEN now() - i % 4 * interval '1 day' END FROM generate_series(1, 23) i;
INSERT INTO dashboard (name, key, shared, content) SELECT 'Built in ' || i, 'key' || i, true, '{"panels": []}' FROM generate_series(1, 3) i`

// TestPagesInEachOrder: one long page has the values in order, and one page after the other gives its rows, for each list and each order.
func TestPagesInEachOrder(t *testing.T) {
	b := newBench(t)
	for _, sql := range strings.Split(alike, ";\n") {
		if _, err := b.db.Exec(b.ctx, sql); err != nil {
			t.Fatalf("%.60s: %v", sql, err)
		}
	}
	for list, s := range b.sets() {
		_, sorts := s.about()
		orders := []string{""}
		for _, name := range sorts {
			orders = append(orders, name, "-"+name)
		}
		if len(sorts) == 0 {
			continue
		}
		for _, o := range orders {
			whole, rows, _ := s.ids(b, Filter{Order: o, Limit: 1000})
			if len(whole) < 20 {
				t.Fatalf("%s has %d rows", list, len(whole))
			}
			inWords := []string{"listInterfaces by role", "listSites by kind"} // TestWordsInTurn has these
			if name := strings.TrimPrefix(o, "-"); name != "" && !slices.Contains(inWords, list+" by "+name) {
				asSorted(b, list+" by "+o, name, rows)
			}
			for _, size := range []int{1, 7} {
				var got []int64
				f := Filter{Order: o, Limit: size}
				for range len(whole) + 1 {
					ids, _, next := s.ids(b, f)
					if got = append(got, ids...); next == "" {
						break
					}
					if len(next) > 5000 {
						t.Errorf("%s by %q: the cursor has %d characters, and the contract allows 5000", list, o, len(next))
					}
					f.Cursor = next
				}
				if !slices.Equal(got, whole) {
					t.Errorf("%s by %q in pages of %d gives\n%v, want\n%v", list, o, size, got, whole)
				}
			}
		}
	}
}

// asSorted sorts the values that a person sees once more, those that are not there last, and compares.
func asSorted(b *bench, what, column string, rows []map[string]any) {
	b.t.Helper()
	by := natural("w")
	if column == "prefix" || strings.HasSuffix(column, "address") {
		by = "w::inet"
	}
	if strings.Contains(what, " by -") {
		by += " DESC"
	}
	seen := make([]*string, len(rows))
	for i, r := range rows {
		v := r[column]
		if ref, ok := v.(map[string]any); ok {
			v = ref["name"]
		}
		if router, ok := r["router"].(map[string]any); ok && column == "name" && r["role"] != nil {
			v = fmt.Sprint(router["name"], " ", v) // interfaces stand by router
		}
		if column == "shared" { // the words of the page Dashboards
			v = map[any]string{true: "Shared", false: "Personal"}[v]
			if r["builtin"] == true {
				v = "Comes with flo"
			}
		}
		if v != nil {
			seen[i] = new(fmt.Sprint(v))
			if at, err := time.Parse(time.RFC3339, *seen[i]); err == nil { // PostgreSQL leaves out the zeros at the end of a fraction
				*seen[i] = at.UTC().Format("2006-01-02T15:04:05.000000Z")
			}
		}
	}
	want, err := list[*string](b.ctx, b.db, "SELECT coalesce(to_jsonb(w), 'null') FROM unnest($1::text[]) WITH ORDINALITY AS l (w, n) ORDER BY "+by+" NULLS LAST, n", seen)
	must(b.t, err)
	if !reflect.DeepEqual(seen, want) {
		got, _ := json.Marshal(seen)
		right, _ := json.Marshal(want)
		b.t.Errorf("%s stand\n%s, want\n%s", what, got, right)
	}
}

// TestWordsInTurn: the pages sort roles and kinds of sites by the names of web/src/lib/admin/words.ts. SQL does not know the names, so it
// has a list in their order. Each value of the contract has its place there.
func TestWordsInTurn(t *testing.T) {
	b := newBench(t)
	raw, err := os.ReadFile("../../web/src/lib/admin/words.ts")
	must(t, err)
	var doc struct {
		Components struct {
			Schemas struct {
				InterfaceRole struct{ Enum []string }
				SiteInput     struct {
					Properties struct{ Kind struct{ Enum []string } }
				}
			}
		}
	}
	must(t, json.Unmarshal(contract.OpenAPI, &doc))
	entry := regexp.MustCompile(`'?([a-z-]+)'?(?:: \{|,)\s+name: '(.+)'`)
	for _, x := range []struct {
		list, column, sql string
		known             []string
	}{
		{"ROLES", "x.role", b.Interfaces.sorts["role"], doc.Components.Schemas.InterfaceRole.Enum},
		{"SITE_KINDS", "x.kind", b.Sites.sorts["kind"], doc.Components.Schemas.SiteInput.Properties.Kind.Enum},
	} {
		text := regexp.MustCompile(`(?s)export const ` + x.list + `:.*?\n[}\]]`).FindString(string(raw))
		var values, names []string
		for _, m := range entry.FindAllStringSubmatch(text, -1) {
			values, names = append(values, m[1]), append(names, m[2])
		}
		if !slices.Equal(slices.Sorted(slices.Values(values)), slices.Sorted(slices.Values(x.known))) {
			t.Errorf("%s in words.ts has %q, and the contract %q", x.list, values, x.known)
		}
		turn, err := listOfTexts(b, "SELECT to_jsonb(v) FROM unnest($1::text[], $2::text[]) AS l (v, name) ORDER BY "+natural("name"), values, names)
		must(t, err)
		if want := inTurn(x.column, turn...); x.sql != want {
			t.Errorf("sorted by their names, %s is\n%s, and the SQL has\n%s", x.list, want, x.sql)
		}
	}
}

// TestPagesWhileRowsChange: rows come and go between two pages, before the place where they meet and at it. No other row is left out or
// given twice.
func TestPagesWhileRowsChange(t *testing.T) {
	b := newBench(t)
	add := func(name string, from string) {
		_, err := b.db.Exec(b.ctx, `INSERT INTO published_server (name, protocol, public_address, public_port, server_address, server_port, valid, source)
			VALUES ($1, 6, '203.0.113.1', 443, '198.18.0.1', 443, tstzrange($2::timestamptz, NULL), 'flo')`, name, from)
		must(t, err)
	}
	names := func(f Filter) (out []string, next string) {
		p, err := b.PublishedServers.List(b.ctx, b.admin, f)
		must(t, err)
		for _, x := range p.Items {
			out = append(out, x.Name)
		}
		return out, p.Next
	}
	for _, x := range []struct{ order, first, rest string }{
		{"name", "s1 S2 s3", "S3 s4 S10 s20"}, // s3 and S3 are the same word: the older one stands first
		{"-name", "s20 S10 s4", "s3 S3 S2 s1"},
	} {
		_, err := b.db.Exec(b.ctx, "DELETE FROM published_server")
		must(t, err)
		for _, name := range []string{"s20", "S2", "s1", "s3", "S3", "S10", "s4"} {
			add(name, "2026-12-01")
		}
		first, next := names(Filter{Order: x.order, Limit: 3})
		last := first[len(first)-1]
		_, err = b.db.Exec(b.ctx, "DELETE FROM published_server WHERE name = ANY($1)", []string{first[0], last})
		must(t, err)
		add(first[1]+"a", "2026-12-01") // it belongs to the first page
		rest, _ := names(Filter{Order: x.order, Cursor: next})
		if strings.Join(first, " ") != x.first || strings.Join(rest, " ") != x.rest {
			t.Errorf("by %s: %q and then %q, want %q and %q", x.order, first, rest, x.first, x.rest)
		}
	}
}

// TestCursors: one of another order is refused, one that somebody made up too, and one of an older flo works.
func TestCursors(t *testing.T) {
	b := newBench(t)
	for i := range 5 {
		b.site(fmt.Sprintf("S%d", i))
	}
	page := func(order, cursor string) (*Page[apitypes.Site], error) {
		return b.Sites.List(b.ctx, b.admin, Filter{Order: order, Cursor: cursor, Limit: 2})
	}
	one, err := page("routers", "")
	must(t, err)
	for _, other := range []string{"", "-routers", "code"} {
		_, err := page(other, one.Next)
		b.wants(err, "invalid")
	}
	two, err := page("routers", one.Next)
	must(t, err)
	if two.Total != 5 || len(two.Items) != 2 || two.Items[0].Code != "S2" {
		t.Errorf("the second page: %+v", two)
	}
	text := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	for _, bad := range []string{"x", text("7"), text("null"), text("{}"), text(`["S1"]`), text(`["S1","x"]`), text(`{"key":"many","id":7,"order":"routers"}`), text(`{"key":"\u0000","id":7,"order":"routers"}`),
		text(`{"key":"99999999999999999999","id":7,"order":"routers"}`)} {
		_, err := page("routers", bad)
		b.wants(err, "invalid")
	}
	id := one.Items[1].Id
	older, err := page("", text(fmt.Sprintf(`["S1","%d"]`, id)))
	must(t, err)
	if older.Total != 5 || older.Items[0].Code != "S2" {
		t.Errorf("after a cursor of an older flo: %+v", older)
	}
}
