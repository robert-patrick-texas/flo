package connect

import (
	"fmt"
	"iter"
	"net/netip"
	"slices"

	"github.com/gaissmai/bart"

	"github.com/robert-patrick-texas/flo/internal/settings"
)

// The firewall takes the first rule that matches, from the top down. So what a rule says holds only where no rule above it
// takes the same traffic, whether flo can use that rule or not.

// maxNamed is how many prefixes all rules together may name.
const maxNamed = 1_000_000

var errNamed = fmt.Errorf("the NAT rules name more than %d ranges, which is the most that flo takes: give the configuration of one firewall", maxNamed)

// match has the addresses of a rule, read once. every is true for any address of IPv4 or IPv6, and where flo could not read the
// address.
type match struct {
	source, destination           []netip.Prefix
	everySource, everyDestination bool
	clients                       []string // the zones, or any, from which the Internet can meet the rule
}

// everywhere stands for any address.
var everywhere = []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0"), netip.MustParsePrefix("::/0")}

// matched reads the addresses that a rule compares with, however large.
func matched(texts []string) (out []netip.Prefix, every bool) {
	for _, t := range texts {
		if p, err := netip.ParsePrefix(t); err == nil {
			out = append(out, p.Masked())
		} else if p, err := settings.ParseRange(t); err == nil {
			out = append(out, p...)
		}
	}
	if len(out) == 0 || slices.Contains(texts, anything) {
		return everywhere, true
	}
	has := func(text string) bool { return slices.Contains(out, netip.MustParsePrefix(text)) }
	return out, has("0.0.0.0/0") || has("::/0") || has("0.0.0.0/1") && has("128.0.0.0/1")
}

// readMatches reads the addresses of all rules, and finds the zones that lead to the Internet: where users get an address of the
// Internet, the zone behind the rule does.
func (s *suggestion) readMatches() error {
	named := 0
	for _, r := range s.rules {
		if !s.going() {
			return s.err
		}
		var m match
		m.source, m.everySource = matched(r.Source)
		m.destination, m.everyDestination = matched(r.Destination)
		if named += len(m.source) + len(m.destination); named > maxNamed {
			return errNamed
		}
		s.matches = append(s.matches, m)
		if r.SourceNAT == "dynamic" && slices.ContainsFunc(addresses(r.SourceTo), func(p netip.Prefix) bool { return public(p.Addr()) }) {
			for _, zone := range r.To {
				s.outside[place{r.Firewall, zone}] = zone != anything
			}
		}
	}
	for i, r := range s.rules {
		for _, zone := range r.From {
			// A server of the enterprise has its public address in the zone from which its clients come.
			if zone == anything || s.outside[place{r.Firewall, zone}] || slices.Contains(r.To, zone) {
				s.matches[i].clients = append(s.matches[i].clients, zone)
			}
		}
	}
	return nil
}

// taker is a rule as the rules below meet it: what it takes, they never see.
type taker struct {
	rule     int
	from, to []string
	services []service // nil: all
}

func (t *taker) same(u *taker) bool {
	return slices.Equal(t.from, u.from) && slices.Equal(t.to, u.to) && (t.services == nil) == (u.services == nil) && slices.Equal(t.services, u.services)
}

func (t *taker) meets(from, to []string) bool { return meet(t.from, from) && meet(t.to, to) }

// takes says that the rule is for a port, or for a part of all ports (0).
func (t *taker) takes(protocol uint8, port uint16) bool {
	return t.services == nil || slices.ContainsFunc(t.services, func(s service) bool {
		return s.protocol == protocol && (port == 0 || s.first <= int(port) && int(port) <= s.last)
	})
}

func meet(a, b []string) bool {
	return slices.Contains(a, anything) || slices.Contains(b, anything) || slices.ContainsFunc(a, func(zone string) bool { return slices.Contains(b, zone) })
}

// takers finds rules by address.
type takers struct{ bart.Table[[]*taker] }

func (t *takers) add(where []netip.Prefix, r *taker) {
	for _, p := range where {
		have, _ := t.Get(p)
		if !slices.ContainsFunc(have, r.same) { // the first of two that are the same takes all
			t.Insert(p, append(have, r))
		}
	}
}

// over gives the rules for a range, for what is around it and for the parts of it.
func (t *takers) over(p netip.Prefix) iter.Seq[*taker] {
	return func(yield func(*taker) bool) {
		for _, parts := range []iter.Seq2[netip.Prefix, []*taker]{t.Supernets(p), t.Subnets(p)} {
			for _, list := range parts {
				for _, r := range list {
					if !yield(r) {
						return
					}
				}
			}
		}
	}
}

// above has the rules of one firewall that stand above the rule at hand.
type above struct {
	clients   takers // rules that the Internet meets, by the public address
	sent, got takers // rules that translate a range toward every partner, or from every partner
}

func (s *suggestion) above(firewall string) *above {
	if s.over[firewall] == nil {
		s.over[firewall] = new(above)
	}
	return s.over[firewall]
}

// passed puts a rule above all that follow.
func (s *suggestion) passed(at int) {
	r, m, up := &s.rules[at], &s.matches[at], s.above(s.rules[at].Firewall)
	services := parseServices(r.Services)
	translates := r.SourceNAT != "" || r.DestinationNAT != "" || len(r.LeftOut) > 0
	if translates && m.everyDestination {
		up.sent.add(m.source, &taker{at, r.From, r.To, nil})
	}
	if translates && m.everySource {
		up.got.add(m.destination, &taker{at, r.From, r.To, nil})
	}
	// Where a rule for some clients leaves the destination alone, only the others reach a server: the rule below still names it.
	leads := r.DestinationNAT != "" || len(r.LeftOut) > 0
	internet := m.everySource || slices.ContainsFunc(m.source, func(p netip.Prefix) bool { return public(p.Addr()) })
	if m.clients != nil && internet && (leads || m.everySource) {
		up.clients.add(m.destination, &taker{at, m.clients, r.To, services})
	}
	if r.SourceNAT == "both-ways" {
		names, _ := matched(r.SourceTo)
		up.clients.add(names, &taker{at, []string{anything}, r.To, services})
	}
}

// translated gives the first rule above that translates a part of a range, or may do so.
func (s *suggestion) translated(at int, p netip.Prefix) string {
	r, first := &s.rules[at], at
	up := s.above(r.Firewall)
	for _, list := range []*takers{&up.sent, &up.got} {
		for t := range list.over(p) {
			if t.rule < first && t.meets(r.From, r.To) {
				first = t.rule
			}
		}
	}
	if first == at {
		return ""
	}
	return s.rules[first].Name
}

// decide gives the rules above that take clients of a public address, from the top down.
func (s *suggestion) decide(at int, clients []string, name netip.Addr) (out []*taker) {
	r := &s.rules[at]
	for t := range s.above(r.Firewall).clients.over(netip.PrefixFrom(name, name.BitLen())) {
		if t.meets(clients, r.To) {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b *taker) int { return a.rule - b.rule })
	return out
}

// going says why the work must stop.
func (s *suggestion) going() bool {
	if s.err == nil && s.ctx.Err() != nil {
		s.err = errSlow
	}
	return s.err == nil
}
