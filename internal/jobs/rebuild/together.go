package rebuild

import (
	"context"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/counting"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Several records can be of one packet, and one of them counts. So a rebuild that gives one of them the mark of now gives it to the others too.

// together adds the others to the records that may change. It asks the records, so it comes when all that have the marks of before are stored.
func (w *work) together(ctx context.Context) error {
	if !w.coverage {
		return nil // the marks stay
	}
	if err := w.behind(ctx); err != nil {
		return err
	}
	if err := w.ends(ctx); err != nil {
		return err
	}
	return w.onward(ctx)
}

// behind adds what sites behind a firewall sent, and those that were behind one when their records came. The marks of such a packet hang
// together: a router in the DMZ and the one at the firewall both report it. With the marks of one of them by the settings of now, and those of
// the other by older ones, it would count twice or not at all.
func (w *work) behind(ctx context.Context) error {
	sites, err := chdb.Numbers(ctx, w.flows, fmt.Sprintf("SELECT DISTINCT src_site AS n FROM flow WHERE time >= %d AND time < %d AND in_role = %d AND mark = %d AND src_site >= %d",
		w.from.Unix(), w.to.Unix(), model.RoleFirewall, model.Counted, model.FirstNumber))
	if err != nil {
		return err
	}
	for _, x := range w.settings.Sites {
		if x.Walled() {
			sites = append(sites, x.ID)
		}
	}
	w.sources = sites
	if len(sites) > 0 {
		w.where += " OR src_site IN (" + listed(sites) + ")"
	}
	return nil
}

// ends adds the routers with a record whose mark goes by another way of measuring than that of now (D-66). A router can make two records of a
// packet, of its arrival and as it leaves, and the settings say which one counts. With one of them by the settings of now and the other by older
// ones, the packet would count twice or not at all: they need not have the same addresses, because the router can translate in between.
func (w *work) ends(ctx context.Context) error {
	stale, err := chdb.Numbers(ctx, w.flows, fmt.Sprintf("SELECT DISTINCT router AS n FROM flow WHERE time >= %d AND time < %d AND %s", w.from.Unix(), w.to.Unix(), counting.OtherWay(counting.At("in_if", w.leaving()...))), long...)
	w.routers = append(w.routers, w.reached(stale, nil)...)
	return err
}

// reached gives some routers, all others of their sites, and those that are tied to one of these, and so on. The peer router rule ties the routers of a site
// together.
func (w *work) reached(todo []uint32, tied map[uint32][]uint32) []uint32 {
	site, at, in := w.sites(), map[uint32][]uint32{}, map[uint32]bool{}
	for id, x := range site {
		at[x] = append(at[x], id)
	}
	for len(todo) > 0 {
		id := todo[0]
		if todo = todo[1:]; !in[id] {
			in[id], todo = true, append(append(todo, tied[id]...), at[site[id]]...)
			delete(at, site[id])
		}
	}
	return slices.Sorted(maps.Keys(in))
}

// sites gives the site of each router.
func (w *work) sites() map[uint32]uint32 {
	out := map[uint32]uint32{}
	for _, x := range w.settings.Routers {
		out[x.ID] = x.Site
	}
	return out
}

// hop is an address to which a router of a site can hand on a packet. Site 0: a router of any site.
type hop struct {
	site uint32
	next netip.Addr
}

// ways are the routers by the addresses to which a packet can go on.
type ways struct {
	site   map[uint32]uint32
	at     map[netip.Addr][]uint32
	counts map[hop][]uint32 // those that count what arrives there
	picky  []string         // the addresses of the interfaces that name sites, in SQL
	naming []uint32         // the routers that have such an interface, and those that had one
}

func (w *work) ways() *ways {
	out := &ways{site: w.sites(), at: map[netip.Addr][]uint32{}, counts: map[hop][]uint32{}}
	retired := map[uint32]bool{} // it forwards nothing, so it counts nothing
	for _, x := range w.settings.Routers {
		retired[x.ID] = x.Retired
	}
	for _, x := range w.settings.Interfaces {
		names, site := counting.Meets(x.Role) && len(x.Only) > 0, out.site[x.Router]
		if names {
			out.naming, site = append(out.naming, x.Router), 0
		}
		for _, a := range x.Addresses {
			a = model.PlainAddress(a)
			if counting.Meets(x.Role) && !retired[x.Router] {
				out.counts[hop{site, a}] = append(out.counts[hop{site, a}], x.Router)
			}
			if names {
				out.picky = append(out.picky, "toIPv6('"+netip.AddrFrom16(a.As16()).String()+"')")
			} else if a.IsLinkLocalUnicast() {
				continue // it can be on any link, and what hangs together at one site is here already
			}
			out.at[a] = append(out.at[a], x.Router)
		}
	}
	return out
}

// passes says that by the settings of now another router counts what one hands on to an address.
func (x *ways) passes(id uint32, next netip.Addr) bool {
	other := func(r uint32) bool { return r != id }
	return slices.ContainsFunc(x.counts[hop{x.site[id], next}], other) || slices.ContainsFunc(x.counts[hop{0, next}], other)
}

// onward writes down the routers whose records change, and adds those that hang together with them by the rule of the next router at another site
// (D-86): where a packet goes on to an interface that counts it, only the last router does. With the mark of one of them by the settings of now, and
// that of the other by older ones, the packet would count twice or not at all. The interface can have lost its role or its sites since. So the
// records say it: what came in where hosts or a cloud are, and did not count.
//
// Between two data centers a packet can go over the WAN, and then no next hop says that both saw it. So where an interface names sites, each router
// that has one comes along, and each that had one: some of its records did not count, and by the settings of now no next router says why. So does each
// where an interface got the role hosts or cloud, or lost it, and nobody counted its stored flows again.
func (w *work) onward(ctx context.Context) error {
	if len(w.routers) == 0 {
		return nil
	}
	x := w.ways()
	met, went := fmt.Sprintf("in_role IN (%d, %d)", model.RoleHosts, model.RoleCloud), fmt.Sprintf("mark = %d", model.Kept)
	if len(x.picky) > 0 {
		went = "(" + went + " OR next_hop IN (" + strings.Join(x.picky, ", ") + "))"
	}
	asked, named := met+" AND "+went, len(x.naming) > 0
	if named { // the role was another one then
		now := func(meets bool) string {
			return counting.At("in_if", w.with(func(x *model.Interface) bool { return counting.Meets(x.Role) == meets })...)
		}
		asked += fmt.Sprintf(" OR mark != %d AND if(%s, %s, %s)", model.Extra, met, now(false), now(true))
	}
	along := listed(append([]uint32{0}, w.sources...)) // all that these sent comes along already, and no router counts it for another one
	var from proto.ColUInt32
	var to proto.ColIPv6
	tied := map[uint32][]uint32{}
	if err := w.flows.Do(ctx, ch.Query{Body: fmt.Sprintf("SELECT DISTINCT router, next_hop FROM flow WHERE time >= %d AND time < %d AND (%s) AND src_site NOT IN (%s)",
		w.from.Unix(), w.to.Unix(), asked, along), Settings: long, Result: proto.Results{{Name: "router", Data: &from}, {Name: "next_hop", Data: &to}},
		OnResult: func(context.Context, proto.Block) error {
			for i := range from.Rows() {
				id, next := from[i], netip.AddrFrom16(to[i]).Unmap()
				others := x.at[next]
				if slices.ContainsFunc(others, func(r uint32) bool { return r != id && x.site[r] == x.site[id] }) {
					others = x.counts[hop{0, next}] // a LAN of another site can have the same addresses. The routers of one site come along together anyway
				}
				for _, other := range others {
					tied[id], tied[other] = append(tied[id], other), append(tied[other], id)
				}
				if named && !x.passes(id, next) {
					x.naming = append(x.naming, id)
				}
			}
			return nil
		}}); err != nil {
		return err
	}
	w.routers = w.reached(append(w.routers, x.naming...), tied)
	w.where += " OR router IN (" + listed(w.routers) + ")"
	return nil
}

// leaving gives the interfaces whose arriving traffic is measured where it leaves.
func (w *work) leaving() []*model.Interface { return w.with((*model.Interface).Leaving) }

// with gives the interfaces of which something holds.
func (w *work) with(is func(*model.Interface) bool) (list []*model.Interface) {
	for i := range w.settings.Interfaces {
		if x := &w.settings.Interfaces[i]; is(x) {
			list = append(list, x)
		}
	}
	return list
}

// long are the settings of a question that names thousands of interfaces.
var long = append([]ch.Setting{ch.SettingInt("max_query_size", 64<<20), ch.SettingInt("max_ast_elements", 1<<20), ch.SettingInt("max_expanded_ast_elements", 1<<21)}, quiet...)
