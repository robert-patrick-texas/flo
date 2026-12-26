package ranges

import (
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/model"
)

func explain(rows []model.SourceRange, address string) string {
	var out []string
	for _, f := range ExplainRange(rows, netip.MustParseAddr(address)) {
		out = append(out, strings.Join([]string{map[bool]string{true: "+", false: "-"}[f.Won], f.Field, f.Value, f.Prefix, f.Source + ":", f.Why}, " "))
	}
	return strings.Join(out, "\n")
}

// The example of docs/design/addresses.md.
func TestExplainRange(t *testing.T) {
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

// What ExplainRange says and what MergeRanges does come from the same rows, so the winners must agree.
func TestExplainAgreesWithMerge(t *testing.T) {
	for _, c := range mergeCases {
		merged, _, err := MergeRanges(c.rows, names)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(merged, func(r model.Range) bool { return r.Prefix.String() == c.prefix })
		for _, f := range ExplainRange(c.rows, merged[i].Prefix.Addr()) {
			if f.Won && f.Field == fieldFunction && f.Value != "none" && f.Value != merged[i].Function {
				t.Errorf("%s: explained %q, merged %q", c.name, f.Value, merged[i].Function)
			}
			if f.Won && f.Field == fieldClass && f.Value != "none" && !strings.Contains(merged[i].Class.String(), f.Value) {
				t.Errorf("%s: explained %q, merged %q", c.name, f.Value, merged[i].Class)
			}
		}
	}
}
