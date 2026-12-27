package api

import (
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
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

// TestALineIsWhatItsPageShows compares the amount beside each thing with the total that its page asks for, over traffic between
// every pair of a few hosts.
func TestALineIsWhatItsPageShows(t *testing.T) {
	w := newWorld(t)
	made[apitypes.Label](w.bench, w.operator, "POST", "/labels", apitypes.LabelInput{Name: "Servers", Ranges: []string{"198.18.3.0/28", "198.18.2.64/26", "203.0.113.0/28"}, Enabled: true})
	made[apitypes.RangeEntry](w.bench, w.admin, "POST", "/range-entries", apitypes.RangeEntryInput{Prefix: "198.18.2.64/26", Organization: "ops"})
	w.old()
	hosts := []string{"198.18.1.10", "198.18.1.200", "198.18.2.5", "198.18.2.70", "198.18.3.5", "198.18.3.200", "203.0.113.9", "198.18.200.9", "198.51.100.7"}
	var flows []flow
	for i, src := range hosts {
		for j, dst := range hosts {
			if i != j {
				flows = append(flows, flow{src, dst, []string{"S01 hosts", "S02 hosts", "DC1 hosts"}[(i+j)%3], 443, uint64(1000 + 97*i + 13*j)})
			}
		}
	}
	w.carry(flows...)
	total := func(field, id string) *float64 {
		a := made[model.Answer](w.bench, w.reader, "POST", "/query", model.Query{View: "counted", Kind: "total", Time: yesterday, Selection: []model.Term{{Field: field, Values: []string{id}}}})
		return model.Both(a.Total)
	}
	same := func(field string, id int64, name string, beside *float64) {
		t.Helper()
		page := total(field, text(id))
		if page == nil {
			t.Fatalf("the page of %s %s has no total", field, name)
		}
		is(t, field+" "+name, beside, *page)
	}
	for _, x := range made[listOf[apitypes.Label]](w.bench, w.reader, "GET", "/labels", nil).Items {
		same("label", x.Id, x.Name, x.BytesDay)
	}
	for _, x := range made[listOf[apitypes.Organization]](w.bench, w.reader, "GET", "/organizations", nil).Items {
		same("organization", x.Id, x.Code, x.BytesDay)
	}
	for _, x := range made[listOf[apitypes.Range]](w.bench, w.reader, "GET", "/ranges", nil).Items {
		same("range", x.Number, x.Prefix, x.BytesDay)
	}
	all := *model.Both(made[model.Answer](w.bench, w.reader, "POST", "/query", model.Query{View: "counted", Kind: "total", Time: yesterday}).Total)
	for _, x := range made[listOf[apitypes.Group]](w.bench, w.reader, "GET", "/groups", nil).Items {
		is(t, "group "+x.Name, x.ShareDay, *total("group", text(x.Id))/all)
	}
}
