package settings

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func TestLabels(t *testing.T) {
	b := newBench(t)
	l := b.label("Contractors", "198.18.1.128/26", "2001:db8:42:7::/64", "198.18.2.10-198.18.2.13")
	want := []string{"198.18.1.128/26", "198.18.2.10/31", "198.18.2.12/31", "2001:db8:42:7::/64"}
	if !slices.Equal(l.Ranges, want) || l.Slug != "contractors" {
		t.Errorf("the label is %+v", l)
	}
	s := b.published()
	for _, p := range want {
		if r := rangeOf(s, p); r == nil || r.Label != uint32(l.Id) {
			t.Errorf("%s has the label %+v", p, r)
		}
	}
	_, _, err := b.Labels.Create(b.ctx, b.operator, apitypes.LabelInput{Name: "Voice", Ranges: []string{"198.18.1.128/26", "192.0.2.5/25"}, Enabled: true}, false)
	b.wants(err, "invalid")
	if !strings.Contains(err.Error(), "Did you mean 192.0.2.0/25?") {
		t.Errorf("the message is %v", err)
	}
	_, _, err = b.Labels.Create(b.ctx, b.operator, apitypes.LabelInput{Name: "Voice", Ranges: []string{"198.18.1.128/26"}, Enabled: true}, false)
	b.wants(err, "taken")
	_, _, err = b.Labels.Create(b.ctx, b.operator, apitypes.LabelInput{Name: "CONTRACTORS!", Enabled: true}, false)
	b.wants(err, "taken") // a search could not tell the two apart
	// A disabled label is passed over, and its ranges stay reserved.
	outer := b.label("Partners", "198.18.1.0/24")
	_, _, err = b.Labels.Update(b.ctx, b.operator, l.Id, l.Revision, apitypes.LabelInput{Name: l.Name, Ranges: l.Ranges}, false)
	must(t, err)
	if got := rangeOf(b.published(), "198.18.1.128/26").Label; got != uint32(outer.Id) {
		t.Errorf("the label around it is %d, and %d applies", outer.Id, got)
	}
	_, _, err = b.Labels.Create(b.ctx, b.operator, apitypes.LabelInput{Name: "Voice", Ranges: []string{"198.18.1.128/26"}, Enabled: true}, false)
	b.wants(err, "taken")
	must(t, b.Labels.Delete(b.ctx, b.admin, l.Id, 2))
	b.label("Contractors", "198.18.1.128/26")
}

func TestGroups(t *testing.T) {
	b := newBench(t)
	l := b.label("Partners", "203.0.113.0/26")
	in := apitypes.GroupInput{Name: "Partner lines", Includes: apitypes.GroupMembers{Labels: []int64{l.Id}, Classes: []string{"extranet"}, Prefixes: []string{"203.0.113.64/27"}}, Enabled: true}
	g, _, err := b.Groups.Create(b.ctx, b.operator, in, false)
	must(t, err)
	s := b.published()
	got := s.Groups[len(s.Groups)-1]
	if got.ID != uint32(g.Id) || got.Includes.Classes != model.ClassExtranet || got.Includes.Labels[0] != uint32(l.Id) || rangeOf(s, "203.0.113.64/27") == nil || got.Order <= s.Groups[0].Order {
		t.Errorf("the published group is %+v", got)
	}
	b.wants(b.Labels.Delete(b.ctx, b.admin, l.Id, l.Revision), "in_use")
	id := func(slug string) int64 {
		return int64(s.Groups[slices.IndexFunc(s.Groups, func(g model.Group) bool { return g.Slug == slug })].ID)
	}
	business := id("internet-business")
	// Partner lines holds Internet business, which then cannot hold Partner lines, also not through another one.
	in.Includes.Groups = []int64{business}
	_, _, err = b.Groups.Update(b.ctx, b.operator, g.Id, g.Revision, in, false)
	must(t, err)
	_, _, err = b.Groups.Update(b.ctx, b.operator, business, 1, apitypes.GroupInput{Name: "Internet business", Excludes: apitypes.GroupMembers{Groups: []int64{g.Id}}, Enabled: true}, false)
	b.wants(err, "not_possible")
	_, _, err = b.Groups.Update(b.ctx, b.operator, g.Id, 2, apitypes.GroupInput{Name: "x", Includes: apitypes.GroupMembers{Groups: []int64{g.Id}}, Enabled: true}, false)
	b.wants(err, "not_possible")
	for _, slug := range []string{"internet", "internet-other"} {
		_, _, err = b.Groups.Update(b.ctx, b.admin, id(slug), 1, apitypes.GroupInput{Name: "Internet"}, false)
		b.wants(err, "not_possible")
	}
	b.wants(b.Groups.Delete(b.ctx, b.admin, id("enterprise"), 1), "in_use")
	err = b.Groups.Delete(b.ctx, b.admin, id("internet"), 1)
	b.wants(err, "not_possible")
	if strings.Contains(err.Error(), "Disable") {
		t.Errorf("a calculated group cannot be disabled, and the answer is %v", err)
	}
	in.Includes = apitypes.GroupMembers{Classes: []string{"watched"}, Sites: []int64{999}}
	_, _, err = b.Groups.Create(b.ctx, b.operator, in, false)
	b.wants(err, "invalid")
	if !strings.Contains(err.Error(), "includes.classes.0") || !strings.Contains(err.Error(), "includes.sites") {
		t.Errorf("the message is %v", err)
	}
}

// The number of a rule says what was tested. It stays while the test stays, and is never given to another test.
func TestTheNumbersOfRules(t *testing.T) {
	b := newBench(t)
	dscp := func(d int64) apitypes.RuleTests { return apitypes.RuleTests{Dscp: []int64{d}} }
	in := apitypes.CategoryInput{Name: "Example", Rules: []apitypes.RuleTests{dscp(1), dscp(2), dscp(3)}, Enabled: true}
	c, _, err := b.Categories.Create(b.ctx, b.operator, in, false)
	must(t, err)
	rulesNow := func() map[uint8]uint32 {
		s, out := b.published(), map[uint8]uint32{}
		for _, r := range s.Categories[slices.IndexFunc(s.Categories, func(x model.Category) bool { return int64(x.ID) == c.Id })].Rules {
			out[r.DSCP[0]] = r.Number
		}
		return out
	}
	before := rulesNow()
	in.Rules = []apitypes.RuleTests{dscp(3), dscp(4), dscp(1)}
	c, _, err = b.Categories.Update(b.ctx, b.operator, c.Id, c.Revision, in, false)
	must(t, err)
	after := rulesNow()
	if len(after) != 3 || after[1] != before[1] || after[3] != before[3] || slices.Contains([]uint32{before[1], before[2], before[3]}, after[4]) {
		t.Errorf("before %v, after %v", before, after)
	}
	if c.Place != 12 || c.Changed || c.Shipped {
		t.Errorf("the category is %+v", c)
	}
	must(t, b.Categories.Delete(b.ctx, b.admin, c.Id, c.Revision))
	s := b.published()
	i := slices.IndexFunc(s.Categories, func(x model.Category) bool { return int64(x.ID) == c.Id })
	if i < 0 || !s.Categories[i].Disabled || len(s.Categories[i].Rules) != 0 || s.Categories[i].Name != "Example (deleted)" {
		t.Error("stored flows carry the number of the category, and its name is gone")
	}
}

func TestShippedCategories(t *testing.T) {
	b := newBench(t)
	page, err := b.Categories.List(b.ctx, b.readOnly, Filter{Find: "voice"})
	must(t, err)
	v := page.Items[0]
	in := apitypes.CategoryInput{Name: v.Name, Slot: v.Slot, Enabled: true, Rules: append(slices.Clone(v.Rules), apitypes.RuleTests{Protocols: []int64{17}, Ports: []string{"3478-3481"}})}
	v2, _, err := b.Categories.Update(b.ctx, b.operator, v.Id, v.Revision, in, false)
	must(t, err)
	if !v2.Changed {
		t.Error("nothing says that the rules differ from the shipped ones")
	}
	v3, _, err := b.ResetCategory(b.ctx, b.operator, v.Id)
	must(t, err)
	if v3.Changed || len(v3.Rules) != 1 {
		t.Errorf("after the reset: %+v", v3)
	}
	in.Slot = 1
	_, _, err = b.Categories.Update(b.ctx, b.operator, v.Id, v3.Revision, in, false)
	b.wants(err, "taken") // Microsoft 365 has this color
	for name, r := range map[string]apitypes.RuleTests{"no test": {}, "a port alone": {Ports: []string{"443"}}, "a bad port": {Protocols: []int64{6}, Ports: []string{"70000"}}, "a group": {Groups: []int64{100}},
		"a threat": {Classes: []string{"threat"}}, "a bad range": {Prefixes: []string{"192.0.2.1/24"}}, "no such label": {Labels: []int64{999}}} {
		in.Slot, in.Rules = v.Slot, []apitypes.RuleTests{r}
		if _, _, err = b.Categories.Update(b.ctx, b.operator, v.Id, v3.Revision, in, false); codeOf(err) != "invalid" {
			t.Errorf("%s: %v", name, err)
		}
	}
	all, err := b.Categories.List(b.ctx, b.readOnly, Filter{})
	must(t, err)
	var ids []int64
	for _, c := range all.Items {
		ids = append(ids, c.Id)
	}
	slices.Reverse(ids)
	_, err = b.OrderCategories(b.ctx, b.operator, ids, false)
	must(t, err)
	if s := b.published(); int64(s.Categories[0].ID) != ids[0] || int64(s.Categories[10].ID) != ids[10] {
		t.Error("the published order is another one")
	}
	_, err = b.OrderCategories(b.ctx, b.operator, append(ids[1:], ids[1]), false)
	b.wants(err, "wrong_revision")
}

func TestTags(t *testing.T) {
	b := newBench(t)
	from := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	in := apitypes.TagInput{Name: "Teams unmarked", From: from, To: from.AddDate(0, 0, 1), Enabled: true, Rules: []apitypes.RuleTests{{Protocols: []int64{17}, Ports: []string{"3478-3481"}, Groups: []int64{100}}}}
	g, _, err := b.Tags.Create(b.ctx, b.operator, in, false)
	must(t, err)
	tag := b.published().Tags[0]
	if tag.Slug != "teams-unmarked" || !tag.From.Equal(from) || tag.Rules[0].Ports[0] != (model.PortRange{From: 3478, To: 3481}) || tag.Rules[0].Groups[0] != 100 || tag.Disabled {
		t.Errorf("the published tag is %+v", tag)
	}
	if page, err := b.Tags.List(b.ctx, b.readOnly, Filter{Find: tag.Slug}); err != nil || page.Total != 1 {
		t.Errorf("the short name that flo itself shows finds %d tags (%v)", page.Total, err)
	}
	in.Enabled = false
	_, _, err = b.Tags.Update(b.ctx, b.operator, g.Id, 1, in, false)
	must(t, err)
	if tag = b.published().Tags[0]; !tag.Disabled || len(tag.Rules) != 1 {
		t.Error("a disabled tag still marks flows, and needs its rules")
	}
	must(t, b.Tags.Delete(b.ctx, b.admin, g.Id, 2))
	if tag = b.published().Tags[0]; !tag.Deleted || len(tag.Rules) != 0 {
		t.Errorf("a deleted tag is %+v", tag)
	}
	in.To = from
	_, _, err = b.Tags.Create(b.ctx, b.operator, in, false)
	b.wants(err, "invalid")
}

func TestDisabledThings(t *testing.T) {
	b := newBench(t)
	in := apitypes.LabelInput{Name: "Old", Ranges: []string{"198.18.1.0/24"}, Enabled: true}
	free, _, err := b.Labels.Create(b.ctx, b.operator, in, false)
	must(t, err)
	used := b.label("Used", "198.18.2.0/24")
	_, _, err = b.Groups.Create(b.ctx, b.operator, apitypes.GroupInput{Name: "Holder", Includes: apitypes.GroupMembers{Labels: []int64{used.Id}}, Enabled: true}, false)
	must(t, err)
	for _, l := range []*apitypes.Label{free, used} {
		_, _, err = b.Labels.Update(b.ctx, b.operator, l.Id, 1, apitypes.LabelInput{Name: l.Name, Ranges: l.Ranges}, false)
		must(t, err)
		must(t, b.CountUse(b.ctx, "label", l.Id))
		must(t, b.CountUse(b.ctx, "label", l.Id))
	}
	_, err = b.db.Exec(b.ctx, "UPDATE label SET disabled_at = now() - interval '40 days'")
	must(t, err)
	list, err := b.Disabled(b.ctx, b.admin, "", 30)
	must(t, err)
	if len(list) != 2 || list[0].Uses30Days != 2 || list[0].By != b.operator.Name || len(list[1].UsedBy)+len(list[0].UsedBy) != 1 || list[0].Still == "" {
		t.Fatalf("the report is %+v", list)
	}
	if none, err := b.Disabled(b.ctx, b.admin, "tag", 30); err != nil || len(none) != 0 {
		t.Errorf("%v, %v", none, err)
	}
	in2 := apitypes.DisabledAction{Action: "delete", Kind: "label", OlderThanDays: 30, Reason: "Yearly cleanup"}
	for _, dry := range []bool{true, false} {
		r, err := b.ChangeDisabled(b.ctx, b.admin, in2, dry)
		must(t, err)
		if len(r.Done) != 1 || r.Done[0].Id != free.Id || len(r.Kept) != 1 || r.Kept[0].Id != used.Id {
			t.Errorf("dry %v: %+v", dry, r)
		}
		if gone := b.count("SELECT count(*) FROM label WHERE deleted_at IS NOT NULL"); gone != boolToInt(!dry) {
			t.Errorf("dry %v: %d labels are deleted", dry, gone)
		}
	}
	if b.count("SELECT count(*) FROM audit WHERE action = 'deleted' AND reason = 'Yearly cleanup'") != 1 {
		t.Error("the audit does not say why")
	}
	r, err := b.ChangeDisabled(b.ctx, b.admin, apitypes.DisabledAction{Action: "enable"}, false)
	must(t, err)
	if len(r.Done) != 1 || b.count("SELECT count(*) FROM label WHERE disabled_at IS NULL AND deleted_at IS NULL") != 1 {
		t.Errorf("after enable: %+v", r)
	}
}

// A tag or a category has so many rules: each flow goes through them.
func TestTooManyRules(t *testing.T) {
	b := newBench(t)
	for n, want := range map[int]string{maxRules: "", maxRules + 1: "invalid"} {
		in := apitypes.TagInput{Name: "Many", Enabled: true}
		for i := range n {
			in.Rules = append(in.Rules, apitypes.RuleTests{Protocols: []int64{6}, Ports: []string{strconv.Itoa(1000 + i)}})
		}
		_, _, err := b.Tags.Create(b.ctx, b.operator, in, true)
		b.wants(err, want)
	}
}
