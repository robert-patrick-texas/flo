package ranges

import (
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

func rangeOf(number uint32, prefix string, site uint32, scope model.Scope, class model.Class) model.Range {
	return model.Range{Number: number, Prefix: netip.MustParsePrefix(prefix), Site: site, Scope: scope, Class: class}
}

// tableSettings has a range for each case of TestFind.
func tableSettings() *model.Settings {
	ended := rangeOf(1006, "198.18.1.0/26", 102, model.ScopePrivate, model.ClassInternal)
	ended.Ended = new(time.Unix(0, 0))
	return &model.Settings{
		Ranges: []model.Range{
			rangeOf(1000, "198.18.0.0/16", model.SiteUnknown, model.ScopePrivate, model.ClassInternal),
			rangeOf(1001, "198.18.1.0/24", 101, model.ScopePrivate, model.ClassInternal),
			rangeOf(1002, "203.0.113.64/27", model.SiteOutside, model.ScopeInternet, model.ClassExtranet),
			rangeOf(1003, "2001:db8:42::/48", 101, model.ScopeRegisteredRaw, model.ClassInternal),
			rangeOf(1004, "192.0.0.0/2", 101, model.ScopePrivate, model.ClassInternal),
			rangeOf(1005, "239.1.0.0/16", model.SiteNone, model.ScopeNone, model.ClassInternal), ended,
			rangeOf(1008, "198.16.0.0/14", model.SiteUnknown, model.ScopePrivate, model.ClassInternal),
			rangeOf(1010, "169.254.0.0/16", 101, model.ScopePrivate, model.ClassInternal),
			rangeOf(1009, "::/0", model.SiteOutside, model.ScopeInternet, model.ClassInternet),
		},
		Providers: []model.Provider{
			{Number: 1301, Order: 1, Prefixes: []netip.Prefix{netip.MustParsePrefix("2001:db8:100::/40"), netip.MustParsePrefix("203.0.113.0/24")}},
			{Number: 1302, Order: 2, Prefixes: []netip.Prefix{netip.MustParsePrefix("2001:db8:100::/40"), netip.MustParsePrefix("2001:db8:142::/48")}},
		},
	}
}

func outside(number, as, provider uint32) End {
	return End{Facts: model.Facts{Range: number, Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassInternet, AS: as}, Provider: provider}
}

func private(number, site uint32) End {
	return End{Facts: model.Facts{Range: number, Site: site, Scope: model.ScopePrivate, Class: model.ClassInternal}}
}

func find(t *testing.T, table *Table, want map[string]End) {
	t.Helper()
	for address, want := range want {
		if got := table.Find(netip.MustParseAddr(address)); got != want {
			t.Errorf("%s: %+v, want %+v", address, got, want)
		}
	}
}

func TestFind(t *testing.T) {
	s := tableSettings()
	as, err := readAS(strings.NewReader("name,as,prefix\n# a note\n\"Example, Inc.\",64500,2001:db8::/32\nExample,64501,203.0.113.0/24\n"), 10)
	if err != nil {
		t.Fatal(err)
	}
	table, err := NewTable(s, as)
	if err != nil {
		t.Fatal(err)
	}
	named, partner, raw := nowhere, outside(1002, 64501, 1301), private(1003, 101)
	named.Range, partner.Class, raw.Scope = 1005, model.ClassExtranet, model.ScopeRegisteredRaw
	find(t, table, map[string]End{
		"198.18.1.200":     private(1001, 101),
		"198.18.1.7":       private(1001, 101), // the smaller range has ended
		"198.18.9.9":       private(1000, model.SiteUnknown),
		"198.19.0.1":       private(1008, model.SiteUnknown), // a larger range of the enterprise
		"203.0.113.70":     partner,
		"2001:db8:42::1":   raw,                        // an enterprise range before any list, and without an AS number
		"2001:db8:101::1":  outside(1009, 64500, 1301), // the list with the lower order
		"2001:db8:142::1":  outside(1009, 64500, 1302), // the smaller prefix
		"2001:db8:9999::1": outside(1009, 64500, 0),
		"fd00::1":          private(model.RangeUnassigned, model.SiteUnknown), // not of ::/0
		"239.1.2.3":        named,
		"239.9.9.9":        nowhere, // not of the site of 192.0.0.0/2
		"255.255.255.255":  nowhere,
		"100.64.0.1":       private(model.RangeUnassigned, model.SiteUnknown),
		"203.0.112.1":      private(1004, 101),
		"fe80::1":          nowhere,
		"169.254.1.1":      nowhere, // whatever the settings say of it
		"ff02::1":          nowhere,
	})
	s.Ranges = append(s.Ranges, model.Range{Number: 1007, Prefix: netip.MustParsePrefix("192.0.2.0/24")})
	if _, err := NewTable(s, nil); err == nil {
		t.Error("a range without a site was taken")
	}
}

func TestFindWithoutRanges(t *testing.T) {
	lists := append(tableSettings().Providers, model.Provider{Number: 1303, Order: 3, Prefixes: []netip.Prefix{netip.MustParsePrefix("198.18.0.0/15")}})
	table, err := NewTable(&model.Settings{Providers: lists}, nil)
	if err != nil {
		t.Fatal(err)
	}
	find(t, table, map[string]End{
		"2001:db8:101::1":  outside(1301, 0, 1301), // two lists hold the prefix, and this one has the lower order
		"2001:db8:142::1":  outside(1302, 0, 1302), // the smaller prefix
		"2001:db8:9999::1": outside(model.RangeInternet, 0, 0),
		"198.18.0.1":       private(model.RangeUnassigned, model.SiteUnknown), // though a list has it by mistake
	})
}

func TestFindNoAddress(t *testing.T) {
	table, err := NewTable(new(model.Settings), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := table.Find(netip.Addr{}); got != nowhere {
		t.Errorf("no address: %+v", got)
	}
}

func TestReadAS(t *testing.T) {
	for text, want := range map[string]string{
		"":                                   "name the columns",
		"prefix,name\n":                      "columns prefix and as",
		"prefix,as\n192.0.2.0,64500\n":       "line 2",
		"prefix,as\n#\n192.0.2.0/24,AS64500": "line 3",
		"prefix,as\n192.0.2.0/24,1\n192.0.2.0/25,1\n192.0.2.0/26,1\n":  "more than 2 rows",
		"prefix,as\n::ffff:203.0.113.0/120,64500\n":                    "line 2",
		"prefix,as\n\"" + strings.Repeat("9\n", 1<<20) + "\",64500\n":  "longer than 64 KB",
		strings.Repeat("prefix,", 1<<20) + "as\n":                      "longer than 64 KB",
		"prefix,as\n" + strings.Repeat("9", 1<<15) + ",64500\n":        "line 2",
		"prefix,as\n192.0.2.0/24," + strings.Repeat("9", 1<<15) + "\n": "line 2",
	} {
		if _, err := readAS(strings.NewReader(text), 2); err == nil || !strings.Contains(err.Error(), want) || len(err.Error()) > 200 {
			t.Errorf("%.40q: %.200v, want %q", text, err, want)
		}
	}
}

func TestFinish(t *testing.T) {
	merged, _, err := MergeRanges(rows{
		ofCSV("198.18.0.0/16", "org=ops"), ofCSV("198.18.1.0/24", "site=S01"), ofCSV("198.18.1.64/26"), ofCSV("203.0.113.0/28"), ofCSV("239.1.0.0/16"),
	}, names)
	if err != nil {
		t.Fatal(err)
	}
	for i := range merged {
		merged[i].Number = uint32(1000 + i)
	}
	end := func(number uint32, prefix string) model.Range {
		r := rangeOf(number, prefix, 102, model.ScopeRegisteredRaw, model.ClassExtranet)
		r.Ended = new(time.Unix(0, 0))
		return r
	}
	merged = append([]model.Range{end(899, "198.18.1.0/24")}, merged...) // before the one in force, for the same prefix
	merged = append(merged, end(900, "198.18.1.0/24"), end(901, "198.18.1.128/25"), end(902, "203.0.113.128/25"))
	Finish(merged, map[netip.Prefix]uint32{netip.MustParsePrefix("198.18.1.0/24"): 7, netip.MustParsePrefix("203.0.113.0/28"): 8})
	for i, want := range []struct {
		parent, label uint32
		facts         string
	}{
		{1001, 7, "S01 private internal ops"},
		{model.RangeUnassigned, 0, "unknown private internal ops"},
		{1000, 7, "S01 private internal ops"},
		{1001, 7, "S01 private internal ops"},
		{model.RangeInternet, 8, "outside internet internet"},
		{model.RangeNone, 0, "none none internal"},
		{1001, 7, "S01 private internal ops"}, // ended: the facts of the range that holds it now
		{1001, 7, "S01 private internal ops"},
		{model.RangeInternet, 0, "outside internet internet"},
	} {
		if r := merged[i]; r.Parent != want.parent || r.Label != want.label || tellRange(r) != want.facts {
			t.Errorf("%s (%d): parent %d, label %d, %s; want %+v", r.Prefix, r.Number, r.Parent, r.Label, tellRange(r), want)
		}
	}
}
