package counting

import (
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// Otherwise is the condition of a stored record that came in by one of some interfaces, and that these rules give another role or another mark than
// it has. It says in SQL what Mark says of a record. A test compares the two.
func (c *Rules) Otherwise(list ...*model.Interface) string {
	with := func(is func(*model.Interface) bool) (out []*model.Interface) {
		for _, x := range list {
			if is(x) {
				out = append(out, x)
			}
		}
		return out
	}
	others := []string{OtherWay(At("in_if", with((*model.Interface).Leaving)...))}
	for role := model.RoleNotSet; role <= model.RoleTunnel; role++ {
		if some := with(func(x *model.Interface) bool { return x.Role == role }); len(some) > 0 {
			others = append(others, fmt.Sprintf("in_role != %d AND %s", role, At("in_if", some...)))
		}
	}
	any := with(func(x *model.Interface) bool { return Meets(x.Role) && len(x.Only) == 0 })
	lines := with(func(x *model.Interface) bool { return x.Role == model.RoleFirewall })
	enter := []string{At("in_if", any...), fmt.Sprintf("src_scope = %d AND %s", model.ScopeInternet, At("in_if", lines...))}
	for _, x := range with(func(x *model.Interface) bool { return Meets(x.Role) && len(x.Only) > 0 }) {
		enter = append(enter, fmt.Sprintf("src_site IN (%s) AND %s", numbers(x.Only), At("in_if", x)))
	}
	entries := append(with(func(x *model.Interface) bool { return Meets(x.Role) }), lines...)
	others = append(others, fmt.Sprintf("mark IN (%d, %d) AND %s AND (mark = %[1]d) != if(src_site IN (%[4]s), %[5]s, (%[6]s) AND NOT %[7]s)",
		model.Counted, model.Kept, At("in_if", entries...), numbers(c.walls()), c.fromWalls(lines), strings.Join(enter, " OR "), c.next(entries)))
	return "(" + At("in_if", list...) + " AND (" + strings.Join(others, " OR ") + "))"
}

func numbers(ids []uint32) string {
	if len(ids) == 0 {
		return "0" // no site and no router
	}
	return strings.Trim(strings.ReplaceAll(fmt.Sprint(ids), " ", ", "), "[]")
}

// walls are the sites that lie behind a firewall.
func (c *Rules) walls() (out []uint32) {
	for id, x := range c.sites {
		if x.walled() {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// fromWalls is the condition of what counts as it comes from a site behind the firewall of one of some interfaces: Enters.
func (c *Rules) fromWalls(lines []*model.Interface) string {
	by, parts := map[uint32][]*model.Interface{}, []string{"false"}
	for _, x := range lines {
		by[c.siteOf(x.Router)] = append(by[c.siteOf(x.Router)], x)
	}
	for at, some := range by {
		if c.sites[at] == nil {
			continue
		}
		for _, id := range c.sites[at].others {
			parts = append(parts, fmt.Sprintf("src_site = %d AND %s AND NOT (dst_site != %d AND %s)", id, At("in_if", some...), at, c.toGateway(id)))
		}
	}
	slices.Sort(parts)
	return "(" + strings.Join(parts, " OR ") + ")"
}

// toGateway is the condition of a record that goes to a public address of a gateway of a site.
func (c *Rules) toGateway(site uint32) string {
	return fmt.Sprintf("dst_scope = %d AND dst_site IN (%s)", model.ScopeFirewallNAT, numbers(c.sites[site].gateways))
}

// TurnedBack is the condition of a record that a gateway of its source turns back further on, so that it counts there: TurnsBack. at is SQL for the
// site of the router.
func (c *Rules) TurnedBack(at string) string {
	parts := []string{"false"}
	for _, id := range c.walls() {
		parts = append(parts, fmt.Sprintf("src_site = %d AND %s", id, c.toGateway(id)))
	}
	return fmt.Sprintf("(dst_site != %s AND (%s))", at, strings.Join(parts, " OR "))
}

// next is the condition of a record that the next router counts: nextCounts. entries are the interfaces that the records came in by.
func (c *Rules) next(entries []*model.Interface) string {
	var routers []uint32
	for _, x := range entries {
		routers = append(routers, x.Router)
	}
	slices.Sort(routers)
	var out, named []*model.Interface // where those routers have hosts or a cloud, and those that name sites
	peers := map[link][]string{}
	for _, id := range slices.Compact(routers) {
		own := c.routers[id]
		if own == nil {
			continue
		}
		for _, x := range own.entries {
			if Meets(x.Role) {
				out = append(out, x)
			}
			if Meets(x.Role) && len(x.Only) > 0 {
				named = append(named, x)
			}
		}
		for a, is := range own.peers {
			for _, kind := range []link{entryLink, otherLink} {
				if is&kind != 0 {
					peers[kind] = append(peers[kind], fmt.Sprintf("(%d, %s)", id, column(a)))
				}
			}
		}
	}
	parts := append([]string{pairs(peers[entryLink])}, c.nextElsewhere(slices.Compact(routers), named)...)
	slices.Sort(parts)
	return fmt.Sprintf("((%s) AND (NOT %s AND NOT %s OR %s))", strings.Join(parts, " OR "), linkLocal, pairs(peers[otherLink]), At("out_if", out...))
}

// nextElsewhere are the conditions of a record that goes on to an interface that names sites, at any site. named are those of these routers. A hub can
// have a hundred of them, each with some addresses, and the flow database takes no question of any length: so each one stands there once or twice.
func (c *Rules) nextElsewhere(routers []uint32, named []*model.Interface) (out []string) {
	bySites, near := map[string][]*model.Interface{}, []string{"NOT " + linkLocal}
	for _, x := range named {
		bySites[numbers(x.Only)] = append(bySites[numbers(x.Only)], x)
	}
	for sites, list := range bySites {
		near = append(near, fmt.Sprintf("src_site IN (%s) AND %s", sites, At("out_if", list...)))
	}
	slices.Sort(near)
	hops := map[entry][]string{}
	for a, list := range c.picky {
		for _, x := range list {
			hops[x] = append(hops[x], column(a))
		}
	}
	for _, role := range []model.Role{model.RoleHosts, model.RoleCloud} { // both ends of a link have one kind
		var goes, onLink []string
		for x, list := range hops {
			if x.is.Role == role {
				slices.Sort(list)
				is := fmt.Sprintf("next_hop IN (%s) AND router != %d AND src_site IN (%s)", strings.Join(list, ", "), x.router, numbers(x.is.Only))
				goes, onLink = append(goes, is), append(onLink, fmt.Sprintf("%s AND router IN (%s)", is, numbers(c.at(append(slices.Clip(x.is.Only), c.siteOf(x.router))))))
			}
		}
		if len(goes) == 0 {
			continue
		}
		var others []*model.Interface
		for _, id := range routers {
			others = append(others, c.notAs(id, role)...)
		}
		slices.Sort(goes)
		slices.Sort(onLink)
		out = append(out, fmt.Sprintf("NOT %s AND (%s OR (%s) AND (%s))", At("out_if", others...), strings.Join(onLink, " OR "), strings.Join(goes, " OR "), strings.Join(near, " OR ")))
	}
	return out
}

// notAs gives the interfaces of a router that have another role.
func (c *Rules) notAs(id uint32, role model.Role) (out []*model.Interface) {
	if r := c.routers[id]; r != nil {
		for _, index := range slices.Sorted(maps.Keys(r.interfaces)) {
			for _, p := range r.interfaces[index] {
				if p.is.Role != role && !slices.Contains(out, p.is) {
					out = append(out, p.is)
				}
			}
		}
	}
	return out
}

// linkLocal is the condition of a next hop that means something on its link only.
const linkLocal = "(next_hop BETWEEN toIPv6('fe80::') AND toIPv6('febf:ffff:ffff:ffff:ffff:ffff:ffff:ffff'))"

func pairs(list []string) string {
	if len(list) == 0 {
		return "false"
	}
	slices.Sort(list)
	return "(router, next_hop) IN (" + strings.Join(list, ", ") + ")"
}

// column writes an address as the flow database holds it: IPv4 as ::ffff:a.b.c.d.
func column(a netip.Addr) string { return "toIPv6('" + netip.AddrFrom16(a.As16()).String() + "')" }

// at gives the routers of some sites.
func (c *Rules) at(sites []uint32) (out []uint32) {
	for id, x := range c.routers {
		if slices.Contains(sites, x.site) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}
