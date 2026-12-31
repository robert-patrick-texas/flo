package connect

import (
	"context"
	"fmt"
	"maps"
	"net/netip"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

const (
	// maxNotes is how many notes a person can still read.
	maxNotes = 1000
	// maxPairs is how many addresses one rule can map, and how many ports of one range.
	maxPairs = 256
)

type (
	place struct{ firewall, zone string }
	// door is a public address with a protocol. Behind it, port 0 is all ports.
	door struct {
		address  netip.Addr
		protocol uint8
	}
	// lead is a server that a rule names. gone: it does not hold for every client, so flo does not suggest it.
	lead struct {
		model.ImportedServer
		rule int
		gone bool
	}
	// reach is how the clients of a rule come to one public address: past the rules above that take some of them.
	reach struct {
		rule    int
		clients []string
		first   []*taker
	}
)

// suggestion collects what the rules say.
type suggestion struct {
	ctx     context.Context
	rules   []NATRule
	matches []match
	outside map[place]bool // zones that lead to the Internet
	over    map[string]*above
	behind  map[door]map[uint16]*lead
	order   []*lead
	ranges  map[netip.Prefix]bool
	out     *model.Import
	notes   []string
	err     error // a limit was reached
}

// Suggest gives the published servers and the ranges, and notes of what it left out and why.
func (x *Extract) Suggest(ctx context.Context) (*model.Import, []string, error) {
	s := &suggestion{ctx: ctx, rules: x.Rules, outside: map[place]bool{}, over: map[string]*above{}, behind: map[door]map[uint16]*lead{}, ranges: map[netip.Prefix]bool{},
		out: &model.Import{Servers: []model.ImportedServer{}, Ranges: []model.SourceRange{}}}
	if err := s.readMatches(); err != nil {
		return nil, nil, err
	}
	for i, r := range x.Rules {
		switch {
		case len(r.LeftOut) > 0:
			for _, why := range r.LeftOut {
				s.note(i, "%s", why)
			}
		case r.DestinationNAT != "":
			s.published(i)
		case r.SourceNAT == "both-ways":
			s.bothWays(i)
		case r.SourceNAT != "":
			s.pool(&x.Rules[i])
			s.hidden(i)
		default:
			s.untranslated(i)
		}
		if s.passed(i); !s.going() {
			return nil, nil, s.err
		}
	}
	for _, l := range s.order {
		if !l.gone {
			l.From = x.Made // older flows keep the older mapping
			s.out.Servers = append(s.out.Servers, l.ImportedServer)
		}
	}
	return s.out, s.notes, nil
}

func (s *suggestion) note(at int, format string, args ...any) {
	r := &s.rules[at]
	text := fmt.Sprintf("Rule %q of %s: %s.", r.Name, r.Firewall, fmt.Sprintf(format, args...))
	if n := len(s.notes); n < maxNotes && (n == 0 || s.notes[n-1] != text) {
		s.notes = append(s.notes, text)
	}
}

// scope suggests a scope for public ranges. The first rule that names a range decides.
func (s *suggestion) scope(list []netip.Prefix, scope model.Scope, function string) {
	for _, p := range list {
		if !public(p.Addr()) || s.ranges[p] {
			continue
		}
		if s.ranges[p] = true; len(s.ranges) > settings.MaxEntries {
			s.err = fmt.Errorf("the NAT rules name more than %d public ranges, which is the most that flo takes", settings.MaxEntries)
			return
		}
		r := model.SourceRange{Prefix: p, Scope: &scope}
		if function != "" {
			r.Function = &function
		}
		s.out.Ranges = append(s.out.Ranges, r)
	}
}

const publishedServers = "published servers"

// pool takes the addresses that the firewall gives to what goes out: to users, or to one server.
func (s *suggestion) pool(r *NATRule) {
	function := "outbound user pool"
	if r.SourceNAT == "static" {
		function = "outbound servers"
	}
	s.scope(addresses(r.SourceTo), model.ScopeFirewallNAT, function)
}

// published takes a rule that leads clients to a server.
func (s *suggestion) published(at int) {
	r, m := &s.rules[at], &s.matches[at]
	names := addresses(r.Destination)
	switch {
	case m.clients == nil:
		s.note(at, "its clients come from inside, or from a zone that flo does not know as one of the Internet, so it publishes nothing")
	case m.everyDestination:
		s.note(at, "it changes the destination of all addresses, so there is no public address to name")
	case r.DestinationNAT == "spread":
		s.scope(names, model.ScopeFirewallNAT, cut(r.Name, 64))
		s.note(at, "it spreads clients over several servers, and flo cannot tell which one served a client")
	case !m.everySource:
		s.scope(names, model.ScopeFirewallNAT, publishedServers)
		s.note(at, "it is for some clients only, and flo names a server for all clients or none")
	default:
		s.pairs(at, m.clients, names, addresses(r.DestinationTo), r.PortTo)
	}
	if r.SourceNAT == "dynamic" || r.SourceNAT == "static" {
		s.pool(r)
	}
}

func cut(text string, most int) string {
	if letters := []rune(text); len(letters) > most {
		return string(letters[:most])
	}
	return text
}

// bothWays takes a server that has one public address for all it sends and gets. Its clients can come from any zone.
func (s *suggestion) bothWays(at int) {
	r, m := &s.rules[at], &s.matches[at]
	switch {
	case m.everySource:
		s.note(at, "it names no server")
	case !m.everyDestination:
		s.note(at, "it is for some partners only, and flo names a server for all clients or none")
	case parseServices(r.Services) != nil:
		s.note(at, "it is for one service of the way out, and flo cannot tell what comes in")
	default:
		s.pairs(at, []string{anything}, addresses(r.SourceTo), addresses(r.Source), 0)
	}
}

// pairs maps each public address to its server: the first to the first, or all to one.
func (s *suggestion) pairs(at int, clients []string, from, to []netip.Prefix, port uint16) {
	names, servers := hosts(from), hosts(to)
	if len(names) == 0 || len(servers) == 0 || len(servers) != len(names) && len(servers) != 1 {
		s.note(at, "its public addresses and its servers do not match one to one, or are more than %d", maxPairs)
		return
	}
	s.scope(from, model.ScopeFirewallNAT, publishedServers)
	services := s.rules[at].Services
	if parseServices(services) == nil {
		services = []string{"tcp/0-65535", "udp/0-65535"}
	}
	for i, name := range names {
		if !public(name) {
			s.note(at, "%s is a private address, so nobody on the Internet reaches it", name)
			continue
		}
		server := servers[min(i, len(servers)-1)]
		r := reach{at, clients, s.decide(at, clients, name)}
		for _, text := range services {
			if s.ports(r, model.ImportedServer{PublicAddress: name, ServerAddress: server, ServerPort: port}, text); !s.going() {
				return
			}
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

// ports adds the mapping of one address for one service. The server has the port where the rule leads, or 0 for the same port.
func (s *suggestion) ports(r reach, server model.ImportedServer, text string) {
	service, _ := parseService(text)
	last, port := service.last, server.ServerPort
	switch {
	case service.first == 0 && port != 0:
		s.note(r.rule, "it leads all ports to port %d, so flo cannot tell what the clients use", port)
		return
	case service.first == 0:
		last = 0
	case last-service.first >= maxPairs:
		s.note(r.rule, "the service %s has more than %d ports", text, maxPairs)
		return
	}
	server.Name, server.Protocol = s.rules[r.rule].Name, service.protocol
	for p := service.first; p <= last && s.err == nil; p++ {
		if server.PublicPort = uint16(p); port == 0 {
			server.ServerPort = uint16(p)
		}
		s.put(r, server, text)
	}
}

// put adds a mapping. A rule above that takes the port decides, even one that flo cannot use. Two firewalls have no order, and two
// rules for other zones neither: where they lead one public port to two servers, flo takes neither.
func (s *suggestion) put(r reach, server model.ImportedServer, text string) {
	at := door{server.PublicAddress, server.Protocol}
	if s.behind[at] == nil {
		s.behind[at] = map[uint16]*lead{}
	}
	leads := s.behind[at]
	if s.decided(r, leads, server, text) {
		return
	}
	now := &lead{ImportedServer: server, rule: r.rule}
	near := []*lead{leads[0], leads[server.PublicPort]}
	if server.PublicPort == 0 {
		near = nil
		for _, port := range slices.Sorted(maps.Keys(leads)) { // the notes have one order
			near = append(near, leads[port])
		}
	}
	for _, have := range near {
		switch {
		case have == nil:
		case have.gone || !agree(have, &server):
			if !have.gone {
				s.note(r.rule, "it leads clients of %s, %s, to another server than the rule %q does, so flo takes neither", server.PublicAddress, text, have.Name)
			}
			have.gone, now.gone = true, true
		case have.PublicPort == 0 || server.PublicPort != 0:
			return
		default:
			have.gone = true // the mapping of all ports says the same
		}
	}
	leads[server.PublicPort] = now
	if s.order = append(s.order, now); len(s.order) > settings.MaxEntries {
		s.err = fmt.Errorf("the NAT rules publish more than %d ports, which is the most that flo takes", settings.MaxEntries)
	}
}

// decided says that a rule above takes this port.
func (s *suggestion) decided(r reach, leads map[uint16]*lead, server model.ImportedServer, text string) bool {
	for _, t := range r.first {
		if !t.takes(server.Protocol, server.PublicPort) {
			continue
		}
		for _, port := range []uint16{server.PublicPort, 0} {
			have := leads[port]
			switch {
			case have == nil || have.rule != t.rule:
			case agree(have, &server):
				return true
			case !holds(t.from, r.clients): // some of the clients pass it by, and reach the server of this rule
				have.gone = true
			}
		}
		s.note(r.rule, "the rule %q above it decides for clients of %s, %s, so flo does not name this server for them", s.rules[t.rule].Name, server.PublicAddress, text)
		return true
	}
	return false
}

// holds says that a rule for some zones takes all clients of other zones.
func holds(zones, others []string) bool {
	return slices.Contains(zones, anything) || !slices.ContainsFunc(others, func(z string) bool { return !slices.Contains(zones, z) })
}

// agree says that two mappings lead a client to the same server and port.
func agree(a *lead, b *model.ImportedServer) bool {
	if a.PublicPort == b.PublicPort {
		return a.ServerAddress == b.ServerAddress && a.ServerPort == b.ServerPort
	}
	return a.ServerAddress == b.ServerAddress && a.PublicPort == a.ServerPort && b.PublicPort == b.ServerPort // one of them is for all ports
}

// leads says that one of some zones of a firewall leads to the Internet.
func (s *suggestion) leads(r *NATRule, zones []string) bool {
	return slices.ContainsFunc(zones, func(z string) bool { return s.outside[place{r.Firewall, z}] })
}

// hidden takes global ranges of IPv6 whose addresses the firewall translates on the way to the Internet. Nobody would guess that: without a scope they pass
// with their own (docs/DECISIONS.md, D-75). It is as sure of a rule as untranslated.
func (s *suggestion) hidden(at int) {
	r, m := &s.rules[at], &s.matches[at]
	if parseServices(r.Services) != nil || !m.everyDestination || !s.leads(r, r.To) || s.leads(r, r.From) || slices.Contains(r.From, anything) {
		return
	}
	for _, p := range addresses(r.Source) {
		if p.Addr().Is6() {
			s.scope([]netip.Prefix{p}, model.ScopeRegistered, "")
		}
	}
}

// untranslated takes ranges that keep their address on the Internet. It is sure only of a rule for every partner and every
// service, between the inside and a zone that leads to the Internet.
func (s *suggestion) untranslated(at int) {
	r, m := &s.rules[at], &s.matches[at]
	leads := func(zones []string) bool { return s.leads(r, zones) }
	from, to := leads(r.From) || slices.Contains(r.From, anything), leads(r.To) || slices.Contains(r.To, anything)
	var own []string
	switch {
	case parseServices(r.Services) != nil:
		return
	case !from && leads(r.To) && m.everyDestination:
		own = r.Source
	case leads(r.From) && !to && m.everySource:
		own = r.Destination
	}
	for _, p := range addresses(own) {
		if !public(p.Addr()) {
			continue
		}
		if above := s.translated(at, p); above != "" {
			s.note(at, "the rule %q above it translates %s or a part of it, so flo does not take that range as free of NAT", above, p)
			continue
		}
		s.scope([]netip.Prefix{p}, model.ScopeRegisteredRaw, "")
	}
}
