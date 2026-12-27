package settings

import (
	"net/netip"
	"slices"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

// A dry run says of space that no range holds what the collector says of it.
func TestADryRunKnowsTheKindsOfAddresses(t *testing.T) {
	b := newBench(t)
	b.site("S01")
	src := b.source("provider", "Lists")
	b.putProvider(src.Id, "Example cloud", "203.0.113.0/24")
	b.entry(apitypes.RangeEntryInput{Prefix: "96.0.0.0/3", Scope: "internet", Class: "internet"})
	b.entry(apitypes.RangeEntryInput{Prefix: "198.18.5.0/25", Scope: "private"})
	wide, inside, list := rangeOf(b.published(), "96.0.0.0/3").Number, rangeOf(b.published(), "198.18.5.0/25").Number, b.published().Providers[0].Number
	table := ranges.TableOf(b.published())
	for prefix, x := range map[string]struct {
		before  uint32
		touched []uint32
		says    string
	}{
		"10.9.0.0/24":     {model.RangeUnassigned, []uint32{model.RangeUnassigned}, "1 new range. 1 range moves to S01."},
		"198.18.5.128/25": {model.RangeUnassigned, []uint32{model.RangeUnassigned}, "1 new range. 1 range moves to S01."},
		// A smaller range begins where this one begins, and takes its site.
		"198.18.5.0/24": {model.RangeUnassigned, []uint32{model.RangeUnassigned, inside}, "1 new range. 2 ranges move to S01."},
		// The space of carriers was private, also inside 96.0.0.0/3. The new range takes the class of that one.
		"100.64.1.0/24":  {model.RangeUnassigned, []uint32{model.RangeUnassigned}, "1 new range. 1 range gets another class. 1 range moves to S01."},
		"96.1.0.0/24":    {wide, []uint32{wide}, "1 new range. 1 range gets another scope. 1 range moves to S01."},
		"203.0.113.0/25": {list, []uint32{list}, "1 new range. 1 range gets another class. 1 range gets another scope. 1 range moves to S01."},
		"192.0.2.0/24":   {model.RangeInternet, []uint32{model.RangeInternet}, "1 new range. 1 range gets another class. 1 range gets another scope. 1 range moves to S01."},
		"239.1.0.0/16":   {model.RangeNone, nil, "1 new range."}, // multicast has no site, whatever an entry says
	} {
		_, p, err := b.Entries.Create(b.ctx, b.admin, apitypes.RangeEntryInput{Prefix: prefix, Site: "S01"}, true)
		must(t, err)
		if e := table.Find(ranges.Last(netip.MustParsePrefix(prefix))); e.Range != x.before || !slices.Equal(p.Ranges, x.touched) {
			t.Errorf("%s: the dry run touches %v, want %v. The collector says %d, want %d", prefix, p.Ranges, x.touched, e.Range, x.before)
		}
		if want := "The range " + prefix + " will be created. " + x.says; p.Summary != want {
			t.Errorf("%s: %q, want %q", prefix, p.Summary, want)
		}
	}
}

// Internet is worked out from the others, also inside another group. A published list is in a group by its number.
func TestADryRunNamesTheGroupsThatARangeLeaves(t *testing.T) {
	b := newBench(t)
	b.site("S01")
	list := b.putProvider(b.source("provider", "Lists").Id, "Example cloud", "203.0.113.0/24")
	groups := b.published().Groups
	internet := groups[slices.IndexFunc(groups, func(g model.Group) bool { return g.Slug == "internet" })]
	for name, members := range map[string]apitypes.GroupMembers{"Outside us": {Groups: []int64{int64(internet.ID)}}, "Cloud": {Providers: []int64{list}}} {
		_, _, err := b.Groups.Create(b.ctx, b.operator, apitypes.GroupInput{Name: name, Includes: members, Enabled: true}, false)
		must(t, err)
	}
	in := apitypes.RangeEntryInput{Prefix: "203.0.113.0/25", Site: "S01", Scope: "private"}
	leaves := func(p *Preview, err error, names ...string) {
		t.Helper()
		must(t, err)
		for i, name := range names {
			names[i] = "203.0.113.0/25 leaves the group " + name + "."
		}
		if !slices.Equal(p.Warnings, names) {
			t.Errorf("the dry run warns of %q, want %q", p.Warnings, names)
		}
	}
	_, p, err := b.Entries.Create(b.ctx, b.admin, in, true)
	leaves(p, err, "Cloud", "Outside us")
	e := b.entry(apitypes.RangeEntryInput{Prefix: "203.0.113.0/25", Class: "extranet"})
	_, p, err = b.Entries.Update(b.ctx, b.admin, e.Id, 1, in, true)
	leaves(p, err, "Cloud", "Internet business", "Outside us") // Internet business holds what is extranet
}
