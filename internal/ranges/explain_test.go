package ranges

import (
	"fmt"
	"math/rand/v2"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func explain(rows []model.SourceRange, address string) string {
	var out []string
	var all *known // every site and organization is one that flo has
	for _, f := range all.explain(rows, netip.MustParseAddr(address)) {
		out = append(out, strings.Join([]string{map[bool]string{true: "+", false: "-"}[f.Won], f.Field, f.Value, f.Prefix, f.Source + ":", f.Why}, " "))
	}
	return strings.Join(out, "\n")
}

// The example of docs/design/addresses.md.
func TestExplain(t *testing.T) {
	all := rows{
		ofCSV("192.0.2.0/24", "tag.owner=facilities"), ofInfoblox("192.0.2.0/24", "site=S01", "tag.owner=it"),
		ofInfoblox("192.0.2.64/26", "function=voice"), ofInfoblox("192.0.2.128/26", "site=S02"),
	}
	want := `+ site S01 192.0.2.0/24 Infoblox: The smallest range with a site
+ function voice 192.0.2.64/26 Infoblox: The smallest range with a function
+ tag:owner facilities 192.0.2.0/24 CSV: The smallest range with this tag
- tag:owner it 192.0.2.0/24 Infoblox: CSV ranks higher for the same range`
	if got := explain(all, "192.0.2.73"); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if got := explain(all, "198.51.100.1"); got != "" {
		t.Errorf("an address in no range: %s", got)
	}
}

func TestExplainAMaskedRange(t *testing.T) {
	all := rows{
		ofCSV("192.0.2.0/24", "site=DC1", "overrule=all"), ofInfoblox("192.0.2.64/26", "function=laboratory"),
		ofCSV("192.0.2.64/28", "site=S01"), ofInfoblox("192.0.2.0/24", "class=threat"),
	}
	masked := "- function laboratory 192.0.2.64/26 Infoblox: CSV overrules it from 192.0.2.0/24"
	want := `+ site S01 192.0.2.64/28 CSV: The smallest range with a site
+ class threat 192.0.2.0/24 Infoblox: A watched or threat range is never overruled
- site DC1 192.0.2.0/24 CSV: The smaller range 192.0.2.64/28 decides
` + masked
	if got := explain(all, "192.0.2.73"); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if got := explain(Unmasked(all), "192.0.2.73"); strings.Contains(got, "laboratory") || !strings.Contains(got, "DC1") {
		t.Errorf("without the masked rows:\n%s", got)
	}
	if got := explain(Unwatched(all), "192.0.2.73"); strings.Contains(got, "class") {
		t.Errorf("for a read-only account:\n%s", got)
	}
	both := Unwatched(rows{ofCSV("203.0.113.0/24", "class=threat;extranet"), ofCSV("203.0.113.0/25", "class=")})
	if *both[0].Class != model.ClassExtranet || both[1].Class == nil {
		t.Errorf("the other classes changed: %v", both)
	}
}

// A threat is in force also where a row masks the rest, so an operator sees it. A read-only account sees nothing of it.
func TestExplainAThreat(t *testing.T) {
	all := rows{
		ofCSV("192.0.2.0/24", "site=DC1", "overrule=all"), ofInfoblox("192.0.2.64/26", "class=threat;extranet", "function=laboratory"),
		ofCSV("203.0.113.200/32", "class=threat", "tag.reason=ticket-1234"),
		ofCSV("203.0.113.64/27", "class=extranet;watched", "org=partner-a", "tag.reason=ticket-1235"),
	}
	for _, c := range []struct{ name, got, want string }{
		{"masked, for an operator", explain(Unmasked(all), "192.0.2.73"), `+ site DC1 192.0.2.0/24 CSV: It overrules smaller ranges
+ class threat 192.0.2.64/26 Infoblox: A watched or threat range is never overruled`},
		{"masked, for a read-only account", explain(Unwatched(Unmasked(all)), "192.0.2.73"), "+ site DC1 192.0.2.0/24 CSV: It overrules smaller ranges"},
		{"a threat alone, for a read-only account", explain(Unwatched(all), "203.0.113.200"), ""},
		{"a watched partner, for a read-only account", explain(Unwatched(all), "203.0.113.70"), `+ class extranet 203.0.113.64/27 CSV: The smallest range with a class
+ organization partner-a 203.0.113.64/27 CSV: The smallest range with an organization`},
	} {
		if c.got != c.want {
			t.Errorf("%s: got\n%s\nwant\n%s", c.name, c.got, c.want)
		}
	}
}

// flo gives the site S02 here, so the page must not say that S77 won.
func TestExplainASiteThatFloDoesNotHave(t *testing.T) {
	all := rows{ofCSV("192.0.2.0/24", "site=S77"), ofInfoblox("192.0.2.0/24", "site=S02")}
	var got []string
	for _, f := range Explain(all, names, netip.MustParseAddr("192.0.2.9")) {
		got = append(got, fmt.Sprint(f.Won, " ", f.Value, ": ", f.Why))
	}
	if want := []string{"true S02: The smallest range with a site", "false S77: flo does not have this site"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestExplainTheScope(t *testing.T) {
	inside := ofInfoblox("198.18.241.0/24", "site=S01")
	for _, c := range []struct {
		name string
		rows rows
		want string
	}{
		{"an outside address has no site", rows{ofCSV("198.18.240.0/20", "scope=internet", "overrule=fields"), inside}, `+ scope internet 198.18.240.0/20 CSV: It overrules smaller ranges
- site S01 198.18.241.0/24 Infoblox: An address with the scope internet has no site`},
		{"a site inside an outside range", rows{ofCSV("198.18.240.0/20", "scope=internet"), inside}, `+ site S01 198.18.241.0/24 Infoblox: The smallest range with a site
- scope internet 198.18.240.0/20 CSV: The smaller range 198.18.241.0/24 decides`},
		{"private space", rows{ofCSV("0.0.0.0/0", "scope=internet"), ofCSV("198.18.241.0/24", "function=voice")}, `+ function voice 198.18.241.0/24 CSV: The smallest range with a function
- scope internet 0.0.0.0/0 CSV: A private address is not on the Internet`},
		{"private space that no range holds", rows{ofCSV("0.0.0.0/0", "scope=internet")}, "- scope internet 0.0.0.0/0 CSV: A private address is not on the Internet"},
	} {
		if got := explain(c.rows, "198.18.241.9"); got != c.want {
			t.Errorf("%s: got\n%s\nwant\n%s", c.name, got, c.want)
		}
	}
}

// What Explain says and what MergeRanges does come from the same rows, so the winners must agree.
func TestExplainAgreesWithMerge(t *testing.T) {
	for _, c := range mergeCases {
		merged, _, err := MergeRanges(c.rows, names)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(merged, func(r model.Range) bool { return r.Prefix.String() == c.prefix })
		facts := Explain(c.rows, names, merged[i].Prefix.Addr())
		won := func(facts []apitypes.Fact) []apitypes.Fact {
			return slices.DeleteFunc(slices.Clone(facts), func(f apitypes.Fact) bool { return !f.Won })
		}
		if open := Explain(Unmasked(c.rows), names, merged[i].Prefix.Addr()); !slices.Equal(won(open), won(facts)) {
			t.Errorf("%s: an operator reads %v, and an admin %v", c.name, open, facts)
		}
		for _, f := range facts {
			if f.Won && f.Field == fieldSite && f.Value != "none" && !strings.HasPrefix(tellRange(merged[i]), strings.ToUpper(f.Value)+" ") {
				t.Errorf("%s: explained the site %q, merged %q", c.name, f.Value, tellRange(merged[i]))
			}
			if f.Won && f.Field == fieldScope && f.Value != "none" && merged[i].Scope != model.ScopeNone && f.Value != merged[i].Scope.String() {
				t.Errorf("%s: explained the scope %q, merged %q", c.name, f.Value, merged[i].Scope)
			}
			if f.Won && f.Field == fieldFunction && f.Value != "none" && f.Value != merged[i].Function {
				t.Errorf("%s: explained %q, merged %q", c.name, f.Value, merged[i].Function)
			}
			if f.Won && f.Field == fieldClass && f.Value != "none" && !strings.Contains(merged[i].Class.String(), f.Value) {
				t.Errorf("%s: explained %q, merged %q", c.name, f.Value, merged[i].Class)
			}
		}
	}
}

// The same for rows at random, and an operator reads the same winners as an admin.
func TestExplainAgreesWithMergeAtRandom(t *testing.T) {
	won := func(facts []apitypes.Fact) []apitypes.Fact {
		return slices.DeleteFunc(slices.Clone(facts), func(f apitypes.Fact) bool { return !f.Won })
	}
	for seed := range uint64(5000) {
		rnd := rand.New(rand.NewPCG(seed, 7))
		var all rows
		used := map[string]bool{}
		for range 1 + rnd.IntN(7) {
			p := []string{"0.0.0.0/0", "203.0.113.0/24", "203.0.113.0/26", "203.0.113.64/27", "198.18.0.0/24", "198.18.0.0/26"}[rnd.IntN(6)]
			rank := rnd.IntN(3)
			var words []string
			for _, any := range [][]string{{"site=S01", "site=S02", "site=S77", "site="}, {"scope=internet", "scope=private", "scope=registered-no-nat", "scope=none"},
				{"class=extranet", "class=internal", "class=threat", "class=watched;extranet", "class="}, {"org=ops", "org=nobody", "org="}, {"overrule=all", "overrule=fields"}} {
				if rnd.IntN(3) == 0 {
					words = append(words, any[rnd.IntN(len(any))])
				}
			}
			if id := fmt.Sprint(p, rank); !used[id] {
				used[id] = true
				all = append(all, say([]string{"CSV", "Infoblox", "hirdir"}[rank], rank, p, words...))
			}
		}
		merged, _, err := MergeRanges(all, names)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range merged {
			a := r.Prefix.Addr()
			for _, x := range merged { // the larger ones come first
				if x.Prefix.Contains(a) {
					r = x
				}
			}
			facts := won(Explain(all, names, a))
			site, watch := "", model.Class(0)
			for _, f := range facts {
				switch {
				case f.Value == "none":
				case f.Field == fieldSite:
					site = f.Value
				case f.Field == fieldScope && f.Value != r.Scope.String():
					t.Fatalf("seed %d, %s: %v, and the range is %s", seed, a, facts, tellRange(r))
				case f.Field == fieldClass:
					var c model.Class
					_ = c.UnmarshalText([]byte(f.Value))
					watch |= c & watchClasses
				}
			}
			if want := map[uint32]string{101: "S01", 102: "S02"}[r.Site]; site != want || watch != r.Class&watchClasses {
				t.Fatalf("seed %d, %s: %v, and the range is %s", seed, a, facts, tellRange(r))
			}
			if open := won(Explain(Unmasked(all), names, a)); !slices.Equal(open, facts) {
				t.Fatalf("seed %d, %s: an operator reads %v, and an admin %v", seed, a, open, facts)
			}
		}
	}
}
