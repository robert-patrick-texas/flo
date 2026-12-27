package settings

import (
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Around gives the same as Covering for each range of a page, and does not read a large table for each one.
func TestAround(t *testing.T) {
	b := newBench(t)
	for _, p := range []string{"198.18.0.0/15", "198.18.1.0/24", "198.18.1.64/26", "198.18.2.0/24", "2001:db8::/32", "2001:db8:42::/48"} {
		b.entry(apitypes.RangeEntryInput{Prefix: p})
	}
	_, _, err := b.Watched.Create(b.ctx, b.operator, threat("203.0.113.9/32"), false)
	must(t, err)
	_, err = b.db.Exec(b.ctx, "INSERT INTO range_entry (source_id, prefix) SELECT (SELECT min(id) FROM source), ('10.' || i / 65536 || '.' || i / 256 % 256 || '.' || i % 256)::inet::cidr FROM generate_series(0, 99999) i")
	must(t, err)
	list := []netip.Prefix{}
	for _, p := range []string{"198.18.1.64/26", "198.18.2.0/24", "2001:db8:42::/48", "203.0.113.9/32"} {
		list = append(list, netip.MustParsePrefix(p))
	}
	for i := range 996 {
		list = append(list, netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 0, byte(i / 256), byte(i)}), 32))
	}
	begin := time.Now()
	got, err := b.Around(b.ctx, list)
	must(t, err)
	if took := time.Since(begin); took > 5*time.Second {
		t.Errorf("a page of 1,000 ranges took %s", took)
	}
	names := []string{}
	for _, r := range got {
		if r.Prefix.Addr().As16()[12] != 10 || r.Prefix.Addr().Is6() {
			names = append(names, r.Prefix.String())
		}
	}
	slices.Sort(names)
	if want := []string{"198.18.0.0/15", "198.18.1.0/24", "198.18.1.64/26", "198.18.2.0/24", "2001:db8:42::/48", "2001:db8::/32", "203.0.113.9/32"}; !slices.Equal(names, want) || len(got) != len(want)+996 {
		t.Errorf("%d rows, among them %v", len(got), names)
	}
}

// A group made of watched ranges cannot be saved today. One from an older copy, or from the database itself, is not there for a
// read-only account, and neither is a view with it, however deep it stands.
func TestAViewWithAGroupOfWatchedRanges(t *testing.T) {
	v := viewsOf(next{&model.Settings{Groups: []model.Group{{ID: 100, Name: "Bad places", Slug: "bad", Includes: model.Members{Classes: model.ClassThreat}},
		{ID: 101, Name: "Places", Slug: "places", Includes: model.Members{Groups: []uint32{100}}}, {ID: 102, Name: "Partners", Slug: "partners", Includes: model.Members{Classes: model.ClassExtranet}}}}})
	for search, want := range map[string]bool{"group:bad": true, "far.group:places": true, "group:partners": false} {
		if v.restricted(search, nil) != want {
			t.Errorf("%s: %v", search, !want)
		}
	}
	for id, want := range map[string]bool{"100": true, "101": true, "102": false} {
		if v.restricted("", []apitypes.Term{{Field: "group", Values: []string{id}}}) != want || v.tells(map[string]any{"kind": "group", "id": id}) != want {
			t.Errorf("group %s: %v", id, !want)
		}
	}
}
