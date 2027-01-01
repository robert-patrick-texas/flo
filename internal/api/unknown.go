package api

import (
	"cmp"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/counting"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

// maxUnknown is how many networks the list has, the largest first.
const maxUnknown = 1000

var unknownWords = map[apitypes.UnknownTrafficKind]string{
	"no-range":   "Private addresses that no range covers.",
	"wrong-site": "It entered at another site than its range says: the range is wrong, or a second router counted it again.",
	"nat-gap":    "Inside addresses that were seen outside the firewall, without translation.",
	"spoofed":    "Outside addresses that came in where hosts are: a public range that nobody entered, or a false source.",
}

// unknownTraffic finds traffic whose source does not fit the address data, by networks of 256 addresses, or a /64 of IPv6.
func (s *Server) unknownTraffic(c *call) (any, error) {
	from, to, err := s.recordPeriod(c)
	if err != nil {
		return nil, err
	}
	a := &query.Args{}
	now := s.Settings.Current()
	var routers, sites, behind []uint32
	for _, r := range now.Routers {
		routers, sites = append(routers, r.ID), append(sites, r.Site)
	}
	for _, x := range now.Sites {
		if x.Walled() && !x.Deleted {
			behind = append(behind, x.ID)
		}
	}
	at := "toUInt32(0)"
	if len(routers) > 0 {
		at = "transform(router, " + a.Numbers(routers) + ", " + a.Numbers(sites) + ", toUInt32(0))"
	}
	n := func(x uint32) string { return a.Number(int64(x)) }
	names, back := namesSites(now), counting.New(now).TurnedBack(at)
	hosts := "in_role IN (" + n(uint32(model.RoleHosts)) + ", " + n(uint32(model.RoleCloud)) + ")"
	inside := "src_scope BETWEEN " + n(uint32(model.ScopePrivate)) + " AND " + n(uint32(model.ScopeRegisteredRaw))
	kind := "multiIf(mark = " + n(uint32(model.Outside)) + " AND src_scope IN (" + n(uint32(model.ScopePrivate)) + ", " + n(uint32(model.ScopeRegistered)) + "), 'nat-gap', mark = " + n(uint32(model.Kept)) + " AND in_role = " + n(uint32(model.RoleFirewall)) + " AND " + inside + " AND NOT " + back + ", 'from-firewall', mark = " + n(uint32(model.Kept)) + " AND " + hosts + " AND src_site IN " + a.Numbers(append(behind, 0)) + ", 'around-firewall', " +
		"(mark = " + n(uint32(model.Counted)) + " OR mark = " + n(uint32(model.Kept)) + " AND " + names + ") AND " + s.Questions.KnownRange(a, "src_range") + " = " + n(model.RangeUnassigned) + ", 'no-range', mark = " + n(uint32(model.Counted)) + " AND " + hosts + " AND src_scope = " + n(uint32(model.ScopeInternet)) + ", 'spoofed', " +
		"mark = " + n(uint32(model.Counted)) + " AND " + hosts + " AND src_site >= " + n(model.FirstNumber) + " AND src_site != " + at + " AND NOT " + names + ", 'wrong-site', '')"
	rows, err := query.Rows[struct {
		Kind, Network      string
		Four, NoFault      bool
		Site, Source       uint32 // where it entered, and for what has to do with a firewall the site of its addresses
		Bytes              float64
		Hosts, Total, Fine int64
	}](c.ctx(), s.Questions, c.who.Viewer, "SELECT "+kind+" AS Kind, toBool(ip_version = 4) AS Four, toString(tupleElement(IPv6CIDRToRange(src_addr, if(ip_version = 4, 120, 64)), 1)) AS Network, "+at+` AS Site, if(Kind IN ('from-firewall', 'around-firewall'), src_site, toUInt32(0)) AS Source, toBool(`+noFault(now, a)+`) AS NoFault, sum(bytes) AS Bytes, uniqExact(src_addr) AS Hosts, count() OVER () AS Total, countIf(NoFault) OVER () AS Fine
		FROM flow WHERE time >= `+a.Moment(from)+" AND time < "+a.Moment(to)+" GROUP BY Kind, Four, Network, Site, Source HAVING Kind != '' ORDER BY NoFault, Bytes DESC, Network, Kind, Site, Source LIMIT "+n(maxUnknown), a)
	if err != nil {
		return nil, err
	}
	out := &apitypes.UnknownTrafficList{Items: []apitypes.UnknownTraffic{}}
	for _, r := range rows {
		ip, err := netip.ParseAddr(plainAddress(r.Network))
		if err != nil {
			return nil, fmt.Errorf("the flow database gave a network that is none: %w", err)
		}
		bits := 64
		if r.Four {
			bits = 24
		}
		x := apitypes.UnknownTraffic{Kind: apitypes.UnknownTrafficKind(r.Kind), NoFault: r.NoFault, Prefix: netip.PrefixFrom(ip.Unmap(), bits).String(), Bytes: r.Bytes, Hosts: r.Hosts, SiteOfRouter: s.Questions.Ref("site", cmp.Or(r.Site, model.SiteUnknown))}
		if x.Detail = unknownWords[x.Kind]; x.Detail == "" {
			x.Detail = aboutFirewall(now, x.Kind, r.Site, r.Source, r.NoFault)
		}
		out.Items, out.Total, out.NoFault = append(out.Items, x), r.Total, r.Fine
	}
	return out, nil
}

// noFault is the condition of a row about traffic that a firewall turned back after it had counted: its source has routers of its own that count it. Of a
// site behind another firewall flo cannot know that: its people can come in here too, and then nobody counts them.
func noFault(now *model.Settings, a *query.Args) string {
	counters, own := counting.Counters(now), []uint32{}
	for _, x := range now.Sites {
		if !x.Deleted && !x.Walled() && len(counters[x.ID]) > 0 {
			own = append(own, x.ID)
		}
	}
	if len(own) == 0 {
		return "0"
	}
	return "Kind = 'from-firewall' AND Source IN " + a.Numbers(own)
}

// aboutFirewall says what to do about addresses of a site that did not count: they came from the firewall at a site, or around their own one.
// The advice to name the gateway of the site stands only where nobody has, and where no router of the site counts: behind a firewall it would count nothing.
func aboutFirewall(now *model.Settings, kind apitypes.UnknownTrafficKind, at, source uint32, fine bool) string {
	named := func(id uint32) (code string, gateways []uint32) {
		i := slices.IndexFunc(now.Sites, func(x model.Site) bool { return x.ID == id && !x.Deleted })
		if i < 0 {
			return "", nil
		}
		return now.Sites[i].Code, now.Sites[i].Gateways
	}
	site, behind := named(source)
	var gateways []string
	for _, id := range behind {
		code, _ := named(id)
		gateways = append(gateways, code)
	}
	switch {
	case len(behind) == 0 && fine:
		return site + " has routers of its own. They count what the firewall turns back, so this is no fault. A DMZ or a VPN behind this firewall needs a site of its own, under Admin, Places."
	case len(behind) == 0:
		return "A DMZ or a VPN? Say at its site whose firewall it lies behind, or give its link the role Users and servers (hosts). The rest was turned back there, and has counted already."
	case kind == apitypes.UnknownTrafficKindAroundFirewall:
		return counting.OnlyFrom("It", gateways...)
	case slices.Contains(behind, at):
		return site + " lies behind this firewall, and nobody had said so when this came. To count it: flo site rebuild " + site + "."
	}
	return site + " lies behind the firewall of " + strings.Join(gateways, " or ") + ", and this came from another one. Do people come in there too? Then it counts nowhere: name that firewall at " + site + ". What was turned back there has counted already."
}

// namesSites is the condition of a record that came in where only some sites count (D-86). A source of another site is no mistake of its range there: these
// sites share the network. And an address that no range covers counts nowhere there.
func namesSites(now *model.Settings) string {
	var list []*model.Interface
	for i := range now.Interfaces {
		if x := &now.Interfaces[i]; len(x.Only) > 0 && counting.Meets(x.Role) {
			list = append(list, x)
		}
	}
	return counting.At("in_if", list...)
}

// importHealth says of each source when it was read well last.
func (s *Server) importHealth(c *call) (any, error) {
	rows, err := s.DB.Query(c.ctx(), `SELECT x.name, x.kind, x.last_good_at, x.last_run_at, coalesce(x.last_error, ''), x.every_minutes, x.created_at, x.address,
		EXISTS (SELECT FROM import i WHERE i.source_id = x.id AND i.state = 'planned') FROM source x WHERE x.deleted_at IS NULL AND x.disabled_at IS NULL AND x.kind <> 'csv' ORDER BY x.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &listOf[apitypes.ImportHealth]{Items: []apitypes.ImportHealth{}}
	for rows.Next() {
		var x apitypes.ImportHealth
		var good, ran *time.Time
		var fault, address string
		var every int
		var made time.Time
		var waits bool
		if err := rows.Scan(&x.Name, &x.Kind, &good, &ran, &fault, &every, &made, &address, &waits); err != nil {
			return nil, err
		}
		if good != nil {
			x.LastGoodAt = new(good.UTC())
		}
		turn := time.Duration(every) * time.Minute
		since := made
		if good != nil {
			since = *good
		}
		x.State, x.Detail = "good", "It runs every "+format.Length(turn)+"."
		if turn == time.Minute || turn == time.Hour {
			x.Detail = "It runs every " + format.Length(turn)[2:] + "."
		}
		switch {
		case waits:
			x.State, x.Detail = "waiting", "A person must approve what it would change."
		case fault != "":
			x.State, x.Detail = "failed", "Its last run failed. An admin sees why in the list of sources." // the words of the source can hold its address
		case address == "" && x.Kind != "provider":
			x.Detail = "It is read only from files."
		case s.Now().Sub(since) > 2*turn:
			x.State, x.Detail = "late", "It should run every "+format.Length(turn)+", and did not. Look at systemctl status flo-worker."
		}
		out.Items = append(out.Items, x)
	}
	out.Total = int64(len(out.Items))
	return out, rows.Err()
}
