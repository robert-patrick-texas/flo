package api

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

type anyList = listOf[map[string]any]

// inPages reads a list in pages of two.
func (b *bench) inPages(who person, path string) (out []map[string]any) {
	b.t.Helper()
	next := ""
	for range 100 {
		l := made[anyList](b, who, "GET", path+"&limit=2"+next, nil)
		out = append(out, l.Items...)
		if l.Next == "" {
			return out
		}
		next = "&cursor=" + url.QueryEscape(l.Next)
	}
	b.t.Fatalf("%s has no end", path)
	return nil
}

// column gives one value of each row as text, such as the name of a Ref.
func column(rows []map[string]any, name string) (out []string) {
	for _, r := range rows {
		v := r[name]
		if ref, ok := v.(map[string]any); ok {
			v = ref["name"]
		}
		raw, _ := json.Marshal(v)
		out = append(out, strings.Trim(string(raw), `"`))
	}
	return out
}

// watches makes a watched range of each prefix. The reasons are Ticket 20, Ticket 11 and so on.
func (w *world) watches(prefixes ...string) {
	w.t.Helper()
	for i, p := range prefixes {
		_, _, err := w.store.Watched.Create(w.t.Context(), w.actor(w.operator), apitypes.WatchRangeInput{Prefix: p, Class: "watched", Owner: "Example", Reason: "Ticket " + text(int64(20-i*9)), Confirm: true, Enabled: true}, false)
		must(w.t, err)
	}
}

// TestEachOrderOfEachList: every value of the contract gives an answer, its pages are the whole list, and no list ignores it.
func TestEachOrderOfEachList(t *testing.T) {
	w := newWorld(t)
	w.watches("203.0.113.9/32", "203.0.113.64/27", "203.0.113.10/32")
	w.carry(usual...)
	w.names(map[string]string{"198.18.1.10": "pc-10.example.com", "198.18.1.9": "pc-9.example.com"}, map[string]string{"198.18.2.10": "srv.example.com", "203.0.113.9": "partner.example.net"})
	id := func(r map[string]any) string {
		return strings.Join(column([]map[string]any{r}, "id"), "") + strings.Join(column([]map[string]any{r}, "prefix"), "")
	}
	for _, r := range w.routes {
		up := map[string]string{} // the rows by each column, the smallest first
		for _, order := range r.Orders {
			path := r.Path
			ask := path + "?state=on&order=" + order
			if path == "/range-entries" || path == "/conflicts" || path == "/published-servers" || path == "/host-names" {
				ask = path + "?order=" + order
			}
			whole := made[anyList](w.bench, w.admin, "GET", ask, nil)
			got := w.inPages(w.admin, ask)
			if !slices.EqualFunc(got, whole.Items, func(a, b map[string]any) bool { return id(a) == id(b) }) || int64(len(got)) != whole.Total {
				t.Errorf("%s in pages gives %d rows, want %d in the same order", ask, len(got), whole.Total)
			}
			by, down := strings.CutPrefix(order, "-")
			shown, rows := column(got, by), fmt.Sprint(column(got, "id"), column(got, "prefix"))
			switch {
			case slices.Contains(shown, "null") || len(slices.Compact(slices.Sorted(slices.Values(shown)))) < 2: // nothing to tell them apart
			case !down:
				up[by] = rows
			case up[by] == rows:
				t.Errorf("%s gives the same rows as without the -: %v", ask, shown)
			}
		}
	}
}

// TestSortedByFigures: these columns are not in the settings database, or not as the person sees them.
func TestSortedByFigures(t *testing.T) {
	w := newWorld(t)
	made[apitypes.RangeEntry](w.bench, w.admin, "POST", "/range-entries", apitypes.RangeEntryInput{Prefix: "203.0.113.64/27", Scope: "internet"})
	w.watches("203.0.113.64/27", "198.18.3.0/24")
	w.old()
	w.carry(usual...)
	r := made[apitypes.Router](w.bench, w.admin, "GET", "/routers/"+text(w.router["S01"]), nil)
	made[apitypes.Router](w.bench, w.admin, "PUT", "/routers/"+text(r.Id)+"?revision="+text(r.Revision), apitypes.RouterInput{Name: r.Name, Address: r.Address, SiteId: r.SiteId, InterfacesFrom: "router"})
	for _, x := range []struct {
		who                person
		path, column, want string
	}{
		{w.reader, "/interfaces?order=traffic", "bytes_day", "1200 1000 500 0 0 0"},
		{w.reader, "/interfaces?order=-bytes_day", "bytes_day", "1200 1000 500 0 0 0"},
		{w.reader, "/interfaces?order=bytes_day", "bytes_day", "0 0 0 500 1000 1200"},
		{w.reader, "/interfaces?order=-counted_day", "counted_day", "1 1 0 null null null"},
		{w.reader, "/routers?state=all&order=state", "name", "DC1-r01 S02-r01 S01-r01"},
		{w.reader, "/routers?state=all&order=-state", "name", "S01-r01 DC1-r01 S02-r01"},
		{w.reader, "/routers?state=all&order=-name&trouble=true", "name", "S02-r01"},
		{w.reader, "/ranges?order=-prefix", "prefix", "203.0.113.64/27 198.18.3.0/24 198.18.2.0/24 198.18.1.128/25 198.18.1.0/24"},
		{w.reader, "/ranges?order=-site", "site", "S02 S01 S01 Outside DC1"},
		{w.reader, "/ranges?order=organization", "organization", "Field operations Field operations Field operations Field operations null"},
		{w.reader, "/ranges?order=-organization", "organization", "Field operations Field operations Field operations Field operations null"},
		{w.reader, "/ranges?order=bytes_day", "bytes_day", "0 0 300 1500 1700"},
		{w.reader, "/ranges?order=-bytes_day", "bytes_day", "1700 1500 300 0 0"},
		{w.operator, "/ranges?order=-class", "prefix", "203.0.113.64/27 198.18.3.0/24 198.18.1.0/24 198.18.1.128/25 198.18.2.0/24"},
		// nothing tells a read-only account that somebody watches 198.18.3.0/24, not even its place
		{w.reader, "/ranges?order=-class", "prefix", "203.0.113.64/27 198.18.1.0/24 198.18.1.128/25 198.18.2.0/24 198.18.3.0/24"},
	} {
		if got := strings.Join(column(w.inPages(x.who, x.path), x.column), " "); got != x.want {
			t.Errorf("%s: %s, want %s", x.path, got, x.want)
		}
	}
	next := made[anyList](w.bench, w.reader, "GET", "/routers?state=all&order=state&limit=1", nil).Next
	for _, other := range []string{"order=-state", "order=name", "trouble=true"} {
		w.wants(w.reader, "GET", "/routers?state=all&limit=1&"+other+"&cursor="+next, nil, 400, "invalid")
	}
}

// TestAListWithoutThatOrder: a list that has no order, or not this one, says so in plain words. It is no fault of flo.
func TestAListWithoutThatOrder(t *testing.T) {
	b := newBench(t)
	for _, path := range []string{"/labels?order=name", "/groups?order=-name", "/sites?order=nonsense"} {
		b.wants(b.admin, "GET", path, nil, 400, "invalid")
	}
}

// TestWatchedRangesInOrder: by a column of the settings database and by the records of the week, and one look is one line in the audit.
func TestWatchedRangesInOrder(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	w.watches("203.0.113.9/32", "203.0.113.64/27", "203.0.113.10/32")
	for order, want := range map[string]string{"-prefix": "203.0.113.64/27 203.0.113.10/32 203.0.113.9/32", "reason": "203.0.113.10/32 203.0.113.64/27 203.0.113.9/32"} {
		if got := strings.Join(column(w.inPages(w.operator, "/watch-ranges?order="+order), "prefix"), " "); got != want {
			t.Errorf("by %s: %s, want %s", order, got, want)
		}
	}
	lines := func() (n int) {
		must(t, w.db.QueryRow(t.Context(), "SELECT count(*) FROM audit WHERE kind = 'watch' AND action = 'viewed'").Scan(&n))
		return n
	}
	before := lines()
	eventually(t, "the records of the week", func() bool {
		return strings.Join(column(made[anyList](w.bench, w.operator, "GET", "/watch-ranges?order=-contacts_week", nil).Items, "contacts_week"), " ") == "1 0 0"
	})
	if n := lines() - before; n != 1 {
		t.Errorf("%d lines in the audit, want 1", n)
	}
	_, err := w.db.Exec(t.Context(), "INSERT INTO watch_range (prefix, class, owner, reason) SELECT set_masklen('2001:db8::'::inet + i, 128)::cidr, 'watched', 'Example', 'Ticket' FROM generate_series(1, $1::integer) i", maxSorted)
	must(t, err)
	before = lines()
	w.wants(w.operator, "GET", "/watch-ranges?order=contacts_week", nil, 422, "not_possible")
	if n := lines() - before; n != 0 {
		t.Errorf("a look that flo refused has %d lines in the audit", n)
	}
}

// TestStatesInOrder: the contract says it, disabled ones last whatever their state is.
func TestStatesInOrder(t *testing.T) {
	list := []apitypes.Router{}
	for _, state := range []apitypes.RouterHealthState{"unknown", "silent", "reporting", "never"} {
		list = append(list, apitypes.Router{Enabled: false, Health: apitypes.RouterHealth{State: state}}, apitypes.Router{Enabled: true, Health: apitypes.RouterHealth{State: state}})
	}
	sortBy(list, func(r apitypes.Router) *float64 { return stateRank(&r) }, false)
	for i, want := range []apitypes.RouterHealthState{"never", "reporting", "silent", "unknown"} {
		if !list[i].Enabled || list[i].Health.State != want || list[i+4].Enabled {
			t.Errorf("at %d stands %q, want %q", i, list[i].Health.State, want)
		}
	}
}

// TestTooManyToSortByFigures: flo says so at once, and sorts them by any other column.
func TestTooManyToSortByFigures(t *testing.T) {
	w := newWorld(t)
	_, err := w.db.Exec(t.Context(), "INSERT INTO interface (router_id, name) SELECT $1, 'Te0/' || i FROM generate_series(1, $2::integer) i", w.router["S01"], maxSorted)
	must(t, err)
	w.wants(w.reader, "GET", "/interfaces?order=traffic", nil, 422, "not_possible")
	if l := made[anyList](w.bench, w.reader, "GET", "/interfaces?order=traffic&site="+text(w.site["S02"]), nil); l.Total != 2 {
		t.Errorf("one site has %d interfaces", l.Total)
	}
	if l := made[anyList](w.bench, w.reader, "GET", "/interfaces?order=-name&limit=3", nil); l.Total != maxSorted+6 || strings.Join(column(l.Items, "name"), " ") != "Te2 Gi1 Te2" {
		t.Errorf("by name: %d rows, and first %v", l.Total, column(l.Items, "name"))
	}
}
