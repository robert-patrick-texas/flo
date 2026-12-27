package connect

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/settings"
)

const (
	spread     = `<dynamic-destination-translation><translated-address>192.0.2.224-192.0.2.231</translated-address></dynamic-destination-translation>`
	ownRange   = "198.51.100.80/32 firewall-nat, published servers"
	poolRange  = "198.51.100.0/28 firewall-nat, outbound user pool"
	registered = "203.0.113.0/26 registered-no-nat"
)

// inbound is a rule for clients of 198.51.100.80 from the Internet.
func inbound(name, source, service, more string) string {
	return natRule(name, "out", "out", source, "198.51.100.80", service, more)
}

func fixedAddress(address, more string) string {
	return `<source-translation><static-ip><translated-address>` + address + `</translated-address>` + more + `</static-ip></source-translation>`
}

// systems gives each virtual system its rules.
func systems(objects string, rules ...string) string {
	text := ""
	for i, r := range rules {
		text += fmt.Sprintf(`<entry name="vsys%d">%s<rulebase><nat><rules>%s</rules></nat></rulebase></entry>`, i+1, objects, r)
	}
	return `<config><devices><entry name="d"><vsys>` + text + `</vsys></entry></devices></config>`
}

// The first rule that matches decides, also where flo cannot use it.
func TestTheFirstRuleDecides(t *testing.T) {
	const both = "<bi-directional>yes</bi-directional>"
	first, second := toServer("192.0.2.1", ""), toServer("192.0.2.2", "")
	all := inbound("all", "any", "any", second)
	allPorts := []string{"all: 6 198.51.100.80:0 > 192.0.2.2:0", "all: 17 198.51.100.80:0 > 192.0.2.2:0"}
	checkSuggestions(t, []suggested{
		{"all ports for a partner above one port", inbound("partner", "203.0.113.1", "any", first) + inbound("web", "any", "service-https", second), nil, []string{ownRange}, `Rule "web" of vsys1: the rule "partner" above it decides`},
		{"one port for a partner above all ports", inbound("partner", "203.0.113.1", "service-https", first) + all, allPorts[1:], []string{ownRange}, `Rule "all" of vsys1: the rule "partner" above it decides for clients of 198.51.100.80, tcp/0-65535`},
		{"one port above all ports", inbound("web", "any", "service-https", first) + all, []string{"web: 6 198.51.100.80:443 > 192.0.2.1:443", allPorts[1]}, []string{ownRange}, `the rule "web" above it decides`},
		{"a partner alone", inbound("partner", "203.0.113.1", "service-https", first), nil, []string{ownRange}, "it is for some clients only"},
		{"a server by name", inbound("lost", "any", "service-https", toServer("cloud.example.com", "")) + all, allPorts[1:], []string{ownRange}, `Rule "all" of vsys1: the rule "lost" above it decides`},
		{"several servers", inbound("farm", "any", "service-https", spread) + all, allPorts[1:], []string{"198.51.100.80/32 firewall-nat, farm"}, `Rule "all" of vsys1: the rule "farm" above it decides`},
		{"many ports", inbound("media", "any", "udp/10000-20000", first) + all, allPorts[:1], []string{ownRange}, `Rule "all" of vsys1: the rule "media" above it decides`},
		{"no translation", inbound("exempt", "any", "service-https", "") + all, allPorts[1:], []string{ownRange}, `Rule "all" of vsys1: the rule "exempt" above it decides`},
		{"no translation for a partner", inbound("exempt", "203.0.113.1", "any", "") + all, allPorts, []string{ownRange}, ""},
		{"clients from inside", inbound("inside", "192.168.0.0/16", "any", "") + natRule("users", "in", "out", "any", "any", "any", pool) + all, allPorts, []string{poolRange, ownRange}, ""},
		{"clients from inside get another server", inbound("inside", "192.168.0.0/16", "any", first) + all, allPorts, []string{ownRange}, `Rule "inside" of vsys1: it is for some clients only`},
		{"another address", natRule("other", "out", "out", "any", "198.51.100.81", "any", spread) + all, allPorts, []string{"198.51.100.81/32 firewall-nat, other", ownRange}, "several servers"},
		{"one part of a range of ports", inbound("web", "any", "tcp/81", spread) + inbound("b", "any", "tcp/80-82", second), []string{"b: 6 198.51.100.80:80 > 192.0.2.2:80", "b: 6 198.51.100.80:82 > 192.0.2.2:82"}, []string{"198.51.100.80/32 firewall-nat, web"}, `the rule "web" above it`},
		{"only a part of its zones", inbound("a", "any", "service-https", first) + natRule("b", "any", "out", "any", "198.51.100.80", "service-https", second), nil, []string{ownRange}, `the rule "a" above it decides`},
		{"other zones", inbound("a", "any", "service-https", first) + natRule("b", "out2", "out2", "any", "198.51.100.80", "service-https", second), nil, []string{ownRange}, "flo takes neither"},
		{"both ways above", natRule("mail", "in", "out", "192.0.2.25", "any", "any", fixedAddress("198.51.100.80", both)) + inbound("web", "any", "service-https", second),
			[]string{"mail: 6 198.51.100.80:0 > 192.0.2.25:0", "mail: 17 198.51.100.80:0 > 192.0.2.25:0"}, []string{ownRange}, `the rule "mail" above it`},
		// Two firewalls have no order.
		{"two firewalls, two servers", systems("", inbound("web", "any", "service-https", first), all), allPorts[1:], []string{ownRange}, "flo takes neither"},
		{"two firewalls, two servers, the other way", systems("", all, inbound("web", "any", "service-https", first)), allPorts[1:], []string{ownRange}, "flo takes neither"},
		{"two firewalls, one server", systems("", inbound("web", "any", "service-https", second), all), allPorts, []string{ownRange}, ""},
		{"three firewalls, two servers", systems("", inbound("a", "any", "service-https", first), inbound("b", "any", "service-https", second), all), allPorts[1:], []string{ownRange}, "flo takes neither"},
		{"a rule of another firewall", systems("", natRule("users", "in", "out", "any", "any", "any", pool), natRule("users", "guests", "out", "any", "any", "any", pool)+natRule("a", "in", "out", "203.0.113.0/26", "any", "any", "")), nil, []string{poolRange, registered}, ""},
	})
}

// What the firewall does for its own users says nothing about the Internet.
func TestOnlyTheInternetReachesAServer(t *testing.T) {
	users := natRule("users", "in", "out", "any", "any", "any", pool)
	redirect := natRule("dns redirect", "in", "out", "any", "203.0.113.8", "udp/53", toServer("192.0.2.53", ""))
	checkSuggestions(t, []suggested{
		{"an outside address for users", redirect + users, nil, []string{poolRange}, `Rule "dns redirect" of vsys1: its clients come from inside`},
		{"from the Internet to the zone of the servers", natRule("web", "out", "servers", "any", "198.51.100.80", "service-https", toServer("192.0.2.1", "")) + users,
			[]string{"web: 6 198.51.100.80:443 > 192.0.2.1:443"}, []string{ownRange, poolRange}, ""},
		{"a server that only sends", natRule("mail", "in", "out", "192.0.2.25", "any", "any", fixedAddress("198.51.100.25", "")), nil, []string{"198.51.100.25/32 firewall-nat, outbound servers"}, ""},
		{"both ways for one service", natRule("mail", "in", "out", "192.0.2.25", "any", "service-https", fixedAddress("198.51.100.25", "<bi-directional>yes</bi-directional>")), nil, nil, "it is for one service"},
		{"both ways for a partner", natRule("mail", "in", "out", "192.0.2.25", "203.0.113.1", "any", fixedAddress("198.51.100.25", "<bi-directional>yes</bi-directional>")), nil, nil, "it is for some partners only"},
		{"both ways without a server", natRule("mail", "in", "out", "any", "any", "any", fixedAddress("198.51.100.25", "<bi-directional>yes</bi-directional>")), nil, nil, "it names no server"},
		{"for any address", natRule("a", "out", "out", "any", "any", "service-https", toServer("192.0.2.1", "")), nil, nil, "there is no public address to name"},
		{"both source and destination", inbound("a", "any", "service-https", toServer("192.0.2.1", "")+pool), []string{"a: 6 198.51.100.80:443 > 192.0.2.1:443"}, []string{ownRange, poolRange}, ""},
	})
}

// A range that keeps its address, and the ways in which a rule above changes a part of it.
func TestFreeOfNAT(t *testing.T) {
	users := natRule("users", "in", "out", "any", "any", "any", pool)
	own := natRule("own", "in", "out", "203.0.113.0/26", "any", "any", "")
	unknown := strings.NewReplacer("dynamic-ip>", "persistent-dynamic-ip-and-port>").Replace(pool)
	checkSuggestions(t, []suggested{
		{"a part is translated above", natRule("part", "in", "out", "203.0.113.0/28", "any", "any", pool) + own, nil, []string{poolRange}, `the rule "part" above it translates 203.0.113.0/26 or a part of it`},
		{"another range is translated above", natRule("other", "in", "out", "203.0.113.64/28", "any", "any", pool) + own, nil, []string{poolRange, registered}, ""},
		{"for one service", natRule("own", "in", "out", "203.0.113.0/26", "any", "service-https", "") + users, nil, []string{poolRange}, ""},
		{"a kind of NAT that flo does not know", natRule("new", "in", "out", "any", "any", "any", unknown) + own + natRule("guests", "guests", "out", "any", "any", "any", pool), nil, []string{poolRange}, `Rule "new" of vsys1: it changes the source in a way that flo does not know, "persistent-dynamic-ip-and-port"`},
		{"IPv6 prefixes above", natRule("six", "in", "out", "2001:db8:1::/48", "any", "any", "<nat-type>nptv6</nat-type>") + own + users, nil, []string{registered, poolRange}, "between IPv4 and IPv6"},
		{"halves of all addresses", natRule("own", "in", "out", "203.0.113.0/26", "0.0.0.0/1</member><member>128.0.0.0/1", "any", "") + users, nil, []string{registered, poolRange}, ""},
	})
}

func TestPools(t *testing.T) {
	const second = "198.51.100.64/28 firewall-nat, outbound user pool"
	interfaceOnly := func(address string) string {
		return `<source-translation><dynamic-ip-and-port><interface-address><interface>ethernet1/1</interface>` + address + `</interface-address></dynamic-ip-and-port></source-translation>`
	}
	fallback := func(more string) string {
		return strings.Replace(pool, "</dynamic-ip>", "<fallback>"+more+"</fallback></dynamic-ip>", 1)
	}
	users := func(source, more string) string { return natRule("users", "in", "out", source, "any", "any", more) }
	checkSuggestions(t, []suggested{
		{"a fallback pool", users("any", fallback("<translated-address><member>198.51.100.64/28</member></translated-address>")), nil, []string{poolRange, second}, ""},
		{"a fallback to an interface", users("any", fallback("<interface-address><interface>ethernet1/1</interface><ip>198.51.100.9/24</ip></interface-address>")), nil, []string{poolRange, "198.51.100.9/32 firewall-nat, outbound user pool"}, ""},
		{"a floating address", users("any", interfaceOnly("<floating-ip>198.51.100.9</floating-ip>")), nil, []string{"198.51.100.9/32 firewall-nat, outbound user pool"}, ""},
		{"an object for all addresses", systems(`<address><entry name="all-v4"><ip-netmask>0.0.0.0/0</ip-netmask></entry></address>`, users("all-v4", pool)), nil, []string{poolRange}, ""},
		{"a pool that names one of its addresses", users("any", strings.Replace(pool, "198.51.100.0/28", "198.51.100.1/28", 1)), nil, []string{poolRange}, ""},
	})
}

// The rules of the parent of a device group come first, and its objects are those of the group.
func TestPanoramaParents(t *testing.T) {
	rules := func(where, name, service, server string) string {
		return `<` + where + `><nat><rules>` + inbound(name, "any", service, toServer(server, "")) + `</rules></nat></` + where + `>`
	}
	config := `<config><shared><pre-rulebase><nat><rules>` + inbound("shared", "any", "tcp/22", spread) + `</rules></nat></pre-rulebase></shared><devices><entry name="d"><device-group>
		<entry name="branch">` + rules("pre-rulebase", "child", "any", "Server") + rules("post-rulebase", "child after", "udp/53", "Server") + `</entry>
		<entry name="all"><address><entry name="Server"><ip-netmask>192.0.2.2</ip-netmask></entry></address>` + rules("pre-rulebase", "parent", "service-https", "192.0.2.1") + rules("post-rulebase", "parent after", "udp/54", "192.0.2.1") + `</entry>
		</device-group></entry></devices><readonly><devices><entry name="d"><device-group><entry name="branch"><parent-dg>all</parent-dg></entry><entry name="all"><parent-dg>branch</parent-dg></entry></device-group></entry></devices></readonly></config>`
	x, err := ExtractPaloAlto(strings.NewReader(strings.Replace(config, "<entry name=\"all\"><parent-dg>branch</parent-dg></entry>", "", 1)), noon)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, r := range x.Rules[:6] {
		order = append(order, r.Firewall+" "+r.Name+" "+strings.Join(append(r.DestinationTo, r.LeftOut...), " "))
	}
	same(t, "rules from the top down", order, []string{"branch shared 192.0.2.224-192.0.2.231", "branch parent 192.0.2.1", "branch child 192.0.2.2", "branch child after 192.0.2.2", "branch parent after 192.0.2.1", "all shared 192.0.2.224-192.0.2.231"})
	if _, err := ExtractPaloAlto(strings.NewReader(config), noon); err != nil { // a circle ends
		t.Error(err)
	}
}

// Each group has a parent of its own, and gets what all of them say.
func TestPanoramaGrandparents(t *testing.T) {
	groups, parents := "", ""
	for i := range 3 {
		groups += fmt.Sprintf(`<entry name="g%d"><pre-rulebase><nat><rules>%s</rules></nat></pre-rulebase></entry>`, i, inbound(fmt.Sprint("r", i), "any", "any", spread))
		parents += fmt.Sprintf(`<entry name="g%d"><parent-dg>g%d</parent-dg></entry>`, i, i+1)
	}
	x, err := ExtractPaloAlto(strings.NewReader(`<config><devices><entry name="d"><device-group>`+groups+`</device-group></entry></devices><readonly><devices><entry name="d"><device-group>`+parents+`</device-group></entry></devices></readonly></config>`), noon)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, r := range x.Rules {
		order = append(order, r.Firewall+" "+r.Name)
	}
	same(t, "rules", order, []string{"g0 r2", "g0 r1", "g0 r0", "g1 r2", "g1 r1", "g2 r2"})
}

func TestConfigurationLimits(t *testing.T) {
	members := func(n int) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, "<member>192.0.2.%d/32</member><member>2001:db8::%x</member>", i%256, i)
		}
		return b.String()
	}
	ports := strings.TrimSuffix(strings.Repeat("443,", maxMembers+1), ",")
	zones := strings.Repeat("</member><member>in", maxMembers)
	checkSuggestions(t, []suggested{
		{"a group of too many", systems(`<address-group><entry name="many"><static>`+members(maxMembers)+`</static></entry></address-group>`, natRule("a", "in", "out", "many", "any", "any", pool)), nil, nil, "it names more than 5000 objects"},
		{"a service with too many ports", systems(`<service><entry name="many"><protocol><tcp><port>`+ports+`</port></tcp></protocol></entry></service>`, inbound("a", "any", "many", toServer("192.0.2.1", ""))), nil, nil, "it names more than 5000 addresses or services"},
		{"too many zones", natRule("a", "in"+zones, "out", "any", "any", "any", pool), nil, nil, "it names more than 5000 zones"},
	})
	rule := inbound("a", "any", "any", spread)
	shared := `<config><shared><pre-rulebase><nat><rules>` + strings.Repeat(rule, 250) + `</rules></nat></pre-rulebase></shared><devices><entry name="d"><device-group>` + strings.Repeat(`<entry name="g"/>`, 81) + `</device-group></entry></devices></config>`
	if _, err := ExtractPaloAlto(strings.NewReader(shared), noon); err == nil || !strings.Contains(err.Error(), "20250 NAT rules") || !strings.Contains(err.Error(), "the effective configuration of one firewall") {
		t.Errorf("too many rules: %v", err)
	}
}

// written writes rules as flo firewall extract does.
func written(t *testing.T, rules ...NATRule) io.Reader {
	t.Helper()
	raw, err := json.Marshal(Extract{Format: extractFormat, Made: noon, Rules: rules})
	if err != nil {
		t.Fatal(err)
	}
	return strings.NewReader(string(raw))
}

// A small file cannot make flo fill the memory: it stops at the limit, and not after all the work.
func TestFirewallLimits(t *testing.T) {
	out := []string{"out"}
	bomb := NATRule{Firewall: "v", Name: "a", From: out, To: out, Source: []string{"any"}, Destination: []string{"198.51.100.0/24"}, DestinationNAT: "fixed", DestinationTo: []string{"192.0.2.0/24"}}
	for i := range 255 {
		bomb.Services = append(bomb.Services, fmt.Sprintf("tcp/%d-%d", i*256+1, i*256+256))
	}
	fits := bomb
	fits.Services = bomb.Services[:3] // 196,608 ports
	pools := NATRule{Name: "a", SourceNAT: "dynamic"}
	for i := range settings.MaxEntries/30 + 1 {
		pools.SourceTo = append(pools.SourceTo, fmt.Sprintf("2001:db8::%x:1-2001:db8::%x:fffe", i, i)) // 30 prefixes
	}
	for name, c := range map[string]struct {
		in   io.Reader
		want string
	}{
		"many ports":      {written(t, fits), ""},
		"too many ports":  {written(t, bomb), "more than 200000 ports"},
		"too many ranges": {written(t, pools), "names more than 5000"},
		"too many public": {written(t, NATRule{Name: "a", SourceNAT: "dynamic", SourceTo: pools.SourceTo[:4000]}, NATRule{Name: "a", SourceNAT: "dynamic", SourceTo: pools.SourceTo[4000:]}), "more than 200000 public ranges"},
		"too many rules":  {io.MultiReader(strings.NewReader(`{"format":"`+extractFormat+`","nat_rules":[`), &endless{text: "{},"}), "more than 20000 NAT rules"},
		"too many zones":  {written(t, NATRule{Name: "a", From: slices.Repeat(out, maxMembers+1)}), "names more than 5000 zones"},
		"too large":       {io.MultiReader(strings.NewReader(`{"format":"`), &endless{text: "x"}), "not the output of flo firewall extract"},
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, err := ReadFirewall(t.Context(), c.in, noon)
		runtime.ReadMemStats(&after)
		if (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
		if took := (after.TotalAlloc - before.TotalAlloc) >> 20; took > 1500 {
			t.Errorf("%s: it took %d MB", name, took)
		}
	}
}

func TestRulesNameTooMuch(t *testing.T) {
	x := &Extract{Rules: []NATRule{{Name: "a", Source: slices.Repeat([]string{"10.0.0.1-10.255.255.254"}, maxNamed/46+1)}}}
	if _, _, err := x.Suggest(t.Context()); err == nil || !strings.Contains(err.Error(), "more than 1000000 ranges") {
		t.Error(err)
	}
}

// Rules that are held against all rules above them, and a limit of time that stops this.
func TestManyRules(t *testing.T) {
	x := &Extract{Made: noon, Rules: []NATRule{{Name: "users", From: []string{"in"}, To: []string{"out"}, Source: []string{"10.0.0.0/8"}, SourceNAT: "dynamic", SourceTo: []string{"198.51.100.1"}}}}
	for i := range 10_000 {
		a := NATRule{Name: "a", From: []string{"in"}, To: []string{"out"}, SourceNAT: "dynamic", SourceTo: []string{"198.51.100.1"}}
		b := NATRule{Name: "b", From: []string{"in"}, To: []string{"out"}}
		for j := range 40 {
			a.Source, b.Source = append(a.Source, fmt.Sprintf("192.0.2.%d", j)), append(b.Source, fmt.Sprintf("203.0.113.%d", j))
		}
		a.Services = []string{fmt.Sprintf("tcp/%d", i+1)}
		x.Rules = append(x.Rules, a, b)
	}
	begin := time.Now()
	got, _, err := x.Suggest(t.Context())
	if err != nil || len(got.Ranges) != 41 {
		t.Fatalf("%v, %v", got, err)
	}
	if took := time.Since(begin); took > 30*time.Second {
		t.Errorf("it took %s", took)
	}
	ended, stop := context.WithCancel(t.Context())
	stop()
	_, _, err = x.Suggest(ended)
	_, err2 := ReadFirewall(ended, written(t, x.Rules[0]), noon)
	for _, err := range []error{err, err2} {
		if err == nil || !strings.Contains(err.Error(), "too long to compare") {
			t.Errorf("without time: %v", err)
		}
	}
}

func TestNotesHaveALimit(t *testing.T) {
	x := &Extract{Made: noon}
	for i := range maxNotes + 1 {
		x.Rules = append(x.Rules, NATRule{Name: fmt.Sprint(i), LeftOut: []string{"it is made up"}})
	}
	if _, notes, err := x.Suggest(t.Context()); err != nil || len(notes) != maxNotes {
		t.Errorf("%d notes, %v", len(notes), err)
	}
}

// A mapping holds from the time of the file on, so the file must have a right one.
func TestFirewallTime(t *testing.T) {
	rule := NATRule{Name: "a", From: []string{"any"}, To: []string{"any"}, Destination: []string{"198.51.100.80"}, Services: []string{"tcp/443"}, DestinationNAT: "fixed", DestinationTo: []string{"192.0.2.1"}}
	for made, want := range map[time.Time]string{{}: "does not say when it was made", noon.Add(-time.Hour): "", noon.Add(time.Minute): "", noon.Add(2 * time.Hour): "2026-12-26 14:00:00, which is still to come"} {
		raw, _ := json.Marshal(Extract{Format: extractFormat, Made: made, Rules: []NATRule{rule}})
		got, err := ReadFirewall(t.Context(), strings.NewReader(string(raw)), noon)
		if (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", made, err, want)
		}
		if err == nil && (got.Servers[0].From.After(noon) || made.Before(noon) && !got.Servers[0].From.Equal(made)) {
			t.Errorf("%s: the server begins at %s", made, got.Servers[0].From)
		}
	}
}

// A schedule publishes without a person, and a wrong scope changes what counts as outside.
func TestAFirewallIsNoSource(t *testing.T) {
	if _, err := New(Source{Kind: "palo-alto", Name: "Firewall", Address: "/firewall.json"}, nil); err == nil || !strings.Contains(err.Error(), "flo import palo-alto FILE") {
		t.Errorf("a source of the kind palo-alto: %v", err)
	}
}
