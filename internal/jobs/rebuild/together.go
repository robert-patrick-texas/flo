package rebuild

import (
	"context"
	"fmt"

	"github.com/ClickHouse/ch-go"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// Several records can be of one packet, and one of them counts. So a rebuild that gives one of them the mark of now gives it to the others too.

// behind adds what sites behind a firewall sent, and those that were behind one when their records came. The marks of such a packet hang
// together: a router in the DMZ and the one at the firewall both report it. With the marks of one of them by the settings of now, and those of
// the other by older ones, it would count twice or not at all.
func (w *work) behind(ctx context.Context) error {
	if !w.coverage {
		return nil
	}
	sites, err := numbersOf(ctx, w.flows, fmt.Sprintf("SELECT DISTINCT src_site AS n FROM flow WHERE time >= %d AND time < %d AND in_role = %d AND mark = %d AND src_site >= %d",
		w.from.Unix(), w.to.Unix(), model.RoleFirewall, model.Counted, model.FirstNumber))
	if err != nil {
		return err
	}
	for _, x := range w.settings.Sites {
		if x.Behind != 0 {
			sites = append(sites, x.ID)
		}
	}
	if len(sites) > 0 {
		w.where += " OR src_site IN (" + listed(sites) + ")"
	}
	return nil
}

// ends adds the routers with a record whose mark goes by another way of measuring than that of now (D-66). A router can make two records of a
// packet, of its arrival and as it leaves, and the settings say which one counts. With one of them by the settings of now and the other by older
// ones, the packet would count twice or not at all: they need not have the same addresses, because the router can translate in between. The peer
// router rule ties the routers of a site together, so all of them come along, as after a new role.
func (w *work) ends(ctx context.Context) error {
	if !w.coverage {
		return nil
	}
	ports, site := "(0, 0)", map[uint32]uint32{} // no record comes from router 0: an empty list is no SQL
	for i := range w.settings.Interfaces {
		if x := &w.settings.Interfaces[i]; x.Leaving() {
			for _, p := range x.Indexes {
				ports += fmt.Sprintf(", (%d, %d)", x.Router, p.Index)
			}
		}
	}
	for _, x := range w.settings.Routers {
		site[x.ID] = x.Site
	}
	stale, err := numbersOf(ctx, w.flows, fmt.Sprintf("SELECT DISTINCT router AS n FROM flow WHERE time >= %d AND time < %d AND ((leaving = 1) != (mark = %d)) != ((router, in_if) IN (%s)) AND NOT (leaving = 1 AND dst_scope = %d) AND NOT %s",
		w.from.Unix(), w.to.Unix(), model.Extra, ports, model.ScopeNone, model.ImpossibleSQL), append([]ch.Setting{ch.SettingInt("max_query_size", 64<<20), ch.SettingInt("max_ast_elements", 1<<20)}, quiet...)...)
	if err != nil || len(stale) == 0 {
		return err
	}
	sites := map[uint32]bool{}
	for _, id := range stale {
		sites[site[id]] = true
	}
	for _, x := range w.settings.Routers {
		if sites[x.Site] {
			stale = append(stale, x.ID)
		}
	}
	w.where += " OR router IN (" + listed(stale) + ")"
	return nil
}
