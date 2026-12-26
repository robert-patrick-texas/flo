package flogen

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestTheShippedRules holds the groups and the categories of definitions.go against those that flo ships. Where they differ,
// the truth is wrong after an import.
func TestTheShippedRules(t *testing.T) {
	data, err := contract.Postgres.ReadFile("postgres/0004_shipped.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql, s := string(data), definitions(false)
	var got, want []string
	for i, c := range s.Categories {
		got = append(got, fmt.Sprintf("%s, %s, %d, %d", c.Name, c.Slug, c.Slot, 10*(i+1)))
		for j, r := range c.Rules {
			got = append(got, fmt.Sprintf("%s %d %v %v %v", c.Slug, j+1, r.DSCP, r.Protocols, r.Ports))
		}
	}
	for _, m := range regexp.MustCompile(`(?m)^    \('([^']+)', '([^']+)', (\d+), (\d+)\)`).FindAllStringSubmatch(sql, -1) {
		want = append(want, strings.Join(m[1:], ", "))
	}
	rules := regexp.MustCompile(`(?m)^    \('([a-z-]+)', (\d+), '(\{.*\})'\)`).FindAllStringSubmatch(sql, -1)
	for _, m := range rules {
		var r struct {
			DSCP, Protocols []int
			Ports           []string
		}
		d := json.NewDecoder(strings.NewReader(m[3]))
		d.DisallowUnknownFields() // a new kind of test must be added here and in definitions.go
		if err := d.Decode(&r); err != nil {
			t.Fatal(err)
		}
		want = append(want, fmt.Sprintf("%s %s %v %v %v", m[1], m[2], r.DSCP, r.Protocols, ranges(t, r.Ports)))
	}
	slices.Sort(got)
	slices.Sort(want)
	if len(rules) != strings.Count(sql, `'{"dscp"`)+strings.Count(sql, `'{"protocols"`) || !slices.Equal(got, want) {
		t.Errorf("definitions.go has\n%s\nand flo ships\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	groups(t, sql, s)
}

func ranges(t *testing.T, ports []string) (out []model.PortRange) {
	t.Helper()
	for _, p := range ports {
		first, last, two := strings.Cut(p, "-")
		if !two {
			last = first
		}
		a, err1 := strconv.ParseUint(first, 10, 16)
		b, err2 := strconv.ParseUint(last, 10, 16)
		if err1 != nil || err2 != nil {
			t.Fatalf("the ports %q", p)
		}
		out = append(out, model.PortRange{From: uint16(a), To: uint16(b)})
	}
	return out
}

func groups(t *testing.T, sql string, s *model.Settings) {
	t.Helper()
	rows := regexp.MustCompile(`(?m)^    \('([^']+)', '([^']+)', true, (true|false), (\d+), `).FindAllStringSubmatch(sql, -1)
	if len(rows) != len(s.Groups) {
		t.Fatalf("flo ships %d groups, and definitions.go has %d", len(rows), len(s.Groups))
	}
	for i, m := range rows {
		if g := s.Groups[i]; g.Name != m[1] || g.Slug != m[2] || fmt.Sprint(g.Rest) != m[3] || fmt.Sprint(g.Order) != m[4] {
			t.Errorf("the group %+v, and flo ships %v", g, m[1:])
		}
	}
	// What the groups hold is four statements. A change of one must come to definitions.go by hand.
	for _, part := range []string{
		`SET includes = '{"enterprise": true}' WHERE slug = 'enterprise'`,
		`SET includes = '{"classes": ["extranet"]}' WHERE slug = 'internet-business'`,
		`WHERE o.slug = 'enterprise'))` + "\n    WHERE slug = 'internet'",
		`WHERE o.slug IN ('enterprise', 'internet-business')))` + "\n    WHERE slug = 'internet-other'",
	} {
		if !strings.Contains(sql, part) {
			t.Errorf("flo ships other members of a group: %q is not there", part)
		}
	}
	if n := strings.Count(sql, "UPDATE traffic_group"); n != 4 {
		t.Errorf("flo ships %d statements about the members of groups", n)
	}
}
