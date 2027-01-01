package connect

import (
	"cmp"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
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
		Parents []struct {
			Name   string `xml:"name,attr"`
			Parent string `xml:"parent-dg"`
		} `xml:"readonly>devices>entry>device-group>entry"`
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
		Floating  string   `xml:"interface-address>floating-ip"` // of a pair of firewalls
		Fallback  *paPool  `xml:"fallback"`                      // for when the pool is used up
	}
	paSource struct {
		Pool       *paPool `xml:"dynamic-ip-and-port"`
		PoolNoPort *paPool `xml:"dynamic-ip"`
		Static     *struct {
			Address string `xml:"translated-address"`
			Both    string `xml:"bi-directional"`
		} `xml:"static-ip"`
		Others []struct {
			XMLName xml.Name
		} `xml:",any"`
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
		SourceNAT   *paSource `xml:"source-translation"`
		Fixed       *paTarget `xml:"destination-translation"`
		Spread      *paTarget `xml:"dynamic-destination-translation"`
	}
)

// ExtractPaloAlto takes the NAT rules out of an XML configuration of a Palo Alto firewall or of Panorama. An error never
// quotes the file.
func ExtractPaloAlto(in io.Reader, now time.Time) (*Extract, error) {
	config, err := readConfig(xml.NewDecoder(&limited{in, maxFile, tooLarge(maxFile)}))
	if err != nil {
		return nil, err
	}
	stacks := config.stacks()
	total := 0
	for _, stack := range stacks {
		for _, s := range stack {
			total += len(s.Before) + len(s.Rules) + len(s.After)
		}
	}
	if total > maxRules {
		return nil, fmt.Errorf("the configuration gives %d NAT rules, and flo takes %d. Each virtual system and device group also gets the rules that it shares with others. Give the effective configuration of one firewall", total, maxRules)
	}
	out := &Extract{Format: extractFormat, Made: now.UTC().Truncate(time.Second), Rules: []NATRule{}}
	for _, stack := range stacks {
		names, firewall := objects(stack), cmp.Or(stack[len(stack)-1].Name, "shared")
		add := func(rules []paRule) {
			for _, r := range rules {
				if r.Disabled != "yes" {
					out.Rules = append(out.Rules, names.rule(firewall, r))
				}
			}
		}
		for _, s := range stack {
			add(s.Before)
		}
		for _, s := range slices.Backward(stack) { // only the last has rules of its own between those of Panorama
			add(s.Rules)
			add(s.After)
		}
	}
	if len(out.Rules) == 0 {
		return nil, errors.New("the configuration has no NAT rule that is in use. Where Panorama manages the firewall, some rules exist only there: give the effective configuration, or that of Panorama")
	}
	return out, nil
}

// stacks gives what each firewall gets, from the widest scope to its own: what is shared, the parents of a device group of Panorama,
// and the group.
func (c *paConfig) stacks() (out [][]*paScope) {
	groups, parent := map[string]*paScope{}, map[string]string{}
	for i := range c.Devices {
		for j := range c.Devices[i].Groups {
			g := &c.Devices[i].Groups[j]
			groups[g.Name] = g
		}
	}
	for _, p := range c.Parents {
		parent[p.Name] = p.Parent
	}
	for i := range c.Devices {
		d := &c.Devices[i]
		for j := range d.Systems {
			out = append(out, []*paScope{&c.Shared, &d.Systems[j]})
		}
		for j := range d.Groups {
			stack := []*paScope{&d.Groups[j]}
			for up := groups[parent[d.Groups[j].Name]]; up != nil && !slices.Contains(stack, up); up = groups[parent[up.Name]] {
				stack = append(stack, up)
			}
			slices.Reverse(stack)
			out = append(out, slices.Insert(stack, 0, &c.Shared))
		}
	}
	if len(out) == 0 {
		return [][]*paScope{{&c.Shared}}
	}
	return out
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

// objects reads the objects of some scopes. What a narrow scope says wins over a wide one.
func objects(scopes []*paScope) *names {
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
	if len(out) > maxMembers {
		return nil, fmt.Sprintf("it names more than %d addresses or services", maxMembers)
	}
	return out, ""
}

// rule turns a rule into what flo keeps of it.
func (n *names) rule(firewall string, r paRule) NATRule {
	out := NATRule{Firewall: firewall, Name: r.Name, From: r.From, To: r.To, Services: []string{}}
	addresses := func(list ...string) []string {
		found, why := resolve(list, n.addresses, n.groups, literalAddress)
		if why != "" {
			out.LeftOut = append(out.LeftOut, why)
		}
		return found
	}
	if len(r.From) > maxMembers || len(r.To) > maxMembers {
		out.From, out.To = []string{anything}, []string{anything}
		out.LeftOut = append(out.LeftOut, fmt.Sprintf("it names more than %d zones", maxMembers))
	}
	if r.Kind != "" && r.Kind != "ipv4" {
		out.LeftOut = append(out.LeftOut, "it translates between IPv4 and IPv6, or prefixes of IPv6")
		if r.Kind == "nptv6" { // so that it stands above no rule for IPv4
			out.Source, out.Destination = []string{"::/0"}, []string{"::/0"}
		}
		return out
	}
	out.Source, out.Destination = addresses(r.Source...), addresses(r.Destination...)
	services, why := resolve([]string{strings.TrimSpace(r.Service)}, n.services, n.serviceGroups, literalService)
	if out.Services = services; why != "" {
		out.LeftOut = append(out.LeftOut, why)
	}
	if r.SourceNAT != nil {
		out.source(r.SourceNAT, n, addresses)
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

func (r *NATRule) source(s *paSource, n *names, addresses func(...string) []string) {
	switch {
	case s.Static != nil:
		r.SourceNAT, r.SourceTo = "static", addresses(s.Static.Address)
		if s.Static.Both == "yes" {
			r.SourceNAT = "both-ways"
		}
	case s.Pool != nil || s.PoolNoPort != nil:
		r.SourceNAT = "dynamic"
		for pool := cmp.Or(s.Pool, s.PoolNoPort); pool != nil; pool = pool.Fallback {
			if pool.Interface != "" {
				r.SourceTo = append(r.SourceTo, interfaceAddress(r, pool, n)...)
				continue
			}
			r.SourceTo = append(r.SourceTo, addresses(pool.Addresses...)...)
		}
	case len(s.Others) > 0:
		r.LeftOut = append(r.LeftOut, fmt.Sprintf("it changes the source in a way that flo does not know, %.50q. Add the addresses that it gives to your ranges with the scope firewall-nat", s.Others[0].XMLName.Local))
	}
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
func interfaceAddress(r *NATRule, pool *paPool, n *names) []string {
	text := cmp.Or(pool.IP, pool.Floating)
	if own := n.addresses[text]; len(own) == 1 {
		text = own[0]
	}
	text, _, _ = strings.Cut(text, "/")
	if text, ok := literalAddress(text); ok && text != anything {
		return []string{text}
	}
	r.LeftOut = append(r.LeftOut, "it uses the address of the interface "+pool.Interface+", and the rule does not say which. Add that address to your ranges with the scope firewall-nat")
	return nil
}
