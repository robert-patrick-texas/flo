// Package fake has one stand-in for each interface between the parts of flo, and a small made-up network
// for them. The mock API serves the same network. Nothing that ships imports this package.
package fake

import (
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

var states = []string{"Alabama", "Arizona", "Arkansas", "Colorado", "Florida", "Georgia", "Idaho", "Illinois", "Iowa", "Kansas",
	"Kentucky", "Maine", "Michigan", "Montana", "Nevada", "Ohio", "Oregon", "Texas", "Utah", "Virginia"}

// Start is when the made-up settings were published.
var Start = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

const (
	firstSite   = model.FirstNumber + 1 // S01 is 101
	fieldSites  = 100
	firstCenter = firstSite + fieldSites // DC1 is 201
)

// Network makes settings with 100 field sites, 5 data centers, and one range and router for each. Every
// call gives a new copy.
func Network() *model.Settings {
	s := &model.Settings{Format: model.SettingsFormat, Version: 57, PublishedAt: Start}
	for i, name := range []string{"West", "Central", "East", "South"} {
		s.Regions = append(s.Regions, model.Region{ID: uint32(101 + i), Name: name})
	}
	for i := range uint32(fieldSites) {
		addSite(s, firstSite+i, fmt.Sprintf("S%02d", i+1), states[i%20], model.FieldSite)
	}
	for i := range uint32(5) {
		kind := model.DataCenter
		if i < 2 {
			kind = model.Gateway
		}
		addSite(s, firstCenter+i, fmt.Sprintf("DC%d", i+1), fmt.Sprintf("Data center %d", i+1), kind)
	}
	s.Organizations = []model.Organization{{ID: 101, Code: "ops", Name: "Operations"}, {ID: 102, Code: "ops-field", Name: "Field operations", Parent: 101}, {ID: 103, Code: "partner-a", Name: "Example partner"}}
	s.Labels = []model.Label{{ID: 101, Name: "Contractors", Slug: "contractors"}, {ID: 102, Name: "Voice", Slug: "voice"}}
	for i, p := range []string{"Microsoft 365", "AWS", "Google", "Cloudflare"} {
		s.Providers = append(s.Providers, model.Provider{Number: uint32(1301 + i), Name: p, Slug: model.Slug(p), Order: i,
			Prefixes: []netip.Prefix{netip.PrefixFrom(netip.AddrFrom4([4]byte{203, 0, 113, byte(i * 16)}), 28)}})
	}
	s.Groups = []model.Group{
		{ID: 100, Name: "Enterprise", Slug: "enterprise", Order: 1, Includes: model.Members{Enterprise: true}},
		{ID: 101, Name: "Internet business", Slug: "internet-business", Order: 2, Includes: model.Members{Classes: model.ClassExtranet, Providers: []uint32{1301, 1302}}},
		{ID: 102, Name: "Internet other", Slug: "internet-other", Order: 3, Rest: true, Excludes: model.Members{Groups: []uint32{100, 101}}},
		{ID: 103, Name: "Internet", Slug: "internet", Order: 4, Rest: true, Excludes: model.Members{Groups: []uint32{100}}},
	}
	for i, c := range []struct {
		name string
		slot uint8
	}{{"Voice and video", 3}, {"Microsoft 365", 1}, {"Software updates", 2}, {"Backup", 6}, {"File services", 5}, {"Web browsing", 4}, {"Databases", 0}, {"Mail", 0}} {
		s.Categories = append(s.Categories, model.Category{ID: uint16(101 + i), Name: c.name, Slug: model.Slug(c.name), Slot: c.slot})
	}
	s.Tags = []model.Tag{{ID: 101, Name: "Teams unmarked", Slug: "teams-unmarked"}}
	return s
}

// addSite adds a site with a /24 of 198.18.0.0/15, an edge router with a WAN and a hosts interface, and
// a circuit.
func addSite(s *model.Settings, id uint32, code, name string, kind model.SiteKind) {
	n := id - firstSite
	s.Sites = append(s.Sites, model.Site{ID: id, Code: code, Name: name, Region: 101 + n%4, Kind: kind})
	site24 := netip.PrefixFrom(netip.AddrFrom4([4]byte{198, 18, byte(n), 0}), 24)
	s.Ranges = append(s.Ranges, model.Range{Number: 1000 + n, Prefix: site24, Parent: model.RangeUnassigned, Since: Start, Site: id,
		Scope: model.ScopePrivate, Class: model.ClassInternal, Organization: 101 + n%3, Label: 0})
	router := 301 + n
	s.Routers = append(s.Routers, model.Router{ID: router, Name: fmt.Sprintf("%s-wan-r01", strings.ToLower(code)), Address: site24.Addr().Next(), Site: id, Position: "site-edge"})
	for i, role := range []model.Role{model.RoleWAN, model.RoleHosts} {
		s.Interfaces = append(s.Interfaces, model.Interface{ID: 501 + 2*n + uint32(i), Router: router, Name: fmt.Sprintf("Te0/0/%d", i), Speed: 10_000_000_000,
			Description: []string{"To the WAN", "Users and servers"}[i], Role: role, Indexes: []model.IndexPeriod{{Index: uint32(i + 1), From: Start}}})
	}
	s.Circuits = append(s.Circuits, model.Circuit{ID: 801 + n, Name: code + " main", Carrier: "Example Carrier", Interface: 501 + 2*n, RateIn: 1_000_000_000, RateOut: 1_000_000_000})
}
