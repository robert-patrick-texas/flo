package flogen

import (
	"fmt"
	"net/netip"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// definitions are the settings that do not depend on the size of the network. The groups and the categories are those
// that flo ships (contract/postgres/0004_shipped.sql), so the truth holds after an import of the CSV files too.
func definitions(extras bool) *model.Settings {
	s := &model.Settings{Format: model.SettingsFormat, Version: 1, PublishedAt: published, ASFile: "as-data.csv"}
	for i, name := range []string{"West", "Central", "East", "South"} {
		s.Regions = append(s.Regions, model.Region{ID: uint32(101 + i), Name: name})
	}
	s.Organizations = []model.Organization{
		{ID: orgOps, Code: "ops", Name: "Operations"},
		{ID: orgField, Code: "ops-field", Name: "Field operations", Parent: orgOps},
		{ID: orgPartner, Code: "partner-a", Name: "Example partner"},
		{ID: orgSupplier, Code: "partner-b", Name: "Example supplier"},
	}
	for i, name := range []string{"Voice", "Contractors", "Cloud servers"} {
		s.Labels = append(s.Labels, model.Label{ID: uint32(101 + i), Name: name, Slug: model.Slug(name)})
	}
	s.Groups = []model.Group{
		{ID: 100, Name: "Enterprise", Slug: "enterprise", Order: 1, Includes: model.Members{Enterprise: true}},
		{ID: 101, Name: "Internet business", Slug: "internet-business", Order: 2, Includes: model.Members{Classes: model.ClassExtranet}},
		{ID: 102, Name: "Internet other", Slug: "internet-other", Order: 3, Rest: true, Excludes: model.Members{Groups: []uint32{100, 101}}},
		{ID: 103, Name: "Internet", Slug: "internet", Order: 4, Rest: true, Excludes: model.Members{Groups: []uint32{100}}},
	}
	s.Categories = categories(extras)
	if extras {
		s.Groups = append(s.Groups, model.Group{ID: 104, Name: "Contractors and cloud", Slug: "contractors-and-cloud", Order: 5, Includes: model.Members{Labels: []uint32{102, 103}}})
	}
	return s
}

func organizationCodes(all []model.Organization) map[uint32][]string {
	byID := map[uint32]model.Organization{}
	for _, o := range all {
		byID[o.ID] = o
	}
	codes := map[uint32][]string{0: {""}}
	for _, o := range all {
		for id := o.ID; id != 0; id = byID[id].Parent {
			codes[o.ID] = append(codes[o.ID], byID[id].Code)
		}
	}
	return codes
}

// microsoft is the number of the first provider list.
const microsoft = 9001

func categories(extras bool) []model.Category {
	ports := func(p ...uint16) (r []model.PortRange) {
		for i := 0; i < len(p); i += 2 {
			r = append(r, model.PortRange{From: p[i], To: p[i+1]})
		}
		return r
	}
	tcp, both := []uint8{6}, []uint8{6, 17}
	list := []struct {
		name  string
		slot  uint8
		rules []model.Rule
	}{
		{"Voice and video", 3, []model.Rule{{DSCP: []uint8{46, 34, 24}}}},
		{"Microsoft 365", 1, nil},
		{"Software updates", 2, nil},
		{"Backup", 6, []model.Rule{{Protocols: tcp, Ports: ports(1556, 1556, 9392, 9392, 10000, 10099, 13724, 13724, 13782, 13782)}}},
		{"File services", 5, []model.Rule{{Protocols: both, Ports: ports(445, 445, 139, 139, 2049, 2049, 111, 111)}}},
		{"Web browsing", 4, []model.Rule{{Protocols: both, Ports: ports(80, 80, 443, 443, 8080, 8080, 8443, 8443)}}},
		{"Databases", 0, []model.Rule{{Protocols: tcp, Ports: ports(1433, 1433, 1521, 1521, 3306, 3306, 5432, 5432, 27017, 27017)}}},
		{"Remote access", 0, []model.Rule{{Protocols: both, Ports: ports(22, 22, 23, 23, 3389, 3389, 5900, 5903)}}},
		{"Directory and names", 0, []model.Rule{{Protocols: both, Ports: ports(53, 53, 88, 88, 123, 123, 135, 135, 137, 138, 389, 389, 464, 464, 636, 636, 3268, 3269)}}},
		{"Mail", 0, []model.Rule{{Protocols: tcp, Ports: ports(25, 25, 110, 110, 143, 143, 465, 465, 587, 587, 993, 993, 995, 995)}}},
		{"Network control", 0, []model.Rule{{Protocols: []uint8{17}, Ports: ports(161, 162, 514, 514, 1812, 1813)}, {Protocols: []uint8{1, 2, 58, 88, 89, 103, 112}}, {Protocols: tcp, Ports: ports(49, 49, 179, 179)}}},
	}
	if extras {
		list[1].rules = []model.Rule{{Protocols: both, Ports: ports(443, 443), Providers: []uint32{microsoft}}}
	}
	var out []model.Category
	rule := uint32(100)
	for i, c := range list {
		for j := range c.rules {
			rule++
			c.rules[j].Number = rule
		}
		out = append(out, model.Category{ID: uint16(101 + i), Name: c.name, Slug: model.Slug(c.name), Slot: c.slot, Rules: c.rules})
	}
	return out
}

// addOutside makes the rest of the world: 32 networks of 16 addresses in IPv4, and as many in IPv6, each with an AS.
func (n *Network) addOutside(extras bool) {
	internet := model.Facts{Range: model.RangeInternet, Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassInternet}
	names := []string{"Microsoft 365", "AWS", "Google", "Cloudflare"}
	for i := range 32 {
		block := v4(198, 51, 100, 16*i)
		if i >= 16 {
			block = v4(203, 0, 113, 16*(i-16))
		}
		four, six := netip.PrefixFrom(block, 28), netip.PrefixFrom(v6(0x2001, 0xdb8, 0xf000+uint16(i)), 48)
		facts := internet
		facts.AS = 64496 + uint32(i%16) + uint32(i/16)*(65536-64496)
		if extras && i >= 16 && i < 16+len(names) {
			facts.Range = microsoft + uint32(i-16)
			name := names[i-16]
			n.Settings.Providers = append(n.Settings.Providers, model.Provider{Number: facts.Range, Name: name, Slug: model.Slug(name), Order: i - 15, Prefixes: []netip.Prefix{four, six}})
		}
		for f, p := range []netip.Prefix{four, six} {
			z := &Zone{Facts: facts, name: fmt.Sprintf("AS%d", facts.AS), prefix: p, hosts: 14 + 200*f}
			switch {
			case i == 15:
				z.Class, z.Range = model.ClassThreat, 0
				z = n.zone(nil, *z, p)
				n.threat[f] = z
			case i == 14:
				z.Class, z.Range = model.ClassWatched, 0
				z = n.zone(nil, *z, p)
				n.watched[f] = z
			case i >= 16 && i < 16+len(names):
				n.providers = append(n.providers, z)
			default:
				n.outside = append(n.outside, z)
			}
		}
	}
	partner := Zone{Facts: internet, name: "partner", org: orgSupplier, function: "behind a VPN to the firewall", hosts: 30}
	partner.Class = model.ClassExtranet
	links := Zone{Facts: model.Facts{Site: model.SiteUnknown, Scope: model.ScopePrivate}, name: "links", function: "links between routers"}
	links6 := links
	links6.Scope = model.ScopeRegistered
	n.partner = [2]*Zone{n.zone(nil, partner, netip.PrefixFrom(v4(198, 19, 100, 0), 24)), n.zone(nil, partner, netip.PrefixFrom(v6(0x2001, 0xdb8, 0xe000), 48))}
	n.links = [2]*Zone{n.zone(nil, links, netip.PrefixFrom(v4(198, 19, 128, 0), 17)), n.zone(nil, links6, netip.PrefixFrom(v6(0x2001, 0xdb8, 0xc000), 48))}
	unknown := Zone{Facts: model.Facts{Range: model.RangeUnassigned, Site: model.SiteUnknown, Scope: model.ScopePrivate, Class: model.ClassInternal}, name: "unknown", hosts: 5}
	if len(n.Fields) > 0 { // these people sit in the first site
		unknown.at = n.Fields[0]
	}
	group := Zone{Facts: model.Facts{Range: model.RangeNone, Site: model.SiteNone, Scope: model.ScopeNone, Class: model.ClassInternal}, name: "multicast", hosts: 5}
	for f, p := range []netip.Prefix{netip.PrefixFrom(v4(172, 31, 255, 0), 24), netip.PrefixFrom(v6(0xfd00, 0xdb8), 64)} {
		z := unknown
		z.prefix = p
		n.unknown[f] = &z
	}
	for f, p := range []netip.Prefix{netip.PrefixFrom(v4(233, 252, 0, 0), 24), netip.PrefixFrom(v6(0xff0e, 0, 0, 0, 0, 0xdb8), 96)} {
		z := group
		z.prefix = p
		n.multicast[f] = &z
	}
}
