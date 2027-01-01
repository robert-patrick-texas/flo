package enrich

import (
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

// The network of contract/flows.md, once in IPv4 and once in IPv6.

const at = 1_798_279_200_000 // 2026-12-26 10:00:00 UTC

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

var sites = []string{"outside", "unknown", "none", "S01", "S02", "S05", "S10", "DC1", "CLOUD", "S99", "DMZ1", "VPN1", "S06"}

func siteID(code string) uint32 {
	i := slices.Index(sites, code)
	if i < 3 {
		return uint32(i + 1) // the fixed numbers
	}
	return uint32(98 + i)
}

func siteCode(id uint32) string {
	if id < model.FirstNumber {
		return sites[id-1]
	}
	return sites[id-98]
}

// hosts are the ends of the flows, in IPv4 and in IPv6.
var hosts = map[string][2]string{
	"s01": {"198.18.1.9", "2001:db8:1::9"}, "s01b": {"198.18.1.130", "2001:db8:1:2::9"}, "s02": {"198.18.2.9", "2001:db8:2::9"},
	"s06": {"198.18.6.9", "2001:db8:6::9"}, "s06b": {"198.18.6.200", "2001:db8:6:4::9"}, "s06pub": {"192.0.2.6", "2001:db8:a6::6"},
	"s10": {"198.18.10.9", "2001:db8:10::9"}, "dc": {"198.18.200.9", "2001:db8:200::9"}, "cloud": {"198.18.220.9", "2001:db8:220::9"},
	"s99": {"198.18.99.9", "2001:db8:99::9"}, "net": {"203.0.113.9", "2001:db8:ffff::9"}, "partner": {"198.18.240.9", "fd00:240::9"},
	"dmz": {"198.18.201.9", "2001:db8:201::9"}, "vpn": {"198.18.202.9", "2001:db8:202::9"},
	"stray": {"198.19.200.9", "fd00:99::9"}, "group": {"239.1.2.3", "ff05::123"},
	"nat": {"198.51.100.9", "2001:db8:f::9"}, "published": {"198.51.100.80", "2001:db8:f::80"}, "s05pub": {"192.0.2.5", "2001:db8:a5::5"},
	"s02pub": {"192.0.2.2", "2001:db8:a2::2"}, "s02tunnel": {"198.18.2.1", "2001:db8:2::1"}, "dctunnel": {"198.18.200.1", "2001:db8:200::1"},
}

// device is a router with the roles of its interfaces 1, 2 and so on.
type device struct {
	name, site string
	roles      []model.Role
}

const (
	fromHosts, fromCloud, firewall = model.RoleHosts, model.RoleCloud, model.RoleFirewall
	wan, link, tunnel, outer       = model.RoleWAN, model.RoleRouter, model.RoleTunnel, model.RoleOutside
)

var devices = []device{
	{"s01-r01", "S01", []model.Role{fromHosts, wan}}, {"s01-r02", "S01", []model.Role{fromHosts, wan}}, {"s02-r01", "S02", []model.Role{fromHosts, wan}},
	{"s05-r01", "S05", []model.Role{fromHosts, wan, firewall}}, {"s10-core", "S10", []model.Role{fromHosts, link}}, {"s10-edge", "S10", []model.Role{link, wan}},
	{"hub", "DC1", []model.Role{fromHosts, wan, link, link, tunnel}}, {"inside", "DC1", []model.Role{link, firewall}},
	{"edge1", "DC1", []model.Role{outer, outer, link}}, {"edge2", "DC1", []model.Role{outer, outer, link}}, {"cloud-edge", "DC1", []model.Role{fromCloud, link}},
	{"s06-r01", "S06", []model.Role{fromHosts, fromHosts, tunnel, firewall}}, // it measures both directions on its LANs, and nothing on the other two
}

func routerID(name string) uint32 {
	return uint32(301 + slices.IndexFunc(devices, func(d device) bool { return d.name == name }))
}

// addressOf gives the address of an interface: its own, or the link-local one that IPv6 routers use between them.
func addressOf(router string, index uint32, six bool) netip.Addr {
	if six {
		return netip.MustParseAddr(fmt.Sprintf("fe80::%d:%d", routerID(router), index))
	}
	return netip.AddrFrom4([4]byte{198, 19, byte(routerID(router) - 300), byte(index)})
}

func network(t testing.TB) *model.Settings {
	t.Helper()
	s := &model.Settings{Format: model.SettingsFormat, Version: 57}
	for _, code := range sites[3:] {
		x := model.Site{ID: siteID(code), Code: code, Kind: model.FieldSite}
		if code == "DMZ1" || code == "VPN1" {
			x.Gateways = []uint32{siteID("DC1")}
		}
		s.Sites = append(s.Sites, x)
	}
	for _, d := range devices {
		id := routerID(d.name)
		s.Routers = append(s.Routers, model.Router{ID: id, Name: d.name, Site: siteID(d.site)})
		for i, role := range d.roles {
			n, measured := uint32(i+1), ""
			if d.site == "S06" && role != fromHosts {
				measured = model.MeasuredLeaving
			}
			s.Interfaces = append(s.Interfaces, model.Interface{ID: id*10 + n, Router: id, Role: role, Measured: measured, Indexes: []model.IndexPeriod{{Index: n, From: time.UnixMilli(0)}},
				Addresses: []netip.Addr{addressOf(d.name, n, false), addressOf(d.name, n, true)}})
		}
	}
	var rows []model.SourceRange
	for _, r := range []struct{ prefix, site, scope string }{
		{"198.18.1.0/24", "S01", ""}, {"2001:db8:1::/48", "S01", ""}, {"198.18.2.0/24", "S02", ""}, {"2001:db8:2::/48", "S02", ""},
		{"198.18.5.0/24", "S05", ""}, {"198.18.6.0/24", "S06", ""}, {"2001:db8:6::/48", "S06", ""}, {"192.0.2.6/32", "S06", "registered-no-nat"}, {"2001:db8:a6::/48", "S06", "registered-no-nat"},
		{"198.18.10.0/24", "S10", ""}, {"2001:db8:10::/48", "S10", ""}, {"198.18.99.0/24", "S99", ""}, {"2001:db8:99::/48", "S99", ""},
		{"198.18.200.0/24", "DC1", ""}, {"2001:db8:200::/48", "DC1", ""}, {"198.18.220.0/24", "CLOUD", ""}, {"2001:db8:220::/48", "CLOUD", ""},
		{"198.18.201.0/24", "DMZ1", ""}, {"2001:db8:201::/48", "DMZ1", ""}, {"198.18.202.0/24", "VPN1", ""}, {"2001:db8:202::/48", "VPN1", ""},
		{"192.0.2.5/32", "S05", "registered-no-nat"}, {"2001:db8:a5::/48", "S05", "registered-no-nat"},
		{"192.0.2.2/32", "S02", "registered-no-nat"}, {"2001:db8:a2::/48", "S02", "registered-no-nat"},
		{"198.51.100.0/24", "DC1", "firewall-nat"}, {"2001:db8:f::/48", "DC1", "firewall-nat"},
		{"198.18.240.0/24", "", "internet"}, {"fd00:240::/32", "", "internet"},
	} {
		row := model.SourceRange{Source: "CSV", Prefix: netip.MustParsePrefix(r.prefix)}
		if r.site != "" {
			row.Site = &r.site
		}
		if r.scope != "" {
			row.Scope = new(model.Scope)
			if err := row.Scope.UnmarshalText([]byte(r.scope)); err != nil {
				t.Fatal(err)
			}
		}
		rows = append(rows, row)
	}
	s.Ranges = publish(t, rows, s)
	s.Categories = []model.Category{{ID: 101, Name: "Web browsing", Rules: []model.Rule{{Number: 501, Protocols: []uint8{6}, Ports: []model.PortRange{{From: 443, To: 443}}}}}}
	return s
}

// publish makes ranges of what the sources say, as the worker does.
func publish(t testing.TB, rows []model.SourceRange, names *model.Settings) []model.Range {
	t.Helper()
	merged, _, err := ranges.MergeRanges(rows, names)
	if err != nil {
		t.Fatal(err)
	}
	for i := range merged {
		merged[i].Number = uint32(1000 + i)
	}
	ranges.Finish(merged, nil)
	return merged
}

func enricher(t testing.TB, s *model.Settings) *Enricher {
	t.Helper()
	e, err := newEnricher(s, quiet, 1<<12)
	if err != nil {
		t.Fatal(err)
	}
	return e
}
