package connect

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// extractFormat marks the file. Another file is refused: a whole configuration has secrets that flo must never hold.
const extractFormat = "flo-firewall-extract-1"

// Extract is all that flo takes of the configuration of a firewall: the NAT rules that are in use, with the addresses and
// services that they name. The people of the firewall can read it before they send it.
type Extract struct {
	Format string    `json:"format"`
	Made   time.Time `json:"made"`
	Rules  []NATRule `json:"nat_rules"`
}

// NATRule is one rule, from the top down. The names of objects are replaced by what they stand for.
type NATRule struct {
	Firewall    string   `json:"firewall"` // virtual system or device group
	Name        string   `json:"name"`
	From        []string `json:"from"` // zones, or any
	To          []string `json:"to"`
	Source      []string `json:"source"` // addresses, or any
	Destination []string `json:"destination"`
	Services    []string `json:"services"` // tcp/443, udp/5000-5010, or any
	// SourceNAT is dynamic, static or both-ways, and "" for none. DestinationNAT is fixed or spread, over several servers.
	SourceNAT      string   `json:"source_nat,omitempty"`
	SourceTo       []string `json:"source_to,omitempty"`
	DestinationNAT string   `json:"destination_nat,omitempty"`
	DestinationTo  []string `json:"destination_to,omitempty"`
	PortTo         uint16   `json:"port_to,omitempty"`
	// LeftOut says what flo cannot use. A rule with an entry here suggests nothing.
	LeftOut []string `json:"left_out,omitempty"`
}

const (
	anything = "any"
	// maxRules is more than the largest firewall can hold.
	maxRules = 20_000
)

// ReadFirewall reads what flo firewall extract wrote, and suggests published servers and the scopes of ranges. A person
// approves them: a rule can depend on a zone, and flo does not know what the zones are.
func ReadFirewall(in io.Reader) (*model.Import, error) {
	var x Extract
	if err := json.UnmarshalRead(in, &x, json.RejectUnknownMembers(true)); err != nil || x.Format != extractFormat { // the cause can quote the file
		return nil, errors.New("this is not the output of flo firewall extract. flo takes no whole configuration, because it holds passwords and keys: run flo firewall extract CONFIG.xml -o json, and give that file")
	}
	if len(x.Rules) > maxRules {
		return nil, fmt.Errorf("the file has %d NAT rules, and flo takes %d", len(x.Rules), maxRules)
	}
	for i, r := range x.Rules {
		if err := r.check(); err != nil {
			return nil, fmt.Errorf("NAT rule %d of the file %w: write the file again with flo firewall extract", i+1, err)
		}
	}
	out, _ := x.Suggest()
	if len(out.Servers) > maxRanges {
		return nil, fmt.Errorf("the NAT rules publish %d ports, and flo takes %d", len(out.Servers), maxRanges)
	}
	return out, nil
}

// check holds a rule against what ExtractPaloAlto writes. Someone may have changed the file.
func (r *NATRule) check() error {
	for _, list := range [][]string{r.Source, r.Destination, r.SourceTo, r.DestinationTo} {
		for _, text := range list {
			if _, ok := literalAddress(text); !ok {
				return errors.New("holds something that is not an address")
			}
		}
	}
	for _, text := range r.Services {
		if _, ok := literalService(text); !ok {
			return errors.New("holds something that is not a service")
		}
	}
	if len(r.Name) > 120 || !settings.OneLine(r.Name) {
		return errors.New("has no plain name")
	}
	return nil
}

// suggestion collects what the rules say.
type suggestion struct {
	rules   []NATRule
	matches []match         // what each rule compares with
	outside map[string]bool // zones that lead to the Internet
	servers map[mapping]*model.ImportedServer
	order   []mapping
	twice   map[mapping]bool
	ranges  map[netip.Prefix]bool
	out     *model.Import
	notes   []string
}

// match has the addresses of a rule, read once: each rule without NAT is held against all rules above it. every is true for
// any address, and where flo could not read the address.
type match struct {
	source, destination           []netip.Prefix
	everySource, everyDestination bool
}

func newMatch(r *NATRule) match {
	every := func(texts []string) bool { return len(texts) == 0 || slices.Contains(texts, anything) }
	return match{addresses(r.Source), addresses(r.Destination), every(r.Source), every(r.Destination)}
}

// translates says that the rule takes a range from every partner, or toward every partner.
func (m *match) translates(p netip.Prefix) bool {
	holds := func(q netip.Prefix) bool { return q.Bits() <= p.Bits() && q.Contains(p.Addr()) }
	return m.everyDestination && (m.everySource || slices.ContainsFunc(m.source, holds)) || m.everySource && slices.ContainsFunc(m.destination, holds)
}

// Suggest gives the published servers and the ranges, and notes of what it left out and why.
func (x *Extract) Suggest() (*model.Import, []string) {
	s := &suggestion{rules: x.Rules, outside: map[string]bool{}, servers: map[mapping]*model.ImportedServer{}, twice: map[mapping]bool{}, ranges: map[netip.Prefix]bool{},
		out: &model.Import{Servers: []model.ImportedServer{}, Ranges: []model.SourceRange{}}}
	for i := range x.Rules {
		s.matches = append(s.matches, newMatch(&x.Rules[i]))
	}
	for _, r := range x.Rules {
		// Where users get an address of the Internet, the zone behind the rule leads to the Internet.
		if r.SourceNAT == "dynamic" && slices.ContainsFunc(addresses(r.SourceTo), func(p netip.Prefix) bool { return public(p.Addr()) }) {
			for _, zone := range r.To {
				s.outside[zone] = zone != anything
			}
		}
	}
	for i, r := range x.Rules {
		switch {
		case len(r.LeftOut) > 0:
			for _, why := range r.LeftOut {
				s.note(r, "%s", why)
			}
		case r.DestinationNAT != "":
			s.published(r)
		case r.SourceNAT == "both-ways":
			s.bothWays(r)
		case r.SourceNAT != "":
			s.pool(r)
		default:
			s.untranslated(i)
		}
	}
	for _, m := range s.order {
		if server := s.servers[m]; !s.twice[m] {
			server.From = x.Made // older flows keep the older mapping
			s.out.Servers = append(s.out.Servers, *server)
		}
	}
	return s.out, s.notes
}

// maxNotes is how many notes a person can still read.
const maxNotes = 1000

func (s *suggestion) note(r NATRule, format string, args ...any) {
	text := fmt.Sprintf("Rule %q of %s: %s.", r.Name, r.Firewall, fmt.Sprintf(format, args...))
	if n := len(s.notes); n < maxNotes && (n == 0 || s.notes[n-1] != text) {
		s.notes = append(s.notes, text)
	}
}

// addresses reads what Extract holds as text. Each entry was checked when it was written, and when it was read.
func addresses(texts []string) (out []netip.Prefix) {
	for _, t := range texts {
		p, err := settings.ParseRange(t)
		if err == nil {
			out = append(out, p...)
		}
	}
	return out
}

// scope suggests a scope for a public range. The first rule that names the range decides.
func (s *suggestion) scope(p netip.Prefix, scope model.Scope, function string) {
	if !public(p.Addr()) || s.ranges[p] {
		return
	}
	s.ranges[p] = true
	r := model.SourceRange{Prefix: p, Scope: &scope}
	if function != "" {
		r.Function = &function
	}
	s.out.Ranges = append(s.out.Ranges, r)
}

// pool takes the addresses that the firewall gives to users on their way out.
func (s *suggestion) pool(r NATRule) {
	for _, p := range addresses(r.SourceTo) {
		s.scope(p, model.ScopeFirewallNAT, "outbound user pool")
	}
}

// published takes a rule that leads clients to a server.
func (s *suggestion) published(r NATRule) {
	if slices.Contains(r.Destination, anything) {
		s.note(r, "it changes the destination of all addresses, so there is no public address to name")
		return
	}
	if r.DestinationNAT == "spread" {
		for _, p := range addresses(r.Destination) {
			s.scope(p, model.ScopeFirewallNAT, "published servers")
		}
		s.note(r, "it spreads clients over several servers, and flo cannot tell which one served a client")
		return
	}
	s.pairs(r, addresses(r.Destination), addresses(r.DestinationTo), r.Services, r.PortTo)
	if r.SourceNAT == "dynamic" || r.SourceNAT == "static" {
		s.pool(r)
	}
}

// bothWays takes a server that has one public address for all it sends and gets.
func (s *suggestion) bothWays(r NATRule) {
	switch {
	case slices.Contains(r.Source, anything):
		s.note(r, "it names no server")
	case !slices.Contains(r.Services, anything):
		s.note(r, "it is for one service of the way out, and flo cannot tell what comes in")
	default:
		s.pairs(r, addresses(r.SourceTo), addresses(r.Source), r.Services, 0)
	}
}

// maxPairs is how many addresses one rule can map, and how many ports of one range.
const maxPairs = 256

// pairs maps each public address to its server: the first to the first, or all to one.
func (s *suggestion) pairs(r NATRule, from, to []netip.Prefix, services []string, port uint16) {
	names, servers := hosts(from), hosts(to)
	if len(names) == 0 || len(servers) == 0 || len(servers) != len(names) && len(servers) != 1 {
		s.note(r, "its public addresses and its servers do not match one to one, or are more than %d", maxPairs)
		return
	}
	for _, p := range from {
		s.scope(p, model.ScopeFirewallNAT, "published servers")
	}
	for i, name := range names {
		if !public(name) {
			s.note(r, "%s is a private address, so nobody on the Internet reaches it", name)
			continue
		}
		server := servers[min(i, len(servers)-1)]
		if slices.Contains(services, anything) {
			services = []string{"tcp/1-65535", "udp/1-65535"}
		}
		for _, service := range services {
			s.ports(r, name, server, service, port)
		}
	}
}

// hosts gives the single addresses of some ranges, or nil when they are too many.
func hosts(ranges []netip.Prefix) (out []netip.Addr) {
	for _, p := range ranges {
		for a := p.Addr(); p.Contains(a); a = a.Next() {
			if out = append(out, a); len(out) > maxPairs {
				return nil
			}
		}
	}
	return out
}

// ports adds the mapping of one address for one service. port is where the rule leads it, or 0 for the same port.
func (s *suggestion) ports(r NATRule, name, server netip.Addr, service string, port uint16) {
	protocol, first, last, _ := parseService(service)
	switch {
	case first == 0 && port != 0:
		s.note(r, "it leads all ports to port %d, so flo cannot tell what the clients use", port)
		return
	case last-first >= maxPairs:
		s.note(r, "the service %s has more than %d ports", service, maxPairs)
		return
	}
	for p := first; p <= last; p++ {
		to := uint16(p)
		if port != 0 {
			to = port
		}
		s.put(r, model.ImportedServer{Protocol: protocol, PublicAddress: name, PublicPort: uint16(p), ServerAddress: server, ServerPort: to})
	}
}

// put adds a mapping. The firewall takes the first rule that matches. Where two rules lead one public port to two servers,
// the client decides, and flo cannot know: neither is taken.
func (s *suggestion) put(r NATRule, server model.ImportedServer) {
	server.Name = r.Name
	key := mapping{server.PublicAddress, server.Protocol, server.PublicPort}
	if all, ok := s.servers[mapping{key.address, key.protocol, 0}]; ok && key.port != 0 {
		if all.ServerAddress != server.ServerAddress || server.ServerPort != key.port {
			s.note(r, "the rule %q above it takes all ports of %s", all.Name, key.address)
		}
		return
	}
	before, ok := s.servers[key]
	if !ok {
		s.servers[key], s.order = &server, append(s.order, key)
		return
	}
	if (before.ServerAddress != server.ServerAddress || before.ServerPort != server.ServerPort) && !s.twice[key] {
		s.twice[key] = true
		s.note(r, "it leads %s to another server than the rule %q does, so flo takes neither", netip.AddrPortFrom(key.address, key.port), before.Name)
	}
}

// untranslated takes ranges that keep their address on the Internet. It is sure only of a rule for every partner and every
// service, between the inside and a zone that leads to the Internet.
func (s *suggestion) untranslated(at int) {
	r := s.rules[at]
	leads := func(zones []string) bool {
		return slices.ContainsFunc(zones, func(z string) bool { return s.outside[z] })
	}
	from, to := leads(r.From) || slices.Contains(r.From, anything), leads(r.To) || slices.Contains(r.To, anything)
	var own []string
	switch {
	case !slices.Contains(r.Services, anything):
		return
	case !from && leads(r.To) && slices.Contains(r.Destination, anything):
		own = r.Source
	case leads(r.From) && !to && slices.Contains(r.Source, anything):
		own = r.Destination
	}
	for _, p := range addresses(own) {
		if !public(p.Addr()) {
			continue
		}
		if above := s.hiddenBy(at, p); above != "" {
			s.note(r, "the rule %q above it already translates %s", above, p)
			continue
		}
		s.scope(p, model.ScopeRegisteredRaw, "")
	}
}

// hiddenBy gives a rule above that translates a range before the rule at a place sees it, or may do so: a rule that flo cannot
// read whole can hold any address.
func (s *suggestion) hiddenBy(at int, p netip.Prefix) string {
	r := s.rules[at]
	meet := func(a, b []string) bool {
		return slices.Contains(a, anything) || slices.Contains(b, anything) || slices.ContainsFunc(a, func(zone string) bool { return slices.Contains(b, zone) })
	}
	for i, above := range s.rules[:at] {
		if above.Firewall == r.Firewall && (above.SourceNAT != "" || above.DestinationNAT != "") && s.matches[i].translates(p) && meet(above.From, r.From) && meet(above.To, r.To) {
			return above.Name
		}
	}
	return ""
}

// parseService reads tcp/443 or udp/5000-5010. All ports of a protocol are the port 0.
func parseService(text string) (protocol uint8, first, last int, ok bool) {
	name, ports, _ := strings.Cut(text, "/")
	from, to, dash := strings.Cut(ports, "-")
	if !dash {
		to = from
	}
	first, err1 := strconv.Atoi(from)
	last, err2 := strconv.Atoi(to)
	protocol, ok = protocols[name]
	if !ok || err1 != nil || err2 != nil || first < 0 || last < max(first, 1) || last > 65535 {
		return 0, 0, 0, false
	}
	if first <= 1 && last == 65535 {
		return protocol, 0, 0, true
	}
	return protocol, first, last, first > 0
}

var protocols = map[string]uint8{"tcp": 6, "udp": 17, "sctp": 132}
