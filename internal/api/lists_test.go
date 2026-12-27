package api

import (
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// usual is the traffic of most tests: 1,000 bytes from S01 to DC1 with 300 of a contractor, 500 back, and 200 to the Internet.
var usual = []flow{{"198.18.1.10", "198.18.3.5", "S01 hosts", 443, 700}, {"198.18.1.200", "198.18.3.5", "S01 hosts", 443, 300}, {"198.18.1.10", "198.18.3.5", "DC1 wan", 443, 700}, {"198.18.1.200", "198.18.3.5", "DC1 wan", 443, 300},
	{"198.18.3.5", "198.18.1.10", "DC1 hosts", 50000, 500}, {"198.18.1.10", "203.0.113.9", "S01 hosts", 443, 200}}

func is(t *testing.T, what string, got *float64, want float64) {
	t.Helper()
	if got == nil || *got < want-1e-9 || *got > want+1e-9 {
		if got == nil {
			t.Errorf("%s is not known, want %g", what, want)
			return
		}
		t.Errorf("%s is %g, want %g", what, *got, want)
	}
}

// TestTheAmountsOfALine: what stands beside a label, an organization, a range or an interface is what its page shows: a flow
// counts once for each thing that holds an end of it.
func TestTheAmountsOfALine(t *testing.T) {
	w := newWorld(t)
	w.old()
	w.carry(usual...)
	const all = 1700.0
	is(t, "the label", made[apitypes.Label](w.bench, w.reader, "GET", "/labels/"+text(w.label), nil).BytesDay, 300)
	for _, x := range made[listOf[apitypes.Organization]](w.bench, w.reader, "GET", "/organizations", nil).Items { // the parent holds the child
		is(t, x.Name, x.BytesDay, 1700)
		is(t, x.Name+" as a share", x.ShareDay, 1)
	}
	want := map[string]float64{"198.18.1.0/24": 1700, "198.18.1.128/25": 300, "198.18.3.0/24": 1500, "198.18.2.0/24": 0}
	ranges := made[listOf[apitypes.Range]](w.bench, w.reader, "GET", "/ranges", nil)
	if len(ranges.Items) != len(want) {
		t.Errorf("%d ranges, want %d", len(ranges.Items), len(want))
	}
	for _, x := range ranges.Items {
		is(t, x.Prefix, x.BytesDay, want[x.Prefix])
		if x.Sources["site"] != "CSV and edits in flo" || x.Site.Id == "" {
			t.Errorf("%s: the site %+v comes from %v", x.Prefix, x.Site, x.Sources)
		}
	}
	if quiet := made[listOf[apitypes.Range]](w.bench, w.reader, "GET", "/ranges?quiet=true", nil); quiet.Total != 1 || quiet.Items[0].Prefix != "198.18.2.0/24" {
		t.Errorf("without traffic: %+v", quiet.Items)
	}
	for _, x := range made[listOf[apitypes.Interface]](w.bench, w.reader, "GET", "/interfaces?order=traffic", nil).Items {
		name := x.Site.Name + " " + string(x.Role)
		arrived := map[string]float64{"S01 hosts": 1200, "DC1 wan": 1000, "DC1 hosts": 500}[name]
		is(t, name, x.BytesDay, arrived)
		if arrived > 0 {
			is(t, name+" counted", x.CountedDay, map[bool]float64{true: 1, false: 0}[x.Role == "hosts"])
		}
	}
	shares := map[string]*float64{}
	for _, x := range made[listOf[apitypes.Group]](w.bench, w.reader, "GET", "/groups", nil).Items {
		shares[x.Slug] = x.ShareDay
	}
	is(t, "Enterprise", shares["enterprise"], 1500/all)
	is(t, "Internet", shares["internet"], 200/all)
	sum := 0.0
	for _, x := range made[listOf[apitypes.Category]](w.bench, w.reader, "GET", "/categories?limit=1000", nil).Items {
		if x.ShareDay == nil {
			t.Fatalf("the share of %s is not known", x.Name)
		}
		sum += *x.ShareDay
	}
	if sum <= 0 || sum > 1+1e-9 {
		t.Errorf("the shares of the applications add up to %g", sum)
	}
}

// TestAWatchedRangeInTheList: a read-only account learns of it in no way, not even by an amount that is missing.
func TestAWatchedRangeInTheList(t *testing.T) {
	w := newWorld(t)
	made[apitypes.RangeEntry](w.bench, w.admin, "POST", "/range-entries", apitypes.RangeEntryInput{Prefix: "203.0.113.64/27", Scope: "internet", Organization: "ops"})
	w.old()
	for _, p := range []string{"203.0.113.9/32", "203.0.113.64/27", "198.18.1.77/32"} {
		_, _, err := w.store.Watched.Create(t.Context(), w.actor(w.operator), apitypes.WatchRangeInput{Prefix: p, Class: "threat", Owner: "Example", Reason: "Ticket 1234", Confirm: true, Enabled: true}, false)
		must(t, err)
	}
	w.carry(usual...)
	seen := func(who person) map[string]apitypes.Range {
		out := map[string]apitypes.Range{}
		for _, x := range made[listOf[apitypes.Range]](w.bench, who, "GET", "/ranges", nil).Items {
			out[x.Prefix] = x
		}
		return out
	}
	theirs, ours := seen(w.reader), seen(w.operator)
	if _, there := theirs["203.0.113.9/32"]; there || theirs["203.0.113.64/27"].Class != "internet" || theirs["203.0.113.64/27"].Sources["class"] != "" {
		t.Errorf("a reader sees %+v", theirs)
	}
	if x := ours["203.0.113.9/32"]; x.Class != "threat;internet" || x.Sources["class"] != "Watch list" || x.BytesDay != nil || ours["203.0.113.64/27"].Class != "threat;internet" {
		t.Errorf("an operator sees %+v and %+v", x, ours["203.0.113.64/27"])
	}
	for prefix, x := range theirs {
		if x.BytesDay == nil {
			t.Errorf("the amount of %s is missing since another range is watched", prefix)
		}
	}
}
