package ranges

import (
	"math/rand/v2"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

var names = &model.Settings{
	Sites:         []model.Site{{ID: 101, Code: "S01"}, {ID: 102, Code: "S02"}, {ID: 201, Code: "DC1"}},
	Organizations: []model.Organization{{ID: 111, Code: "ops"}, {ID: 112, Code: "it"}, {ID: 113, Code: "partner-a"}},
}

// say makes a row from words such as "site=S01". A word without a value clears the field. "tag.owner=it" is a tag.
func say(source string, rank int, prefix string, words ...string) model.SourceRange {
	r := model.SourceRange{Source: source, Rank: rank, Prefix: netip.MustParsePrefix(prefix)}
	for _, w := range words {
		field, value, _ := strings.Cut(w, "=")
		switch key, isTag := strings.CutPrefix(field, "tag."); {
		case isTag:
			if r.Tags == nil {
				r.Tags = map[string]string{}
			}
			r.Tags[key] = value
		case field == "tags":
			r.Tags = map[string]string{}
		case field == "site":
			r.Site = &value
		case field == "org":
			r.Organization = &value
		case field == "function":
			r.Function = &value
		case field == "overrule":
			r.Overrule = value
		case field == "scope":
			r.Scope = new(model.Scope)
			_ = r.Scope.UnmarshalText([]byte(value))
		case field == "class":
			r.Class = new(model.Class)
			if err := r.Class.UnmarshalText([]byte(value)); err != nil {
				panic(err)
			}
		default:
			panic(w)
		}
	}
	return r
}

func ofCSV(prefix string, words ...string) model.SourceRange { return say("CSV", 0, prefix, words...) }
func ofInfoblox(prefix string, words ...string) model.SourceRange {
	return say("Infoblox", 1, prefix, words...)
}

// tellRange writes the facts of a range in the words of say.
func tellRange(r model.Range) string {
	site := map[uint32]string{1: "outside", 2: "unknown", 3: "none", 101: "S01", 102: "S02", 201: "DC1"}[r.Site]
	out := []string{site, r.Scope.String(), r.Class.String()}
	if r.Organization != 0 {
		out = append(out, map[uint32]string{111: "ops", 112: "it", 113: "partner-a"}[r.Organization])
	}
	if r.Function != "" {
		out = append(out, r.Function)
	}
	var tags []string
	for k, v := range r.Tags {
		tags = append(tags, k+"="+v)
	}
	slices.Sort(tags)
	return strings.Join(append(out, tags...), " ")
}

type rows = []model.SourceRange

var mergeCases = []struct {
	name   string
	rows   rows
	prefix string // which range to look at
	want   string
}{
	// Ranking.
	{"field by field", rows{ofInfoblox("192.0.2.0/24", "site=S01", "org=it"), ofCSV("192.0.2.0/24", "org=ops")}, "192.0.2.0/24", "S01 registered-internal internal ops"},
	{"the smallest range wins, whatever its source", rows{ofCSV("192.0.2.0/24", "site=S01"), ofInfoblox("192.0.2.64/26", "site=S02")}, "192.0.2.64/26", "S02 registered-internal internal"},
	{"blank falls to the range around it", rows{ofCSV("192.0.2.0/24", "site=S01", "org=ops"), ofInfoblox("192.0.2.64/26", "function=voice")}, "192.0.2.64/26", "S01 registered-internal internal ops voice"},
	{"none clears for lower sources and inside", rows{ofCSV("192.0.2.0/24", "site=S01", "org="), ofInfoblox("192.0.2.0/24", "org=it"), ofInfoblox("192.0.2.64/26", "function=voice")}, "192.0.2.64/26", "S01 registered-internal internal voice"},
	{"tags are fields for each key", rows{ofCSV("192.0.2.0/24", "site=S01", "tag.owner=facilities"), ofInfoblox("192.0.2.0/24", "tag.owner=it", "tag.floor=2")}, "192.0.2.0/24", "S01 registered-internal internal floor=2 owner=facilities"},
	{"none in place of the tags", rows{ofCSV("192.0.2.0/24", "site=S01", "tag.a=1"), ofCSV("192.0.2.64/26", "tags"), ofInfoblox("192.0.2.64/26", "tag.b=1")}, "192.0.2.64/26", "S01 registered-internal internal"},
	{"a site that flo does not have", rows{ofCSV("192.0.2.0/24", "site=S77"), ofInfoblox("192.0.2.0/24", "site=s02")}, "192.0.2.0/24", "S02 registered-internal internal"},

	// Overruling.
	{"fields: only what the row fills", rows{ofCSV("192.0.2.0/24", "site=S01", "overrule=fields"), ofInfoblox("192.0.2.64/26", "site=S02", "org=it", "tag.owner=it")}, "192.0.2.64/26", "S01 registered-internal internal it owner=it"},
	{"all: blank stays blank", rows{ofCSV("192.0.2.0/24", "site=DC1", "function=restricted", "overrule=all"), ofInfoblox("192.0.2.64/26", "site=S02", "org=it", "tag.owner=it")}, "192.0.2.64/26", "DC1 registered-internal internal restricted"},
	{"all: the same range too", rows{ofCSV("192.0.2.0/24", "site=DC1", "overrule=all"), ofInfoblox("192.0.2.0/24", "org=it", "tag.owner=it")}, "192.0.2.0/24", "DC1 registered-internal internal"},
	{"all: not from the range around it, but for the scope", rows{ofCSV("192.0.2.0/24", "site=S01", "org=ops", "scope=registered-no-nat"), ofCSV("192.0.2.64/26", "site=DC1", "overrule=all")}, "192.0.2.64/26", "DC1 registered-no-nat internal"},
	{"an exception of the same source", rows{ofCSV("192.0.2.0/24", "site=DC1", "overrule=all"), ofCSV("192.0.2.64/26", "site=S01"), ofInfoblox("192.0.2.64/27", "site=S02")}, "192.0.2.64/26", "S01 registered-internal internal"},
	{"inside the exception", rows{ofCSV("192.0.2.0/24", "site=DC1", "overrule=all"), ofCSV("192.0.2.64/26", "site=S01"), ofInfoblox("192.0.2.64/27", "site=S02")}, "192.0.2.64/27", "S01 registered-internal internal"},

	// Watched and threat.
	{"a class is added to threat", rows{ofCSV("203.0.113.0/24", "class=threat"), ofCSV("203.0.113.64/27", "class=extranet")}, "203.0.113.64/27", "outside internet threat;extranet"},
	{"a watched row beside a CSV row", rows{ofCSV("203.0.113.0/24", "class=extranet", "org=partner-a"), ofCSV("203.0.113.0/24", "class=watched")}, "203.0.113.0/24", "outside internet watched;extranet partner-a"},
	{"overrule does not hide it", rows{ofCSV("192.0.2.0/24", "site=S01", "class=internal", "overrule=all"), ofInfoblox("192.0.2.64/32", "class=threat")}, "192.0.2.64/32", "S01 registered-internal threat;internal"},
	{"none for the range itself clears it", rows{ofCSV("203.0.113.64/32", "class="), ofInfoblox("203.0.113.64/32", "class=threat")}, "203.0.113.64/32", "outside internet internet"},
	{"none of a lower source does not", rows{ofCSV("203.0.113.0/24", "class=threat"), ofInfoblox("203.0.113.64/32", "class=")}, "203.0.113.64/32", "outside internet threat;internet"},
	{"none of the same source inside does", rows{ofCSV("203.0.113.0/24", "class=threat"), ofCSV("203.0.113.64/32", "class=")}, "203.0.113.64/32", "outside internet internet"},
	{"none of a masked row does", rows{ofCSV("192.0.2.0/24", "site=DC1", "overrule=all"), ofInfoblox("192.0.2.64/26", "class="), say("hirdir", 2, "192.0.2.64/26", "class=threat")}, "192.0.2.64/26", "DC1 registered-internal internal"},
	{"none and a watched row of equal rank", rows{ofCSV("203.0.113.0/24", "class="), ofCSV("203.0.113.0/24", "class=watched")}, "203.0.113.0/24", "outside internet watched;internet"},

	// The scope where nobody says one. It decides what the role firewall counts.
	{"private space", rows{ofCSV("198.18.1.0/24", "class=extranet")}, "198.18.1.0/24", "unknown private extranet"},
	{"a partner's private range behind a VPN", rows{ofCSV("198.18.1.0/24", "scope=internet", "site=S01"), ofCSV("198.18.1.64/26", "function=voice")}, "198.18.1.64/26", "outside internet internet voice"},
	{"only a mark for a label", rows{ofCSV("203.0.113.0/28")}, "203.0.113.0/28", "outside internet internet"},
	{"a mark inside an enterprise range", rows{ofCSV("192.0.2.0/24", "class=internal", "org=ops"), ofCSV("192.0.2.8/29")}, "192.0.2.8/29", "unknown registered-internal internal ops"},
	{"a partner on site", rows{ofCSV("192.0.2.0/24", "class=internal", "org=ops"), ofCSV("192.0.2.8/29", "class=extranet")}, "192.0.2.8/29", "unknown registered-internal extranet ops"},
	{"an organization alone can be a partner's", rows{ofCSV("203.0.113.0/24", "org=partner-a")}, "203.0.113.0/24", "outside internet internet partner-a"},
	{"a note on a network outside", rows{ofCSV("203.0.113.0/24", "tag.note=cdn", "function=public-dns")}, "203.0.113.0/24", "outside internet internet public-dns note=cdn"},
	{"a partner outside", rows{ofCSV("203.0.113.64/27", "class=extranet", "org=partner-a")}, "203.0.113.64/27", "outside internet extranet partner-a"},
	{"a threat with a reason", rows{ofCSV("203.0.113.200/32", "class=threat", "tag.reason=ticket")}, "203.0.113.200/32", "outside internet threat;internet reason=ticket"},
	{"a site inside a partner's range", rows{ofCSV("203.0.113.0/24", "class=extranet"), ofCSV("203.0.113.8/29", "site=S01", "class=internal")}, "203.0.113.8/29", "S01 registered-internal internal"},
	{"a site inside a range for all of the Internet", rows{ofCSV("0.0.0.0/0", "scope=internet"), ofCSV("198.18.1.0/24", "site=S01")}, "198.18.1.0/24", "S01 private internal"},
	{"a site that flo does not have is still a site", rows{ofInfoblox("192.0.2.0/24", "site=S77")}, "192.0.2.0/24", "unknown registered-internal internal"},
	{"the same inside a range for all of the Internet", rows{ofCSV("0.0.0.0/0", "scope=internet"), ofInfoblox("192.0.2.0/24", "site=S77")}, "192.0.2.0/24", "unknown registered-internal internal"},
	{"a mark on private space inside a range for all of the Internet", rows{ofCSV("0.0.0.0/0", "scope=internet"), ofCSV("198.18.1.0/24")}, "198.18.1.0/24", "unknown private internal"},
	{"a site cleared on purpose", rows{ofCSV("203.0.113.0/24", "site="), ofInfoblox("203.0.113.0/24", "site=S01")}, "203.0.113.0/24", "outside internet internet"},
	{"a site cleared inside an enterprise range", rows{ofCSV("192.0.2.0/24", "site=S01"), ofCSV("192.0.2.64/26", "site=")}, "192.0.2.64/26", "unknown registered-internal internal"},
	{"all: a masked site does not make a partner one of the enterprise", rows{ofCSV("203.0.113.0/24", "class=extranet", "overrule=all"), ofInfoblox("203.0.113.64/26", "site=S01")}, "203.0.113.64/26", "outside internet extranet"},
	{"all: nor for the same range", rows{ofCSV("203.0.113.0/24", "class=extranet", "overrule=all"), ofInfoblox("203.0.113.0/24", "site=S01")}, "203.0.113.0/24", "outside internet extranet"},
	{"fields: a site does not undo the scope", rows{ofCSV("198.18.240.0/20", "scope=internet", "overrule=fields"), ofInfoblox("198.18.241.0/24", "site=S01")}, "198.18.241.0/24", "outside internet internet"},
	{"fields: nor with a scope of its own", rows{ofCSV("198.18.240.0/20", "scope=internet", "overrule=fields"), ofInfoblox("198.18.241.0/24", "site=S01", "scope=private")}, "198.18.241.0/24", "outside internet internet"},
	{"multicast", rows{ofCSV("ff05::/16", "site=S01", "scope=private")}, "ff05::/16", "none none internal"},
	{"the word none for a scope", rows{ofCSV("192.0.2.0/24", "site=S01", "scope=registered-no-nat"), ofCSV("192.0.2.64/26", "scope=none")}, "192.0.2.64/26", "S01 registered-internal internal"},
	{"a global range of IPv6", rows{ofCSV("2001:db8:1::/48", "site=S01")}, "2001:db8:1::/48", "S01 registered-no-nat internal"},
	{"a source says that the firewall translates it", rows{ofInfoblox("2001:db8:1::/48", "site=S01", "scope=registered-internal"), ofCSV("2001:db8:1::/48", "site=S02")}, "2001:db8:1::/48", "S02 registered-internal internal"},
	{"inside such a range", rows{ofCSV("2001:db8:1::/48", "site=S01", "scope=registered-internal"), ofCSV("2001:db8:1:7::/64", "site=S02")}, "2001:db8:1:7::/64", "S02 registered-internal internal"},
	{"a local range of IPv6 is private", rows{ofCSV("fd00:db8::/48", "site=S01")}, "fd00:db8::/48", "S01 private internal"},
	{"a global range of IPv6 that nobody calls the enterprise's", rows{ofCSV("2001:db8:1::/48", "org=partner-a")}, "2001:db8:1::/48", "outside internet internet partner-a"},
	{"the same without a site", rows{ofCSV("192.0.2.0/24", "scope=registered-no-nat"), ofCSV("192.0.2.64/26", "scope=none")}, "192.0.2.64/26", "unknown registered-internal internal"},
}

func TestMergeRanges(t *testing.T) {
	for _, c := range mergeCases {
		got, _, err := MergeRanges(c.rows, names)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		i := slices.IndexFunc(got, func(r model.Range) bool { return r.Prefix.String() == c.prefix })
		if i < 0 {
			t.Errorf("%s: no range %s", c.name, c.prefix)
		} else if s := tellRange(got[i]); s != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, s, c.want)
		}
	}
	if _, _, err := MergeRanges(rows{{Source: "CSV"}}, names); err == nil {
		t.Error("a row without a prefix was taken")
	}
}

// A class that a source gave is told from the usual one: the class of an interface replaces only the second.
func TestClassGiven(t *testing.T) {
	got, _, err := MergeRanges(rows{ofCSV("192.0.2.0/24", "site=S01"), ofCSV("192.0.2.8/29", "class=internal"), ofCSV("192.0.2.16/29", "class=threat")}, names)
	if err != nil {
		t.Fatal(err)
	}
	ended := time.Now()
	for i := range got {
		got[i].Number = uint32(1000 + i)
	}
	got = append(got, model.Range{Number: 1099, Prefix: netip.MustParsePrefix("192.0.2.12/30"), Ended: &ended})
	Finish(got, nil)
	for _, r := range got {
		if want := netip.MustParsePrefix("192.0.2.8/29").Contains(r.Prefix.Addr()); r.ClassGiven != want {
			t.Errorf("%s: a source gave its class %s: %v, want %v", r.Prefix, r.Class, r.ClassGiven, want)
		}
	}
}

func TestConflicts(t *testing.T) {
	_, got, err := MergeRanges(rows{
		ofCSV("192.0.2.0/24", "site=S01", "org=ops", "overrule=fields"), ofInfoblox("192.0.2.0/24", "site=S01", "org=it"),
		ofInfoblox("192.0.2.64/26", "site=S02"),
		ofCSV("198.18.0.0/24", "function=restricted", "overrule=all"), ofInfoblox("198.18.0.8/29", "function=laboratory", "tag.owner=it"),
		ofCSV("203.0.113.1/32", "class="), ofInfoblox("203.0.113.1/32", "class=threat"),
		ofCSV("203.0.113.2/32", "site=S77"),
		ofCSV("198.18.1.0/24", "site=DC1", "overrule=all"), ofInfoblox("198.18.1.8/29", "site=SECRET-LAB", "org=secret-team"),
		ofCSV("198.18.2.0/24", "function=voice"), ofInfoblox("198.18.2.0/24", "function=watched"),
	}, names)
	if err != nil {
		t.Fatal(err)
	}
	prefix := netip.MustParsePrefix
	want := []model.RangeConflict{
		{Prefix: prefix("192.0.2.0/24"), Field: "organization", Winner: "CSV", WinnerValue: "ops", Loser: "Infoblox", LoserValue: "it"},
		{Prefix: prefix("192.0.2.64/26"), Field: "site", Winner: "CSV", WinnerValue: "S01", Loser: "Infoblox", LoserValue: "S02"},
		{Prefix: prefix("198.18.0.8/29"), Field: "function", Winner: "CSV", WinnerValue: "restricted", Loser: "Infoblox", LoserValue: "laboratory", Masked: true},
		{Prefix: prefix("198.18.0.8/29"), Field: "tag:owner", Winner: "CSV", Loser: "Infoblox", LoserValue: "it", Masked: true},
		{Prefix: prefix("198.18.1.8/29"), Field: "site", Winner: "CSV", WinnerValue: "DC1", Loser: "Infoblox", LoserValue: "SECRET-LAB", Masked: true},
		{Prefix: prefix("198.18.1.8/29"), Field: "organization", Winner: "CSV", Loser: "Infoblox", LoserValue: "secret-team", Masked: true},
		{Prefix: prefix("198.18.2.0/24"), Field: "function", Winner: "CSV", WinnerValue: "voice", Loser: "Infoblox", LoserValue: "watched"},
		{Prefix: prefix("203.0.113.1/32"), Field: "class", Winner: "CSV", Loser: "Infoblox", LoserValue: "threat", Masked: true},
		{Prefix: prefix("203.0.113.2/32"), Field: "site", Winner: "flo", Loser: "CSV", LoserValue: "S77"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%v\nwant\n%v", got, want)
	}
}

// A second, slow calculation of one field for one address, straight from the rules of addresses.md.
func slowly(all rows, a netip.Addr, field string) string {
	var in rows
	for _, r := range all {
		if r.Prefix.Contains(a) && !slices.ContainsFunc(all, func(by model.SourceRange) bool {
			fills := slices.ContainsFunc(fields(&by), func(s said) bool { return s.field == field })
			return by.Rank < r.Rank && Holds(by.Prefix, r.Prefix) && (by.Overrule == "all" || by.Overrule == "fields" && fills)
		}) {
			in = append(in, r)
		}
	}
	slices.SortFunc(in, func(a, b model.SourceRange) int {
		if a.Prefix.Bits() != b.Prefix.Bits() {
			return b.Prefix.Bits() - a.Prefix.Bits()
		}
		return a.Rank - b.Rank
	})
	for _, r := range in {
		for _, s := range fields(&r) {
			if s.field == field {
				return s.value
			}
		}
		if r.Overrule == "all" {
			return ""
		}
	}
	return ""
}

func TestMergeAgainstTheSlowWay(t *testing.T) {
	for seed := range uint64(3000) {
		rnd := rand.New(rand.NewPCG(seed, 1))
		var all rows
		used := map[string]bool{}
		for range 1 + rnd.IntN(12) {
			bits := 26 + rnd.IntN(7)
			p := netip.PrefixFrom(netip.AddrFrom4([4]byte{198, 18, 0, byte(rnd.IntN(64))}), bits).Masked()
			rank := rnd.IntN(3)
			if id := p.String() + string(rune('0'+rank)); used[id] {
				continue
			} else {
				used[id] = true
			}
			var words []string
			for _, w := range []string{"function=a", "function=b", "function=", "org=ops", "org=it"} {
				if rnd.IntN(4) == 0 {
					words = append(words, w)
				}
			}
			if rnd.IntN(4) == 0 {
				words = append(words, []string{"overrule=all", "overrule=fields"}[rnd.IntN(2)])
			}
			all = append(all, say([]string{"CSV", "Infoblox", "hirdir"}[rank], rank, p.String(), words...))
		}
		merged, _, err := MergeRanges(all, names)
		if err != nil {
			t.Fatal(err)
		}
		for i := range byte(64) {
			a := netip.AddrFrom4([4]byte{198, 18, 0, i})
			var got model.Range
			for _, r := range merged { // the larger ones come first
				if r.Prefix.Contains(a) {
					got = r
				}
			}
			wantOrg := map[string]uint32{"": 0, "ops": 111, "it": 112}[slowly(all, a, fieldOrganization)]
			if want := slowly(all, a, fieldFunction); got.Function != want || got.Organization != wantOrg {
				t.Fatalf("seed %d, %s: function %q and organization %d, want %q and %d\n%v", seed, a, got.Function, got.Organization, want, wantOrg, all)
			}
		}
	}
}
