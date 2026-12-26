package category

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

const at = 1_798_279_200_000 // 2026-12-26 10:00:00 UTC

const teams = 1301 // the number of a provider's list

var (
	user   = ranges.End{Facts: model.Facts{Range: 1001, Site: 101, Scope: model.ScopePrivate, Class: model.ClassInternal}, Label: 7}
	server = ranges.End{Facts: model.Facts{Range: teams, Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassInternet}, Provider: teams}
	other  = ranges.End{Facts: model.Facts{Range: model.RangeInternet, Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassExtranet}}
)

// record goes from a host in S01 to an outside address.
func record(protocol uint8, src, dst uint16) model.Record {
	return model.Record{Start: at, End: at + 60_000, Src: netip.MustParseAddr("198.18.1.9"), Dst: netip.MustParseAddr("203.0.113.9"), Protocol: protocol, SrcPort: src, DstPort: dst}
}

func with(r model.Record, change func(*model.Record)) model.Record {
	change(&r)
	return r
}

func ports(from, to uint16) []model.PortRange { return []model.PortRange{{From: from, To: to}} }

func prefix(texts ...string) (out []netip.Prefix) {
	for _, t := range texts {
		out = append(out, netip.MustParsePrefix(t))
	}
	return out
}

var groups = []model.Group{
	{ID: 100, Name: "Enterprise", Includes: model.Members{Enterprise: true}},
	{ID: 101, Name: "Business", Includes: model.Members{Classes: model.ClassExtranet, Providers: []uint32{teams}}},
	{ID: 102, Name: "Internet other", Rest: true, Excludes: model.Members{Groups: []uint32{100, 101}}},
	{ID: 103, Name: "Site without a label", Includes: model.Members{Sites: []uint32{101}}, Excludes: model.Members{Labels: []uint32{7}}},
	{ID: 104, Name: "A range", Disabled: true, Includes: model.Members{Prefixes: prefix("203.0.113.0/28")}},
}

// Each kind of test, once where it holds and once where it does not.
func TestRule(t *testing.T) {
	https := record(6, 50000, 443)
	media := record(17, 50000, 3478)
	for _, c := range []struct {
		name string
		rule model.Rule
		r    model.Record
		dst  ranges.End
		want bool
	}{
		{"DSCP", model.Rule{DSCP: []uint8{46, 34}}, with(https, func(r *model.Record) { r.DSCP = 34 }), server, true},
		{"DSCP 0", model.Rule{DSCP: []uint8{0}}, https, server, true},
		{"another DSCP", model.Rule{DSCP: []uint8{46, 34}}, https, server, false},
		{"protocol and port", model.Rule{Protocols: []uint8{6, 17}, Ports: ports(443, 443)}, https, server, true},
		{"another protocol", model.Rule{Protocols: []uint8{17}, Ports: ports(443, 443)}, https, server, false},
		{"the port of the source", model.Rule{Ports: ports(49_999, 50_000)}, https, server, true},
		{"another port", model.Rule{Ports: ports(444, 445)}, https, server, false},
		{"an ICMP type is no port", model.Rule{Ports: ports(2048, 2048)}, record(1, 0, 2048), server, false},
		{"port and list at one end", model.Rule{Protocols: []uint8{17}, Ports: ports(3478, 3481), Providers: []uint32{teams}}, media, server, true},
		{"a user's own port 3478", model.Rule{Protocols: []uint8{17}, Ports: ports(3478, 3481), Providers: []uint32{teams}}, record(17, 3478, 443), server, false},
		{"another list", model.Rule{Providers: []uint32{1302}}, media, server, false},
		{"an address", model.Rule{Prefixes: prefix("192.0.2.0/24", "203.0.113.8/29")}, https, server, true},
		{"another address", model.Rule{Prefixes: prefix("203.0.113.16/29")}, https, server, false},
		{"a label", model.Rule{Labels: []uint32{7}}, https, server, true},
		{"another label", model.Rule{Labels: []uint32{8}}, https, server, false},
		{"a site", model.Rule{Sites: []uint32{101}}, https, server, true},
		{"a site and a port at the other end", model.Rule{Sites: []uint32{101}, Ports: ports(443, 443)}, https, server, false},
		{"a class", model.Rule{Classes: model.ClassExtranet}, https, other, true},
		{"another class", model.Rule{Classes: model.ClassExtranet}, https, server, false},
		{"the name that the router gave", model.Rule{RouterApps: []string{"ms-teams-media"}}, with(https, func(r *model.Record) { r.App = "ms-teams-media" }), server, true},
		{"another name", model.Rule{RouterApps: []string{"ms-teams-media"}}, https, server, false},
		{"a group", model.Rule{Groups: []uint32{101}}, https, other, true},
		{"a group by its list", model.Rule{Groups: []uint32{101}}, https, server, true},
		{"the rest: neither end", model.Rule{Groups: []uint32{102}}, https, server, false},
		{"the rest", model.Rule{Groups: []uint32{102}}, https, ranges.End{Facts: model.Facts{Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassInternet}}, true},
		{"what a group leaves out", model.Rule{Groups: []uint32{103}}, https, server, false},
		{"a disabled group still holds", model.Rule{Groups: []uint32{104}}, https, server, true},
	} {
		c.rule.Number = 501
		made, err := New(&model.Settings{Groups: groups, Categories: []model.Category{{ID: 101, Rules: []model.Rule{c.rule}}}})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		id, rule := made.Category(&c.r, &user, &c.dst)
		if (id == 101 && rule == 501) != c.want {
			t.Errorf("%s: category %d by rule %d, want a match: %t", c.name, id, rule, c.want)
		}
		if !c.want && (id != model.Unclassified || rule != model.RuleNone) {
			t.Errorf("%s: category %d by rule %d, want the fixed numbers", c.name, id, rule)
		}
		// The way back is another record, and the same rule holds for it.
		back := with(c.r, func(r *model.Record) {
			r.Src, r.Dst, r.SrcPort, r.DstPort = r.Dst, r.Src, r.DstPort, r.SrcPort
		})
		if again, _ := made.Category(&back, &c.dst, &user); again != id {
			t.Errorf("%s: %d on the way back, and %d before", c.name, again, id)
		}
	}
}

func TestTheFirstRuleWins(t *testing.T) {
	s := &model.Settings{Categories: []model.Category{
		{ID: 103, Disabled: true, Rules: []model.Rule{{Number: 500, Protocols: []uint8{17}}}},
		{ID: 102, Rules: []model.Rule{{Number: 501, DSCP: []uint8{46}}, {Number: 502, Ports: ports(3478, 3481), Providers: []uint32{teams}}}},
		{ID: 101, Rules: []model.Rule{{Number: 503, Providers: []uint32{teams}}}},
	}}
	c, err := New(s)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		r    model.Record
		id   uint16
		rule uint32
	}{
		{record(17, 50000, 3478), 102, 502},
		{with(record(17, 50000, 3478), func(r *model.Record) { r.DSCP = 46 }), 102, 501},
		{record(17, 50000, 443), 101, 503},
	} {
		if id, rule := c.Category(&x.r, &user, &server); id != x.id || rule != x.rule {
			t.Errorf("category %d by rule %d, want %d by %d", id, rule, x.id, x.rule)
		}
	}
}

func TestTags(t *testing.T) {
	rules := []model.Rule{{Number: 501, Ports: ports(443, 443)}}
	before, start, end := time.UnixMilli(at-1), time.UnixMilli(at), time.UnixMilli(at+1)
	c, err := New(&model.Settings{Tags: []model.Tag{
		{ID: 109, Rules: rules}, {ID: 101, Rules: rules, Disabled: true}, {ID: 102, Rules: rules, Deleted: true},
		{ID: 103, Rules: rules, From: &start, To: &end}, {ID: 104, Rules: rules, From: &end}, {ID: 105, Rules: rules, To: &start}, {ID: 106, Rules: rules, From: &before},
		{ID: 107, Rules: []model.Rule{{Number: 502, Ports: ports(80, 80)}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	r := record(6, 50000, 443)
	if got := c.Tags(&r, &user, &server); !slices.Equal(got, []uint32{101, 103, 106, 109}) {
		t.Errorf("tags %v", got)
	}
	r.DstPort = 22
	if got := c.Tags(&r, &user, &server); got != nil {
		t.Errorf("tags %v for a flow that no rule matches", got)
	}
}

// Groups in groups are worked out for every record, so their depth and their number have a limit.
func TestGroupsInGroupsHaveALimit(t *testing.T) {
	chain := func(levels, wide int) (out []model.Group) {
		for i := range levels * wide {
			var below []uint32
			for j := range wide {
				if i >= wide {
					below = append(below, uint32(100+(i/wide-1)*wide+j))
				}
			}
			g := model.Group{ID: uint32(100 + i), Name: fmt.Sprint("level ", i/wide)}
			if g.Includes.Groups = below; i/wide%2 == 0 {
				g.Includes.Groups, g.Excludes.Groups = nil, below
			}
			out = append(out, g)
		}
		return out
	}
	for _, c := range []struct {
		levels, wide int
		want         string
	}{
		{10, 1, ""}, {11, 1, "10 levels"}, {8, 2, ""}, {10, 2, "1000 groups"}, {2, 50, ""}, {3, 50, "1000 groups"},
	} {
		_, err := New(&model.Settings{Groups: chain(c.levels, c.wide)})
		if (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%d levels of %d groups: %v, want %q", c.levels, c.wide, err, c.want)
		}
	}
}

func TestSettingsThatAreNotComplete(t *testing.T) {
	for want, s := range map[string]*model.Settings{
		"contains itself":    {Groups: []model.Group{{ID: 100, Name: "A", Includes: model.Members{Groups: []uint32{101}}}, {ID: 101, Name: "B", Excludes: model.Members{Groups: []uint32{100}}}}},
		"names the group 9":  {Groups: []model.Group{{ID: 100, Name: "A", Includes: model.Members{Groups: []uint32{9}}}}},
		"tests the group 9":  {Tags: []model.Tag{{ID: 1, Rules: []model.Rule{{Number: 1, Groups: []uint32{9}}}}}},
		"tests nothing":      {Categories: []model.Category{{ID: 1, Rules: []model.Rule{{Number: 1, Ports: []model.PortRange{}}}}}},
		"the highest is 63":  {Categories: []model.Category{{ID: 1, Rules: []model.Rule{{Number: 1, DSCP: []uint8{64}}}}}},
		"has no number":      {Tags: []model.Tag{{ID: 1, Rules: []model.Rule{{DSCP: []uint8{1}}}}}},
		"the category Voice": {Categories: []model.Category{{ID: 1, Name: "Voice", Rules: []model.Rule{{Number: 1}}}}},
	} {
		if _, err := New(s); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v", want, err)
		}
	}
}
