package flogen

import (
	"cmp"
	"encoding/csv"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/model"
)

func table(t *testing.T, dir, kind string) []map[string]string {
	t.Helper()
	f, err := os.Open(filepath.Join(dir, kind+".csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil || len(rows) < 2 {
		t.Fatalf("%s: %d rows, %v", kind, len(rows), err)
	}
	if !slices.Equal(rows[0], model.CSVColumns[kind]) {
		t.Errorf("%s has the columns %v", kind, rows[0])
	}
	var out []map[string]string
	for _, r := range rows[1:] {
		m := map[string]string{}
		for i, name := range rows[0] {
			m[name] = r[i]
		}
		for _, name := range model.CSVColumns[kind][:model.CSVNeeded[kind]] {
			if m[name] == "" {
				t.Errorf("%s: a row without %s: %v", kind, name, r)
			}
		}
		out = append(out, m)
	}
	return out
}

// TestTheFiles holds the CSV files against the settings: an import must give the same network.
func TestTheFiles(t *testing.T) {
	r := &Run{Scenario: load(t, "import")}
	if err := r.Prepare(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := r.Network.WriteFiles(dir); err != nil {
		t.Fatal(err)
	}
	s, err := model.ReadSettings(filepath.Join(dir, model.SettingsFile))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.ASFile); err != nil {
		t.Error(err)
	}
	code := r.Network.codes
	ranges := map[string]model.Range{}
	for _, x := range s.Ranges {
		ranges[x.Prefix.String()] = x
	}
	rows := table(t, dir, "ranges")
	if len(rows) != len(ranges) || len(s.Ranges) != len(ranges) {
		t.Errorf("%d rows and %d ranges with %d prefixes", len(rows), len(s.Ranges), len(ranges))
	}
	for _, row := range rows {
		x := ranges[row["prefix"]]
		site := code[x.Site]
		if x.Site < model.FirstNumber {
			site = "none"
		}
		if x.WatchOnly { // with a site or a scope everybody would see it
			if row["class"] != x.Class.String() || row["site"]+row["scope"]+row["organization"]+row["function"]+row["tags"] != "" {
				t.Errorf("the row %v, and the range %+v", row, x)
			}
			continue
		}
		if row["site"] != site || row["scope"] != x.Scope.String() || row["class"] != x.Class.String() || (row["organization"] == "none") != (x.Organization == 0) {
			t.Errorf("the row %v, and the range %+v", row, x)
		}
	}
	for kind, n := range map[string]int{"sites": len(s.Sites), "routers": len(s.Routers), "interfaces": len(s.Interfaces), "circuits": len(s.Circuits), "organizations": len(s.Organizations), "labels": 3, "as-data": 64, "published-servers": 32} {
		if got := len(table(t, dir, kind)); got < n {
			t.Errorf("%s has %d rows, and there are %d", kind, got, n)
		}
	}
	if len(s.Providers) > 0 || len(s.Groups) != 4 {
		t.Error("the scenario import has things that no CSV file brings")
	}
}

// TestTheFilesOfOddNetworks: settings and CSV files agree about a router that flo does not know, and a server that several
// gateways lead to is there once.
func TestTheFilesOfOddNetworks(t *testing.T) {
	r := &Run{Scenario: load(t, "case-unregistered")}
	if err := r.Prepare(); err != nil {
		t.Fatal(err)
	}
	s := r.Network.Settings
	for _, c := range s.Circuits {
		if !slices.ContainsFunc(s.Interfaces, func(f model.Interface) bool { return f.ID == c.Interface }) {
			t.Errorf("the circuit %s is on the interface %d, which is not in the settings", c.Name, c.Interface)
		}
	}
	if got := len(r.Network.tables()["circuits"]); got != len(s.Circuits) || got == 0 {
		t.Errorf("%d circuits in the file, and %d in the settings", got, len(s.Circuits))
	}
	seen := map[string]bool{}
	for _, row := range NewNetwork(Plan{Centers: 4, Gateways: 4}).tables()["published-servers"] {
		if key := row[1] + row[2] + row[3]; seen[key] {
			t.Errorf("%v is there twice", row)
		} else {
			seen[key] = true
		}
	}
	if len(seen) != 4*publishedServers {
		t.Errorf("%d published servers", len(seen))
	}
}

// TestTheLargestNetwork looks for addresses that two things share, and for any outside the plan of zone.go.
func TestTheLargestNetwork(t *testing.T) {
	n := NewNetwork(Plan{Centers: maxCenters, Gateways: maxCenters, Sites: maxSites, Extras: true})
	n.publish(false, published, nil)
	s := n.Settings
	seen := map[netip.Addr]string{}
	take := func(a netip.Addr, who string) {
		if other := seen[a]; other != "" {
			t.Errorf("%s and %s share %s", who, other, a)
		}
		seen[a] = who
	}
	for _, r := range s.Routers {
		take(r.Address, r.Name)
	}
	for _, f := range n.Routers {
		for _, p := range f.list {
			for _, a := range p.Addresses {
				take(a, p.name)
			}
		}
	}
	allowed := []netip.Prefix{}
	for _, p := range []string{"192.0.2.0/24", "198.51.100.0/24", "203.0.113.0/24", "198.18.0.0/15", "2001:db8::/32"} {
		allowed = append(allowed, netip.MustParsePrefix(p))
	}
	prefixes := map[netip.Prefix]bool{}
	for _, r := range s.Ranges {
		if prefixes[r.Prefix] || r.Prefix != r.Prefix.Masked() {
			t.Errorf("the range %s is there twice, or has bits after its end", r.Prefix)
		}
		prefixes[r.Prefix] = true
		if !slices.ContainsFunc(allowed, func(p netip.Prefix) bool { return p.Contains(r.Prefix.Addr()) && p.Bits() <= r.Prefix.Bits() }) {
			t.Errorf("%s is no address for examples", r.Prefix)
		}
		for _, o := range s.Ranges {
			if o.Number != r.Number && o.Prefix.Overlaps(r.Prefix) && o.Site != r.Site {
				t.Errorf("%s and %s belong to other sites", o.Prefix, r.Prefix)
			}
		}
	}
	sorted := func(what string, ok bool) {
		if !ok {
			t.Errorf("the %s are not sorted by number", what)
		}
	}
	sorted("ranges", slices.IsSortedFunc(s.Ranges, func(a, b model.Range) int { return cmp.Compare(a.Number, b.Number) }))
	sorted("sites", slices.IsSortedFunc(s.Sites, func(a, b model.Site) int { return cmp.Compare(a.ID, b.ID) }))
	sorted("routers", slices.IsSortedFunc(s.Routers, func(a, b model.Router) int { return cmp.Compare(a.ID, b.ID) }))
	sorted("interfaces", slices.IsSortedFunc(s.Interfaces, func(a, b model.Interface) int { return cmp.Compare(a.ID, b.ID) }))
	sorted("circuits", slices.IsSortedFunc(s.Circuits, func(a, b model.Circuit) int { return cmp.Compare(a.ID, b.ID) }))
	for _, r := range s.Routers {
		if strings.ToLower(r.Name) != r.Name || r.Site == 0 {
			t.Errorf("router %+v", r)
		}
	}
	t.Logf("%d sites, %d routers, %d ranges", len(s.Sites), len(s.Routers), len(s.Ranges))
}

// TestTheSameSeed gives the same traffic.
func TestTheSameSeed(t *testing.T) {
	var before uint64
	for range 2 {
		s := load(t, "hour")
		s.Minutes = 1
		_, x, _, _ := play(t, s)
		if before != 0 && x.Total.Bytes != before {
			t.Errorf("%d bytes, and then %d", before, x.Total.Bytes)
		}
		before = x.Total.Bytes
	}
}
