package api

import (
	"cmp"
	"net/netip"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

// peers knows the addresses of the interfaces that face hosts, so that traffic which one router of a site gives to another one is
// not taken as gone.
type peers struct {
	site map[uint32]uint32       // of each router
	at   map[netip.Addr][]uint32 // the routers with this address
}

func peersOf(now *model.Settings) peers {
	p := peers{map[uint32]uint32{}, map[netip.Addr][]uint32{}}
	for _, r := range now.Routers {
		p.site[r.ID] = r.Site
	}
	for _, x := range now.Interfaces {
		if x.Role == model.RoleHosts || x.Role == model.RoleCloud {
			for _, ip := range x.Addresses {
				p.at[ip.Unmap()] = append(p.at[ip.Unmap()], x.Router)
			}
		}
	}
	return p
}

// texts gives the addresses in the form of the flow database.
func (p peers) texts() (list []string) {
	for ip := range p.at {
		list = append(list, netip.AddrFrom16(ip.As16()).String())
	}
	slices.Sort(list)
	return list
}

// beside says that a next hop is another router of the same site.
func (p peers) beside(router uint32, hop string) bool {
	ip, _ := netip.ParseAddr(hop) // "" is none
	return slices.ContainsFunc(p.at[ip], func(x uint32) bool { return x != router && p.site[x] == p.site[router] })
}

// balance compares what entered the network with what left it again by an interface where hosts, a cloud or the firewall are.
func (s *Server) balance(c *call) (any, error) {
	from, to, err := s.period(c)
	if err != nil {
		return nil, err
	}
	whole, err := s.Questions.Query(c.ctx(), c.who.Viewer, model.Query{View: apitypes.QueryViewCounted, Kind: apitypes.QueryKindTotal, Time: model.TimeRange{From: from, To: to}})
	if err != nil {
		return nil, err
	}
	p := peersOf(s.Settings.Current())
	a := &query.Args{}
	hop := "'' AS Hop"
	if list := p.texts(); len(list) > 0 {
		hop = "if(toString(next_hop) IN " + a.Texts(list) + ", toString(next_hop), '') AS Hop"
	}
	rows, err := rowsOf[struct {
		Router, Out   uint32
		Hour          int64
		Hop           string
		NAT           bool
		Entered, Left float64
	}](c.ctx(), s, c.who.Viewer, "SELECT router AS Router, out_if AS Out, intDiv(toUnixTimestamp(time), 3600) * 3600 AS Hour, "+hop+", toBool(dst_scope = "+a.Number(int64(model.ScopeFirewallNAT))+`) AS NAT, sumIf(bytes, mark = 1) AS Entered, sum(bytes) AS Left
		FROM flow WHERE time >= `+a.Moment(from)+" AND time < "+a.Moment(to)+" AND mark IN (1, 2) GROUP BY Router, Out, Hour, Hop, NAT", a)
	if err != nil {
		return nil, err
	}
	lines := map[uint32]*apitypes.BalanceRow{}
	out := &apitypes.Balance{Routers: []apitypes.BalanceRow{}, Info: whole.Info}
	for _, r := range rows {
		line := lines[r.Router]
		if line == nil {
			line = &apitypes.BalanceRow{Router: s.Questions.Ref("router", r.Router)}
			lines[r.Router] = line
		}
		line.Entered += r.Entered
		x := s.Questions.InterfaceAt(r.Router, r.Out, r.Hour*1000)
		if x == nil || !x.Role.Entry() || r.NAT {
			continue
		}
		if p.beside(r.Router, plainAddress(r.Hop)) {
			continue // the other router of the site passes it on
		}
		line.Left += r.Left
	}
	for _, line := range lines {
		out.Entered, out.Left = out.Entered+line.Entered, out.Left+line.Left
		out.Routers = append(out.Routers, *line)
	}
	if out.Entered > 0 {
		out.Gap = (out.Entered - out.Left) / out.Entered
	}
	gap := func(r apitypes.BalanceRow) float64 { return max(r.Entered-r.Left, r.Left-r.Entered) }
	slices.SortFunc(out.Routers, func(a, b apitypes.BalanceRow) int {
		return cmp.Or(cmp.Compare(gap(b), gap(a)), cmp.Compare(a.Router.Name, b.Router.Name))
	})
	out.Routers = out.Routers[:min(len(out.Routers), 100)]
	return out, nil
}
