package query

import (
	"math/bits"
	"math/rand/v2"
	"net/netip"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// The network of contract/flows.md, small enough to work out by hand: S01, S02 and S05 are field sites, and DC1 is a
// gateway with a hub, an inside router and an Internet edge router. S99 has no router in flo.
const (
	s01, s02, s05, s99, dc1             = 101, 102, 105, 199, 201
	r01, r02, r05, hub, inside, edge    = 301, 302, 305, 311, 312, 313
	west, east                          = 101, 102
	ops, field, partner                 = 101, 102, 103
	contractors                         = 101
	web, backup                         = 101, 102
	rangeS01, rangeContract, rangeS02   = 1001, 1002, 1003
	rangeS05, rangeS99, rangeDC1, nat   = 1005, 1009, 1011, 1012
	microsoft                           = 1301
	enterprise, business, other, theNet = 100, 101, 102, 103
)

var (
	now   = time.Date(2026, 12, 26, 15, 2, 20, 0, time.UTC) // Settled: 15:00
	begin = now.Add(-5 * 24 * time.Hour).Truncate(time.Hour)
)

func prefix(s string) netip.Prefix { return netip.MustParsePrefix(s) }
func ip(s string) netip.Addr       { return netip.MustParseAddr(s) }

// line makes an interface whose index is the last digit of its ID.
func line(id, router uint32, name string, role model.Role) model.Interface {
	return model.Interface{ID: id, Router: router, Name: name, Role: role, Speed: 1e9, Addresses: []netip.Addr{ip("198.18.250.1")},
		Indexes: []model.IndexPeriod{{Index: id % 10, From: begin.AddDate(-1, 0, 0)}}}
}

func settings() *model.Settings {
	old := begin.AddDate(-1, 0, 0)
	site := func(id uint32, code string, region uint32, kind model.SiteKind) model.Site {
		return model.Site{ID: id, Code: code, Name: "Example " + code, Region: region, Kind: kind}
	}
	rng := func(n uint32, p string, site, org, label uint32, scope model.Scope) model.Range {
		return model.Range{Number: n, Prefix: prefix(p), Parent: model.RangeUnassigned, Since: old, Site: site, Scope: scope, Class: model.ClassInternal, Organization: org, Label: label}
	}
	s := &model.Settings{Format: model.SettingsFormat, Version: 57,
		Regions: []model.Region{{ID: west, Name: "West"}, {ID: east, Name: "East"}},
		Sites: []model.Site{site(s01, "S01", west, model.FieldSite), site(s02, "S02", west, model.FieldSite), site(s05, "S05", east, model.FieldSite),
			site(s99, "S99", east, model.FieldSite), site(dc1, "DC1", east, model.Gateway)},
		Organizations: []model.Organization{{ID: ops, Code: "ops", Name: "Operations"}, {ID: field, Code: "ops-field", Name: "Field operations", Parent: ops}, {ID: partner, Code: "partner-a", Name: "Example partner"}},
		Labels:        []model.Label{{ID: contractors, Name: "Contractors", Slug: "contractors"}},
		Providers:     []model.Provider{{Number: microsoft, Name: "Microsoft 365", Slug: "microsoft-365", Prefixes: []netip.Prefix{prefix("203.0.113.0/28")}}},
		Categories:    []model.Category{{ID: web, Name: "Web browsing", Slug: "web-browsing", Slot: 4, Rules: []model.Rule{{Number: 500, Ports: []model.PortRange{{From: 443, To: 443}}}}}, {ID: backup, Name: "Backup", Slug: "backup", Slot: 6}},
		Tags:          []model.Tag{{ID: 101, Name: "Teams unmarked", Slug: "teams-unmarked"}},
	}
	contract := rng(rangeContract, "198.18.1.128/25", s01, partner, contractors, model.ScopePrivate)
	contract.Parent = rangeS01
	s.Ranges = []model.Range{rng(rangeS01, "198.18.1.0/24", s01, field, 0, model.ScopePrivate), contract, rng(rangeS02, "198.18.2.0/24", s02, field, 0, model.ScopePrivate),
		rng(rangeS05, "198.18.5.0/24", s05, ops, 0, model.ScopePrivate), rng(rangeS99, "198.18.99.0/24", s99, 0, 0, model.ScopePrivate),
		rng(rangeDC1, "198.18.200.0/24", dc1, 0, 0, model.ScopePrivate), rng(nat, "198.51.100.0/28", dc1, 0, 0, model.ScopeFirewallNAT)}
	for _, r := range []struct {
		id, site uint32
		name     string
	}{{r01, s01, "s01-wan-r01"}, {r02, s02, "s02-wan-r01"}, {r05, s05, "s05-wan-r01"}, {hub, dc1, "dc1-hub-r01"}, {inside, dc1, "dc1-inside-r01"}, {edge, dc1, "dc1-inet-r01"}} {
		s.Routers = append(s.Routers, model.Router{ID: r.id, Name: r.name, Site: r.site})
	}
	s.Interfaces = []model.Interface{line(3011, r01, "Te0/0/0", model.RoleWAN), line(3012, r01, "Te0/0/1", model.RoleHosts), line(3021, r02, "Te0/0/0", model.RoleWAN), line(3022, r02, "Te0/0/1", model.RoleHosts),
		line(3051, r05, "Te0/0/0", model.RoleWAN), line(3052, r05, "Te0/0/1", model.RoleHosts), line(3111, hub, "Te0/0/0", model.RoleWAN), line(3112, hub, "Te0/0/1", model.RoleHosts), line(3113, hub, "Te0/0/2", model.RoleRouter),
		line(3121, inside, "Te0/0/0", model.RoleRouter), line(3122, inside, "Te0/0/1", model.RoleFirewall), line(3131, edge, "Te0/0/0", model.RoleOutside), line(3132, edge, "Te0/0/1", model.RoleOutside)}
	s.Circuits = []model.Circuit{{ID: 801, Name: "S01 main", Carrier: "Example Carrier", Interface: 3011, RateIn: 1e9, RateOut: 1e9}, {ID: 802, Name: "S02 main", Carrier: "Other Carrier", Interface: 3021}}
	s.Groups = []model.Group{{ID: enterprise, Name: "Enterprise", Slug: "enterprise", Order: 1, Includes: model.Members{Enterprise: true}},
		{ID: business, Name: "Internet business", Slug: "internet-business", Order: 2, Includes: model.Members{Providers: []uint32{microsoft}}},
		{ID: other, Name: "Internet other", Slug: "internet-other", Order: 3, Rest: true, Excludes: model.Members{Groups: []uint32{enterprise, business}}},
		{ID: theNet, Name: "Internet", Slug: "internet", Order: 4, Rest: true, Excludes: model.Members{Groups: []uint32{enterprise}}}}
	return s
}

// host is an address with the facts that the collector would give it.
type host struct {
	addr netip.Addr
	model.Facts
}

func hostOf(s *model.Settings, a netip.Addr) host {
	h := host{a, model.Facts{Range: model.RangeInternet, Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassInternet, AS: 64500}}
	if prefix("203.0.113.0/28").Contains(a) {
		h.Range, h.AS = microsoft, 64501
	}
	if a.IsMulticast() {
		h.Facts = model.Facts{Range: model.RangeNone, Site: model.SiteNone, Scope: model.ScopeNone, Class: model.ClassInternal}
	}
	if a.IsPrivate() {
		h.Facts = model.Facts{Range: model.RangeUnassigned, Site: model.SiteUnknown, Scope: model.ScopePrivate, Class: model.ClassInternal}
	}
	best := -1
	for _, r := range s.Ranges {
		if r.Prefix.Contains(a) && r.Prefix.Bits() > best {
			best = r.Prefix.Bits()
			h.Facts = model.Facts{Range: r.Number, Site: r.Site, Scope: r.Scope, Class: r.Class}
		}
	}
	return h
}

// talk is one direction of a conversation: one transfer, that each router on the way sends in one record.
type talk struct {
	src, dst       host
	sport, dport   uint16
	proto          uint8
	app            uint16
	bytes, packets uint64
	from, to       int64 // ms
	started        model.Initiator
	tags           []uint32
}

// lineOf gives the parts of a site's router: its number, and whether it is the center.
func lineOf(site uint32) uint32 {
	return map[uint32]uint32{s01: r01, s02: r02, s05: r05}[site]
}

// flows gives what each router on the way sends: contract/flows.md.
func (t talk) flows() []model.Flow {
	hop := func(router, in, out uint32, role model.Role, mark model.Mark) model.Flow {
		return model.Flow{Record: model.Record{Router: router, Start: t.from, End: t.to, Exported: t.to + 1000, Received: t.to + 1100, Src: t.src.addr, Dst: t.dst.addr, SrcPort: t.sport, DstPort: t.dport,
			Protocol: t.proto, Bytes: t.bytes, Packets: t.packets, InIf: in, OutIf: out}, SrcFacts: t.src.Facts, DstFacts: t.dst.Facts, InRole: role, Mark: mark, Category: t.app, Rule: 500, Initiator: t.started, Tags: t.tags, Settings: 57}
	}
	from, to := t.src.Site, t.dst.Site
	var out []model.Flow
	switch {
	case lineOf(from) != 0 && from == to, lineOf(from) != 0 && to == model.SiteNone:
		return []model.Flow{hop(lineOf(from), 2, 2, model.RoleHosts, model.Counted)}
	case lineOf(from) != 0:
		out = append(out, hop(lineOf(from), 2, 1, model.RoleHosts, model.Counted))
	case from == dc1:
		out = append(out, hop(hub, 2, 1, model.RoleHosts, model.Counted))
	}
	switch {
	case lineOf(to) != 0 && from == model.SiteOutside:
		out = append(out, hop(inside, 2, 1, model.RoleFirewall, model.Counted), hop(hub, 3, 1, model.RoleRouter, model.Kept), hop(lineOf(to), 1, 2, model.RoleWAN, model.Kept))
		seen := hop(edge, 1, 2, model.RoleOutside, model.Outside)
		seen.Dst, seen.DstFacts = ip("198.51.100.1"), model.Facts{Range: nat, Site: dc1, Scope: model.ScopeFirewallNAT, Class: model.ClassInternal}
		out = append(out, seen)
	case lineOf(to) != 0:
		out = append(out, hop(lineOf(to), 1, 2, model.RoleWAN, model.Kept))
	case to == dc1:
		out = append(out, hop(hub, 1, 2, model.RoleWAN, model.Kept))
	case to == model.SiteOutside:
		out = append(out, hop(hub, 1, 3, model.RoleWAN, model.Kept), hop(inside, 1, 2, model.RoleRouter, model.Kept))
		seen := hop(edge, 2, 1, model.RoleOutside, model.Outside)
		seen.Src, seen.SrcFacts = ip("198.51.100.1"), model.Facts{Range: nat, Site: dc1, Scope: model.ScopeFirewallNAT, Class: model.ClassInternal}
		out = append(out, seen)
	}
	return out
}

// share is the amount that belongs to [from, to): the difference of two running totals.
func share(amount uint64, start, end, from, to int64) uint64 {
	upTo := func(at int64) uint64 {
		switch {
		case at <= start:
			return 0
		case at >= end:
			return amount
		}
		hi, lo := bits.Mul64(amount, uint64(at-start))
		q, _ := bits.Div64(hi, lo, uint64(end-start))
		return q
	}
	return upTo(to) - upTo(from)
}

// talks makes n transfers in both directions over the last hours, between hosts of all kinds.
func talks(s *model.Settings, n int, over time.Duration, seed uint64) []talk {
	r := rand.New(rand.NewPCG(seed, 1))
	var ours, theirs []host
	for _, a := range []string{"198.18.1.10", "198.18.1.11", "198.18.1.200", "198.18.2.10", "198.18.2.11", "198.18.5.10", "198.18.200.5", "198.18.200.6"} {
		ours = append(ours, hostOf(s, ip(a)))
	}
	for _, a := range []string{"203.0.113.5", "203.0.113.200", "198.51.100.77"} {
		theirs = append(theirs, hostOf(s, ip(a)))
	}
	var out []talk
	last := now.Add(-3 * time.Minute).UnixMilli()
	for range n {
		a, b := ours[r.IntN(len(ours))], ours[r.IntN(len(ours))]
		if r.IntN(3) == 0 {
			b = theirs[r.IntN(len(theirs))]
		}
		if a.addr == b.addr || a.Site == dc1 { // a server only answers, as most do
			continue
		}
		t := talk{src: a, dst: b, sport: uint16(50000 + r.IntN(1000)), dport: []uint16{443, 445, 53}[r.IntN(3)], proto: []uint8{6, 6, 17}[r.IntN(3)], app: []uint16{web, backup, model.Unclassified}[r.IntN(3)], started: model.BySource}
		t.bytes, t.packets = 1+r.Uint64N(1<<uint(5+r.IntN(40))), 1+r.Uint64N(5000)
		length := []int64{0, 7, 59_999, 60_000, 61_001, 1_800_000, 3_600_000}[r.IntN(7)]
		t.to = last - r.Int64N(over.Milliseconds())
		t.from = t.to - length
		if r.IntN(4) == 0 {
			t.tags = []uint32{101}
		}
		back := t
		back.src, back.dst, back.sport, back.dport = t.dst, t.src, t.dport, t.sport
		back.bytes, back.packets, back.started = 1+r.Uint64N(1<<33), 1+r.Uint64N(9000), model.ByDestination
		out = append(out, t, back)
	}
	return out
}
