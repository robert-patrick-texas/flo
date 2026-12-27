package query_test

import (
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
	made "github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// TestAWatchMadeByPeople goes the whole way: ranges as people make them in the settings, and what a read-only account then
// sees of each one. It cannot tell a watched range from one like it that nobody watches. The settings use the parser of this
// package, so the test stands outside of it.
func TestAWatchMadeByPeople(t *testing.T) {
	st := made.New(testdb.Postgres(t), made.Options{Directory: t.TempDir(), Keep: func() time.Duration { return 100 * 24 * time.Hour }})
	who, ctx := audit.Actor{Viewer: model.Viewer{Key: "root", Name: "root", Role: model.Admin}}, t.Context()
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, _, err := st.Sites.Create(ctx, who, apitypes.SiteInput{Code: "S01", Name: "Example S01", Kind: "field", Enabled: true}, false)
	ok(err)
	for _, x := range []string{"198.51.100.0/27", "198.51.100.32/27"} {
		_, _, err := st.Entries.Create(ctx, who, apitypes.RangeEntryInput{Prefix: x, Site: "S01", Scope: "registered-internal", Class: "internal", Function: "servers"}, false)
		ok(err)
	}
	_, _, err = st.Labels.Create(ctx, who, apitypes.LabelInput{Name: "Lab", Ranges: []string{"198.51.100.0/27", "198.51.100.32/27"}, Enabled: true}, false)
	ok(err)
	for x, class := range map[string]string{"198.51.100.32/27": "watched", "198.51.100.8/30": "watched", "203.0.113.9/32": "threat", "10.9.0.0/24": "threat"} {
		_, _, err := st.Watched.Create(ctx, who, apitypes.WatchRangeInput{Prefix: x, Class: apitypes.WatchRangeInputClass(class), Owner: "Security desk", Reason: "Ticket 1234", Enabled: true, Confirm: true}, false)
		ok(err)
	}
	q := query.ForTest(t, st.Current(), func(o *query.Options) { o.Settings, o.Directory = st, st })
	for address, want := range map[string][]string{"198.51.100.5": {"198.51.100.0/27", "Lab", "internal"}, "198.51.100.40": {"198.51.100.32/27", "Lab", "internal"}, "198.51.100.9": {"198.51.100.0/27", "Lab", "internal"},
		"203.0.113.9": {"Internet", "", "internet"}, "10.9.0.1": {"Private, in no range", "", "internal"}} {
		a, err := q.ExplainAddress(ctx, query.Reader, netip.MustParseAddr(address))
		if err != nil || !slices.Equal([]string{a.Range.Name, a.Label.Name, a.Class}, want) {
			t.Errorf("%s: range %q, label %q, class %q, want %q. %v", address, a.Range.Name, a.Label.Name, a.Class, want, err)
			continue
		}
		if known := want[0][0] >= '0' && want[0][0] <= '9'; known != slices.Contains(a.Ranges, want[0]) || slices.ContainsFunc(a.Facts, func(f apitypes.Fact) bool { return f.Prefix != want[0] }) {
			t.Errorf("%s: the ranges are %v and the facts %+v", address, a.Ranges, a.Facts)
		}
	}
	for text, found := range map[string]bool{"range:198.51.100.0/27": true, "range:198.51.100.32/27": true, "range:198.51.100.8/30": false, "range:203.0.113.9/32": false, "range:203.0.113.10/32": false} {
		if r, err := q.Parse(ctx, query.Reader, text); err != nil || (len(r.Mistakes) == 0) != found {
			t.Errorf("%s: %+v %v", text, r, err)
		}
	}
}
