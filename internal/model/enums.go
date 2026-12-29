package model

import (
	"fmt"
	"slices"
	"strings"
)

// Each list below is stored as a number and written as a word. The place in the list of words is the
// number, so a word is only ever added at the end. Number 0 has no word: it is a field nobody set.

func word(words []string, v uint8) string {
	if int(v) < len(words) && v > 0 {
		return words[v]
	}
	return fmt.Sprintf("unknown(%d)", v)
}

func toText(what string, words []string, v uint8) ([]byte, error) {
	if v == 0 || int(v) >= len(words) {
		return nil, fmt.Errorf("%s has no value %d", what, v)
	}
	return []byte(words[v]), nil
}

func fromText(what string, words []string, text []byte) (uint8, error) {
	if i := slices.Index(words, string(text)); i > 0 {
		return uint8(i), nil
	}
	return 0, fmt.Errorf("%q is not a %s: use one of %s", text, what, strings.Join(words[1:], ", "))
}

// Mark says how a stored record counts.
type Mark uint8

const (
	Counted Mark = 1 // adds to the totals of the enterprise
	Kept    Mark = 2 // stored for the views of a router, an interface and a path
	Outside Mark = 3 // seen outside the firewall: adds to the outside totals only
	Extra   Mark = 4 // metered at the other end of the router than its input interface says (D-66), multicast that leaves, or an amount that cannot be: in no summary at all. RouterMinute.Unmetered says when the end that counts has no record
)

var markWords = []string{"", "counted", "kept", "outside", "extra"}

func (m Mark) String() string               { return word(markWords, uint8(m)) }
func (m Mark) MarshalText() ([]byte, error) { return toText("mark", markWords, uint8(m)) }
func (m *Mark) UnmarshalText(t []byte) error {
	v, err := fromText("mark", markWords, t)
	*m = Mark(v)
	return err
}

// Role says what is on the far side of an interface. It decides which records count.
type Role uint8

const (
	RoleNotSet   Role = 1 // nobody has said it yet: kept, and listed on the Data quality page
	RoleHosts    Role = 2 // users or servers: arriving traffic is counted
	RoleCloud    Role = 3 // a cloud network: counted
	RoleFirewall Role = 4 // the Internet firewall, seen from inside: counted when the source is outside
	RoleWAN      Role = 5 // the WAN: kept
	RoleRouter   Role = 6 // another router of the enterprise: kept
	RoleOutside  Role = 7 // the Internet, seen from outside the firewall: outside totals only
	RoleUnused   Role = 8 // nothing: kept, and reported. Also for input interface 0, the router itself, which is not reported
	RoleTunnel   Role = 9 // a tunnel that this router ends: kept. The outer packet arrived on another interface
)

var roleWords = []string{"", "not-set", "hosts", "cloud", "firewall", "wan", "router", "outside", "unused", "tunnel"}

func (r Role) String() string               { return word(roleWords, uint8(r)) }
func (r Role) MarshalText() ([]byte, error) { return toText("role", roleWords, uint8(r)) }
func (r *Role) UnmarshalText(t []byte) error {
	v, err := fromText("role", roleWords, t)
	*r = Role(v)
	return err
}

// Entry says that traffic can be counted when it arrives on such an interface. A router with one or
// more of them is a counting router: its silence makes totals incomplete.
func (r Role) Entry() bool { return r == RoleHosts || r == RoleCloud || r == RoleFirewall }

// Scope says where an address is routed and whether the firewall translates it.
type Scope uint8

const (
	ScopePrivate       Scope = 1 // not routed on the Internet
	ScopeRegistered    Scope = 2 // registered, used only inside
	ScopeRegisteredRaw Scope = 3 // registered, passes the firewall without NAT
	ScopeFirewallNAT   Scope = 4 // the firewall's own addresses for NAT: seen only outside
	ScopeInternet      Scope = 5 // everybody else
	ScopeNone          Scope = 6 // multicast, broadcast or link-local
)

var scopeWords = []string{"", "private", "registered-internal", "registered-no-nat", "firewall-nat", "internet", "none"}

func (s Scope) String() string               { return word(scopeWords, uint8(s)) }
func (s Scope) MarshalText() ([]byte, error) { return toText("scope", scopeWords, uint8(s)) }
func (s *Scope) UnmarshalText(t []byte) error {
	v, err := fromText("scope", scopeWords, t)
	*s = Scope(v)
	return err
}

// Outside is the one rule for "outside the enterprise": the scope is internet. The role firewall counts by it, the
// summary outside holds what it says, and the traffic group Enterprise is all the rest (Members.Enterprise).
func (s Scope) Outside() bool { return s == ScopeInternet }

// Enterprise says that the address can belong to a host of the enterprise: for host_5m and for reverse DNS. It is
// not the opposite of Outside: the firewall's NAT addresses and multicast are neither.
func (s Scope) Enterprise() bool { return s >= ScopePrivate && s <= ScopeRegisteredRaw }

// Initiator says which end of a record started the conversation.
type Initiator uint8

const (
	BySource      Initiator = 1
	ByDestination Initiator = 2
	ByUnknown     Initiator = 3
)

var initiatorWords = []string{"", "source", "destination", "unknown"}

func (i Initiator) String() string { return word(initiatorWords, uint8(i)) }
func (i Initiator) MarshalText() ([]byte, error) {
	return toText("initiator", initiatorWords, uint8(i))
}
func (i *Initiator) UnmarshalText(t []byte) error {
	v, err := fromText("initiator", initiatorWords, t)
	*i = Initiator(v)
	return err
}

// Direction is seen from the thing that a row is about: a site, a host or an interface.
type Direction uint8

const (
	In  Direction = 1 // toward it: for an interface, traffic that arrives on it
	Out Direction = 2 // from it: for an interface, traffic that leaves by it
)

var directionWords = []string{"", "in", "out"}

func (d Direction) String() string { return word(directionWords, uint8(d)) }
func (d Direction) MarshalText() ([]byte, error) {
	return toText("direction", directionWords, uint8(d))
}
func (d *Direction) UnmarshalText(t []byte) error {
	v, err := fromText("direction", directionWords, t)
	*d = Direction(v)
	return err
}

// SiteKind says what a site is. It ranks the two ends of a flow when nothing is selected.
type SiteKind uint8

const (
	FieldSite  SiteKind = 1
	DataCenter SiteKind = 2
	Gateway    SiteKind = 3 // a data center that is also an Internet gateway, or a gateway alone
)

var siteKindWords = []string{"", "field", "data-center", "gateway"}

func (k SiteKind) String() string { return word(siteKindWords, uint8(k)) }
func (k SiteKind) MarshalText() ([]byte, error) {
	return toText("kind of site", siteKindWords, uint8(k))
}
func (k *SiteKind) UnmarshalText(t []byte) error {
	v, err := fromText("kind of site", siteKindWords, t)
	*k = SiteKind(v)
	return err
}
