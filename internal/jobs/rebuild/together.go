package rebuild

import (
	"context"
	"fmt"

	"github.com/ClickHouse/ch-go"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/counting"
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
	sites, err := chdb.Numbers(ctx, w.flows, fmt.Sprintf("SELECT DISTINCT src_site AS n FROM flow WHERE time >= %d AND time < %d AND in_role = %d AND mark = %d AND src_site >= %d",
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
	site := map[uint32]uint32{}
	for _, x := range w.settings.Routers {
		site[x.ID] = x.Site
	}
	stale, err := chdb.Numbers(ctx, w.flows, fmt.Sprintf("SELECT DISTINCT router AS n FROM flow WHERE time >= %d AND time < %d AND %s", w.from.Unix(), w.to.Unix(), counting.OtherWay(counting.At("in_if", w.leaving()...))), long...)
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

// leaving gives the interfaces whose arriving traffic is measured where it leaves.
func (w *work) leaving() (list []*model.Interface) {
	for i := range w.settings.Interfaces {
		if x := &w.settings.Interfaces[i]; x.Leaving() {
			list = append(list, x)
		}
	}
	return list
}

// long are the settings of a question that names thousands of interfaces.
var long = append([]ch.Setting{ch.SettingInt("max_query_size", 64<<20), ch.SettingInt("max_ast_elements", 1<<20), ch.SettingInt("max_expanded_ast_elements", 1<<21)}, quiet...)
