package connect

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/settings"
)

// The parts of a Palo Alto configuration that flo reads. What is not named here is never kept: users, keys,
// certificates, security rules, and the descriptions and tags that people write.
type (
	paConfig struct {
		Shared  paScope `xml:"shared"`
		Devices []struct {
			Systems []paScope `xml:"vsys>entry"`
			Groups  []paScope `xml:"device-group>entry"` // of Panorama
		} `xml:"devices>entry"`
	}
	paScope struct {
		Name          string      `xml:"name,attr"`
		Addresses     []paAddress `xml:"address>entry"`
		AddressGroups []paGroup   `xml:"address-group>entry"`
		Services      []paService `xml:"service>entry"`
		ServiceGroups []paGroup   `xml:"service-group>entry"`
		Before        []paRule    `xml:"pre-rulebase>nat>rules>entry"`
		Rules         []paRule    `xml:"rulebase>nat>rules>entry"`
		After         []paRule    `xml:"post-rulebase>nat>rules>entry"`
	}
	paAddress struct {
		Name  string `xml:"name,attr"`
		Mask  string `xml:"ip-netmask"`
		Range string `xml:"ip-range"`
	}
	paGroup struct {
		Name    string   `xml:"name,attr"`
		Static  []string `xml:"static>member"`  // of addresses
		Members []string `xml:"members>member"` // of services
	}
	paService struct {
		Name string `xml:"name,attr"`
		TCP  string `xml:"protocol>tcp>port"`
		UDP  string `xml:"protocol>udp>port"`
		SCTP string `xml:"protocol>sctp>port"`
	}
	paPool struct {
		Addresses []string `xml:"translated-address>member"`
		Interface string   `xml:"interface-address>interface"`
		IP        string   `xml:"interface-address>ip"`
	}
	paTarget struct {
		Address string `xml:"translated-address"`
		Port    string `xml:"translated-port"`
	}
	paRule struct {
		Name        string    `xml:"name,attr"`
		Disabled    string    `xml:"disabled"`
		Kind        string    `xml:"nat-type"`
		From        []string  `xml:"from>member"`
		To          []string  `xml:"to>member"`
		Source      []string  `xml:"source>member"`
		Destination []string  `xml:"destination>member"`
		Service     string    `xml:"service"`
		Pool        *paPool   `xml:"source-translation>dynamic-ip-and-port"`
		PoolNoPort  *paPool   `xml:"source-translation>dynamic-ip"`
		Fixed       *paTarget `xml:"destination-translation"`
		Spread      *paTarget `xml:"dynamic-destination-translation"`
		Static      *struct {
			Address string `xml:"translated-address"`
			Both    string `xml:"bi-directional"`
		} `xml:"source-translation>static-ip"`
	}
)

// ExtractPaloAlto takes the NAT rules out of an XML configuration of a Palo Alto firewall or of Panorama. An error never
// quotes the file.
func ExtractPaloAlto(in io.Reader, now time.Time) (*Extract, error) {
	config, err := readConfig(xml.NewDecoder(&limited{in, maxFile, maxFile}))
	if err != nil {
		return nil, err
	}
	var scopes []paScope
	for _, d := range config.Devices {
		scopes = append(append(scopes, d.Systems...), d.Groups...)
	}
	if len(scopes) == 0 {
		scopes = []paScope{{Name: "shared"}}
	}
	out := &Extract{Format: extractFormat, Made: now.UTC().Truncate(time.Second), Rules: []NATRule{}}
	for _, s := range scopes {
		names := objects(config.Shared, s) // what the scope says wins over what is shared
		for _, rules := range [][]paRule{config.Shared.Before, s.Before, s.Rules, s.After, config.Shared.After} {
			for _, r := range rules {
				if r.Disabled != "yes" {
					out.Rules = append(out.Rules, names.rule(s.Name, r))
				}
			}
		}
	}
	switch n := len(out.Rules); {
	case n == 0:
		return nil, errors.New("the configuration has no NAT rule that is in use. Where Panorama manages the firewall, some rules exist only there: give the effective configuration, or that of Panorama")
	case n > maxRules:
		return nil, fmt.Errorf("the configuration has %d NAT rules, and flo takes %d", n, maxRules)
	}
	return out, nil
}

// readConfig goes to the element config: the answer of the API of a firewall has others around it.
func readConfig(d *xml.Decoder) (*paConfig, error) {
	notXML := errors.New("this is not the XML configuration of a Palo Alto firewall. Export it as XML, and not as set commands")
	for {
		token, err := d.Token()
		if err != nil {
			return nil, notXML
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "config" {
			continue
		}
		config := new(paConfig)
		if err := d.DecodeElement(config, &start); err != nil {
			line, _ := d.InputPos()
			return nil, fmt.Errorf("the configuration cannot be read near line %d: is the file whole?", line)
		}
		return config, nil
	}
}

// names finds what an object of the configuration stands for.
type names struct {
	addresses, services map[string][]string // what each object holds
	groups              map[string][]string // members of a group of addresses
	serviceGroups       map[string][]string
}

func objects(scopes ...paScope) *names {
	n := &names{addresses: map[string][]string{}, groups: map[string][]string{}, serviceGroups: map[string][]string{},
		services: map[string][]string{"service-http": {"tcp/80", "tcp/8080"}, "service-https": {"tcp/443"}}} // the firewall has these two built in
	for _, s := range scopes {
		for _, a := range s.Addresses {
			delete(n.groups, a.Name)
			n.addresses[a.Name] = nil
			if text := a.Mask + a.Range; text != "" {
				n.addresses[a.Name] = []string{text}
			}
		}
		for _, g := range s.AddressGroups {
			delete(n.addresses, g.Name)
			n.groups[g.Name] = g.Static
		}
		for _, v := range s.Services {
			delete(n.serviceGroups, v.Name)
			n.services[v.Name] = slices.Concat(servicePorts("tcp", v.TCP), servicePorts("udp", v.UDP), servicePorts("sctp", v.SCTP))
		}
		for _, g := range s.ServiceGroups {
			delete(n.services, g.Name)
			n.serviceGroups[g.Name] = g.Members
		}
	}
	return n
}

func servicePorts(protocol, list string) (out []string) {
	for p := range strings.SplitSeq(list, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, protocol+"/"+p)
		}
	}
	return out
}

// maxMembers is how many addresses or services a rule may name, groups in groups included.
const maxMembers = 5000

// resolve replaces names by what they stand for. why says which one has no fixed value. seen stops a group that
// holds itself.
func resolve(list []string, single, groups map[string][]string, literal func(string) (string, bool)) (out []string, why string) {
	seen := map[string]bool{}
	for queue := list; len(queue) > 0; {
		name := queue[0]
		queue = queue[1:]
		if seen[name] {
			continue
		}
		if seen[name] = true; len(seen) > maxMembers {
			return nil, fmt.Sprintf("it names more than %d objects", maxMembers)
		}
		if members, ok := groups[name]; ok && len(members) > 0 {
			queue = slices.Concat(members, queue)
			continue
		}
		values, ok := single[name]
		if !ok {
			values = []string{name}
		}
		if len(values) == 0 {
			return nil, fmt.Sprintf("the object %q has no fixed value", name)
		}
		for _, v := range values {
			text, ok := literal(v)
			if !ok {
				return nil, fmt.Sprintf("the object %q has no fixed value that flo can read", name)
			}
			out = append(out, text)
		}
	}
	return out, ""
}

// matched reads an address that a rule compares with. There 192.0.2.5/24 is all of 192.0.2.0/24.
func matched(text string) (string, bool) {
	if p, err := netip.ParsePrefix(strings.TrimSpace(text)); err == nil {
		text = p.Masked().String()
	}
	return literalAddress(text)
}

func literalAddress(text string) (string, bool) {
	text = strings.TrimSpace(text)
	if text == anything {
		return text, true
	}
	_, err := settings.ParseRange(text)
	return text, err == nil
}

func literalService(text string) (string, bool) {
	if text == anything {
		return text, true
	}
	_, _, _, ok := parseService(text)
	return text, ok
}

// rule turns a rule into what flo keeps of it.
func (n *names) rule(firewall string, r paRule) NATRule {
	out := NATRule{Firewall: firewall, Name: r.Name, From: r.From, To: r.To, Services: []string{}}
	find := func(list []string, literal func(string) (string, bool)) []string {
		found, why := resolve(list, n.addresses, n.groups, literal)
		if why != "" {
			out.LeftOut = append(out.LeftOut, why)
		}
		return found
	}
	addresses := func(list ...string) []string { return find(list, literalAddress) }
	if r.Kind != "" && r.Kind != "ipv4" {
		out.LeftOut = append(out.LeftOut, "it translates between IPv4 and IPv6, or prefixes of IPv6")
		return out
	}
	out.Source, out.Destination = find(r.Source, matched), find(r.Destination, matched)
	services, why := resolve([]string{strings.TrimSpace(r.Service)}, n.services, n.serviceGroups, literalService)
	if out.Services = services; why != "" {
		out.LeftOut = append(out.LeftOut, why)
	}
	switch {
	case r.Static != nil:
		out.SourceNAT, out.SourceTo = "static", addresses(r.Static.Address)
		if r.Static.Both == "yes" {
			out.SourceNAT = "both-ways"
		}
	case r.Pool != nil || r.PoolNoPort != nil:
		pool := r.Pool
		if pool == nil {
			pool = r.PoolNoPort
		}
		out.SourceNAT, out.SourceTo = "dynamic", addresses(pool.Addresses...)
		if pool.Interface != "" {
			out.SourceTo = interfaceAddress(&out, *pool, n)
		}
	}
	switch {
	case r.Fixed != nil:
		out.DestinationNAT = "fixed"
		out.target(r.Fixed, addresses)
	case r.Spread != nil:
		out.DestinationNAT = "spread"
		out.target(r.Spread, addresses)
	}
	return out
}

func (r *NATRule) target(t *paTarget, addresses func(...string) []string) {
	r.DestinationTo = addresses(t.Address)
	if t.Port != "" {
		port, err := strconv.ParseUint(strings.TrimSpace(t.Port), 10, 16)
		if err != nil {
			r.LeftOut = append(r.LeftOut, "its port is not a number")
		}
		r.PortTo = uint16(port)
	}
}

// interfaceAddress gives the address of the firewall itself, which it lends to users. 192.0.2.1/24 is the address of the
// interface, and not the network around it.
func interfaceAddress(r *NATRule, pool paPool, n *names) []string {
	text := pool.IP
	if own := n.addresses[text]; len(own) == 1 {
		text = own[0]
	}
	text, _, _ = strings.Cut(text, "/")
	if text, ok := literalAddress(text); ok && text != anything {
		return []string{text}
	}
	r.LeftOut = append(r.LeftOut, "it uses the address of the interface "+pool.Interface+", and the rule does not say which: add that address to your ranges with the scope firewall-nat")
	return nil
}
