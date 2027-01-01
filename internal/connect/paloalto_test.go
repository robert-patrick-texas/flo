package connect

import (
	"encoding/json/v2"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

var noon = time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

// extract runs the whole way: a configuration, the file of the extract, and what flo reads from it.
func extract(t *testing.T, config string) (string, *model.Import, []string) {
	t.Helper()
	x, err := ExtractPaloAlto(strings.NewReader(config), noon)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(x)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadFirewall(t.Context(), strings.NewReader(string(raw)), noon)
	if err != nil {
		t.Fatal(err)
	}
	_, notes, err := x.Suggest(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return string(raw), got, notes
}

func said(got *model.Import) (servers, ranges []string) {
	for _, s := range got.Servers {
		servers = append(servers, fmt.Sprintf("%s: %d %s:%d > %s:%d", s.Name, s.Protocol, s.PublicAddress, s.PublicPort, s.ServerAddress, s.ServerPort))
	}
	for _, r := range got.Ranges {
		text := r.Prefix.String() + " " + r.Scope.String()
		if r.Function != nil {
			text += ", " + *r.Function
		}
		ranges = append(ranges, text)
	}
	return servers, ranges
}

func same(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n%s\nwant:\n%s", what, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestExtractPaloAlto(t *testing.T) {
	config, err := os.ReadFile("testdata/firewall.xml")
	if err != nil {
		t.Fatal(err)
	}
	file, got, notes := extract(t, string(config))
	servers, ranges := said(got)
	same(t, "servers", servers, []string{
		"Partner portal: 6 198.51.100.80:443 > 192.0.2.215:8443",
		"Public DNS: 17 198.51.100.53:53 > 192.0.2.210:53",
		"Mail: 6 198.51.100.25:0 > 192.0.2.220:0",
		"Mail: 17 198.51.100.25:0 > 192.0.2.220:0",
	})
	same(t, "ranges", ranges, []string{
		"198.51.100.80/32 firewall-nat, published servers",
		"198.51.100.53/32 firewall-nat, published servers",
		"198.51.100.25/32 firewall-nat, published servers",
		"198.51.100.90/32 firewall-nat, Web farm",
		"203.0.113.0/26 registered-no-nat",
		"198.51.100.0/27 firewall-nat, outbound user pool",
		"198.51.100.254/32 firewall-nat, outbound user pool",
	})
	same(t, "notes", notes, []string{
		`Rule "Web farm" of vsys1: it spreads clients over several servers, and flo cannot tell which one served a client.`,
		`Rule "Cloud portal" of vsys1: the object "By name" has no fixed value.`,
	})
	if got.Servers[0].From != noon {
		t.Errorf("the mapping begins at %s, want the time of the extract", got.Servers[0].From)
	}
	// What the brief is about: nothing else leaves the computer of the firewall team.
	for _, never := range []string{"SECRET", "Never used", "203.0.113.99", "192.0.2.7", "Old portal", "192.0.2.1\"", "portal.example.com"} {
		if strings.Contains(file, never) {
			t.Errorf("the extract holds %q", never)
		}
	}
}

// nat wraps NAT rules in a configuration with a zone that leads to the Internet.
func nat(rules string) string {
	return `<config><devices><entry name="d"><vsys><entry name="vsys1"><rulebase><nat><rules>` + rules + `</rules></nat></rulebase></entry></vsys></entry></devices></config>`
}

func natRule(name, from, to, source, destination, service, more string) string {
	return fmt.Sprintf(`<entry name="%s"><from><member>%s</member></from><to><member>%s</member></to><source><member>%s</member></source><destination><member>%s</member></destination><service>%s</service>%s</entry>`,
		name, from, to, source, destination, service, more)
}

const pool = `<source-translation><dynamic-ip><translated-address><member>198.51.100.0/28</member></translated-address></dynamic-ip></source-translation>`

func toServer(address, port string) string {
	return `<destination-translation><translated-address>` + address + `</translated-address>` + port + `</destination-translation>`
}

func TestSuggestIsCareful(t *testing.T) {
	users := natRule("users", "in", "out", "any", "any", "any", pool)
	const poolRange = "198.51.100.0/28 firewall-nat, outbound user pool"
	checkSuggestions(t, []suggested{
		{"two servers for one public port", natRule("a", "out", "out", "203.0.113.1", "198.51.100.80", "service-https", toServer("192.0.2.1", "")) + natRule("b", "out", "out", "any", "198.51.100.80", "service-https", toServer("192.0.2.2", "")),
			nil, []string{"198.51.100.80/32 firewall-nat, published servers"}, "it is for some clients only"},
		{"the way back from the inside says the same", natRule("a", "out", "out", "any", "198.51.100.80", "service-https", toServer("192.0.2.1", "")) + natRule("b", "in", "out", "any", "198.51.100.80", "service-https", toServer("192.0.2.1", "")),
			[]string{"a: 6 198.51.100.80:443 > 192.0.2.1:443"}, []string{"198.51.100.80/32 firewall-nat, published servers"}, `Rule "b" of vsys1: its clients come from inside`},
		{"all ports above one port", natRule("a", "out", "out", "any", "198.51.100.80", "any", toServer("192.0.2.1", "")) + natRule("b", "out", "out", "any", "198.51.100.80", "service-https", toServer("192.0.2.2", "")),
			[]string{"a: 6 198.51.100.80:0 > 192.0.2.1:0", "a: 17 198.51.100.80:0 > 192.0.2.1:0"}, []string{"198.51.100.80/32 firewall-nat, published servers"}, `the rule "a" above it decides for clients of 198.51.100.80, tcp/443`},
		{"all ports to one", natRule("a", "out", "out", "any", "198.51.100.80", "any", toServer("192.0.2.1", "<translated-port>443</translated-port>")),
			nil, []string{"198.51.100.80/32 firewall-nat, published servers"}, "leads all ports to port 443"},
		{"all ports of TCP", natRule("a", "out", "out", "any", "198.51.100.80", "tcp/1-65535", toServer("192.0.2.1", "")),
			[]string{"a: 6 198.51.100.80:0 > 192.0.2.1:0"}, []string{"198.51.100.80/32 firewall-nat, published servers"}, ""},
		{"many ports", natRule("a", "out", "out", "any", "198.51.100.80", "udp/10000-20000", toServer("192.0.2.1", "")),
			nil, []string{"198.51.100.80/32 firewall-nat, published servers"}, "the service udp/10000-20000 has more than 256 ports"},
		{"a range to a range", natRule("a", "out", "out", "any", "198.51.100.80/31", "service-https", toServer("192.0.2.4/31", "")),
			[]string{"a: 6 198.51.100.80:443 > 192.0.2.4:443", "a: 6 198.51.100.81:443 > 192.0.2.5:443"}, []string{"198.51.100.80/31 firewall-nat, published servers"}, ""},
		{"ranges of two sizes", natRule("a", "out", "out", "any", "198.51.100.80/30", "service-https", toServer("192.0.2.4/31", "")), nil, nil, "do not match one to one"},
		{"a private address in front", natRule("a", "in", "in", "any", "198.18.1.1", "service-https", toServer("192.0.2.4", "")), nil, nil, "private address"},
		{"NAT between private networks", natRule("a", "in", "partner", "any", "any", "any", strings.Replace(pool, "198.51.100.0/28", "198.18.9.0/28", 1)), nil, nil, ""},
		// Below, a range that keeps its address: a wrong one would move traffic from outside to the enterprise.
		{"the way out", natRule("a", "in", "out", "203.0.113.0/26", "any", "any", "") + users, nil, []string{"203.0.113.0/26 registered-no-nat", poolRange}, ""},
		{"the way in", natRule("a", "out", "servers", "any", "203.0.113.0/26", "any", "") + users, nil, []string{"203.0.113.0/26 registered-no-nat", poolRange}, ""},
		{"a partner who comes in", natRule("a", "out", "servers", "203.0.113.0/26", "any", "any", "") + users, nil, []string{poolRange}, ""},
		{"only toward a partner", natRule("a", "in", "out", "203.0.113.0/26", "203.0.113.128/26", "any", "") + users, nil, []string{poolRange}, ""},
		{"below a rule that translates it", users + natRule("a", "in", "out", "203.0.113.0/26", "any", "any", ""), nil, []string{poolRange}, `the rule "users" above it translates 203.0.113.0/26 or a part of it`},
		{"below a rule that flo cannot read", natRule("lost", "in", "out", "names.example.com", "any", "any", pool) + natRule("a", "in", "out", "203.0.113.0/26", "any", "any", "") + users, nil, []string{poolRange}, `the rule "lost" above it`},
		{"below a rule for one of its zones", users + natRule("a", "in</member><member>servers", "out", "203.0.113.0/26", "any", "any", ""), nil, []string{poolRange}, `the rule "users" above it`},
		{"below a rule for other zones", natRule("users", "guests", "out", "any", "any", "any", pool) + natRule("a", "in", "out", "203.0.113.0/26", "any", "any", ""), nil, []string{poolRange, "203.0.113.0/26 registered-no-nat"}, ""},
		{"IPv6 behind other addresses", natRule("a", "in", "out", "2001:db8:1::/48", "any", "any", strings.Replace(pool, "198.51.100.0/28", "2001:db8:f::/64", 1)), nil, []string{"2001:db8:f::/64 firewall-nat, outbound user pool", "2001:db8:1::/48 registered-internal"}, ""},
		{"the same for one partner", natRule("a", "in", "out", "2001:db8:1::/48", "203.0.113.128/26", "any", strings.Replace(pool, "198.51.100.0/28", "2001:db8:f::/64", 1)), nil, []string{"2001:db8:f::/64 firewall-nat, outbound user pool"}, ""},
		{"no zone leads to the Internet", natRule("a", "in", "out", "203.0.113.0/26", "any", "any", ""), nil, nil, ""},
		{"from any zone", natRule("a", "any", "out", "203.0.113.0/26", "any", "any", "") + users, nil, []string{poolRange}, ""},
		{"IPv6 prefixes", natRule("a", "in", "out", "2001:db8:1::/48", "any", "any", "<nat-type>nptv6</nat-type>"), nil, nil, "between IPv4 and IPv6"},
		{"the address of an interface", natRule("a", "in", "out", "any", "any", "any", `<source-translation><dynamic-ip-and-port><interface-address><interface>ethernet1/1</interface></interface-address></dynamic-ip-and-port></source-translation>`), nil, nil, "Add that address"},
	})
}

// suggested is what flo makes of some rules. "" as the note: there is none.
type suggested struct {
	name, rules     string
	servers, ranges []string
	note            string
}

func checkSuggestions(t *testing.T, cases []suggested) {
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if !strings.HasPrefix(c.rules, "<config>") {
				c.rules = nat(c.rules)
			}
			_, got, notes := extract(t, c.rules)
			servers, ranges := said(got)
			same(t, "servers", servers, c.servers)
			same(t, "ranges", ranges, c.ranges)
			if all := strings.Join(notes, "\n"); !strings.Contains(all, c.note) || c.note == "" && all != "" {
				t.Errorf("notes: %s\nwant %q", all, c.note)
			}
		})
	}
}

func TestPanorama(t *testing.T) {
	rules := func(name string) string {
		return `<nat><rules>` + natRule(name, "out", "out", "any", "198.51.100.80", "service-https", toServer("192.0.2.1", "")) + `</rules></nat>`
	}
	config := `<config><shared><post-rulebase>` + rules("last") + `</post-rulebase><pre-rulebase>` + rules("first") + `</pre-rulebase></shared><devices><entry name="d"><device-group>
		<entry name="edge"><post-rulebase>` + rules("after") + `</post-rulebase><pre-rulebase>` + rules("before") + `</pre-rulebase></entry></device-group></entry></devices></config>`
	x, err := ExtractPaloAlto(strings.NewReader(config), noon)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, r := range x.Rules {
		order = append(order, r.Firewall+" "+r.Name)
	}
	same(t, "rules from the top down", order, []string{"edge first", "edge before", "edge after", "edge last"})
}

func TestFirewallRefuses(t *testing.T) {
	for name, c := range map[string]struct{ text, want string }{
		"set commands": {"set deviceconfig system hostname fw1 SECRET", "not as set commands"},
		"cut short":    {"<config><shared><address><entry name=\"SECRET\">", "is the file whole"},
		"bad inside":   {"<config><shared>&SECRET;</shared></config>", "near line 1"},
		"no rule":      {"<config></config>", "effective configuration"},
	} {
		_, err := ExtractPaloAlto(strings.NewReader(c.text), noon)
		if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	for name, text := range map[string]string{"a whole configuration": "<config><phash>SECRET</phash></config>", "another JSON": `{"format":"SECRET"}`,
		"more than an extract": `{"format":"flo-firewall-extract-1","made":"2026-12-26T12:00:00Z","nat_rules":[],"users":"SECRET"}`} {
		_, err := ReadFirewall(t.Context(), strings.NewReader(text), noon)
		if err == nil || !strings.Contains(err.Error(), "flo firewall extract") || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("%s: %v", name, err)
		}
	}
	for want, rule := range map[string]NATRule{"not an address": {Name: "a", SourceTo: []string{"SECRET"}}, "not a service": {Name: "a", Services: []string{"tcp/443x"}}, "no plain name": {Name: "a\x1b[0m"}} {
		raw, _ := json.Marshal(Extract{Format: extractFormat, Rules: []NATRule{{Name: "good"}, rule}})
		if _, err := ReadFirewall(t.Context(), strings.NewReader(string(raw)), noon); err == nil || !strings.Contains(err.Error(), "NAT rule 2 of the file") || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("a changed file: %v, want %q", err, want)
		}
	}
	many := Extract{Format: extractFormat, Rules: make([]NATRule, maxRules+1)}
	raw, _ := json.Marshal(many)
	if _, err := ReadFirewall(t.Context(), strings.NewReader(string(raw)), noon); err == nil || !strings.Contains(err.Error(), "20000") {
		t.Errorf("too many rules: %v", err)
	}
}

// No file stops flo, whatever is in it. What the extract gives, flo reads.
func FuzzFirewall(f *testing.F) {
	config, err := os.ReadFile("testdata/firewall.xml")
	if err != nil {
		f.Fatal(err)
	}
	f.Add(string(config))
	f.Add(nat(natRule("a", "in", "out", "198.51.100.0/24", "any", "tcp/0-1", toServer("::/2", "<translated-port>0</translated-port>"))))
	f.Fuzz(func(t *testing.T, text string) {
		_, _ = ReadFirewall(t.Context(), strings.NewReader(text), noon)
		x, err := ExtractPaloAlto(strings.NewReader(text), noon)
		if err != nil {
			return
		}
		raw, err := json.Marshal(x)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ReadFirewall(t.Context(), strings.NewReader(string(raw)), noon); err != nil {
			t.Errorf("flo refuses its own extract: %v", err)
		}
	})
}
