package settings

import (
	"context"
	"encoding/json"
	"fmt"
)

// warnNewer names what the way back takes away.
func (tx *Tx) warnNewer(names []string, word string) {
	if len(names) > 0 {
		tx.Warn("%s newer than this version: %s.", many(len(names), word+" goes, because it is", word+"s go, because they are"), refsOf(names))
	}
}

// warnGone names all that came later than the version, what matters most first. noteWatched does it for the watch list.
func (tx *Tx) warnGone(ctx context.Context, old map[string]json.RawMessage) error {
	// A sender that somebody hid is a row of the table router, without a name.
	for _, x := range []struct{ table, name, word string }{{"router", "name", "router"}, {"router", "address", "hidden sender"}, {"site", "code", "site"}, {"circuit", "name", "circuit"}, {"organization", "code", "organization"}, {"label", "name", "label"},
		{"tag", "name", "tag"}, {"category", "name", "application"}, {"traffic_group", "name", "group"}, {"region", "name", "region"}} {
		where := ""
		if x.table == "router" {
			where = fmt.Sprintf(" AND (name IS NULL) = %t", x.name != "name")
		}
		names, err := list[string](ctx, tx, "SELECT to_jsonb("+x.name+") FROM "+x.table+" t WHERE deleted_at IS NULL"+where+" AND NOT EXISTS (SELECT FROM jsonb_populate_recordset(NULL::"+x.table+", $1) o WHERE o.id = t.id)", old[x.table])
		if err != nil {
			return err
		}
		if tx.warnNewer(names, x.word); x.word == "router" && len(names) > 0 {
			tx.Warn("flo then takes no flows from %s any more.", many(len(names), "router", "routers"))
		}
	}
	return nil
}

// warnGateways names the sites that lie behind another firewall, or behind none, after the way back: what they send counts by that.
func (tx *Tx) warnGateways(ctx context.Context, old json.RawMessage) error {
	for _, x := range []struct{ was, one, more, then string }{
		{"IS NULL", "site lies behind no firewall any more", "sites lie behind no firewall any more", " New flows that come from there through a firewall are in no total until someone says again where it lies."},
		{"IS NOT NULL", "site lies behind its older firewall again", "sites lie behind their older firewalls again", ""},
	} {
		codes, err := list[string](ctx, tx, `SELECT to_jsonb(s.code) FROM site s JOIN jsonb_populate_recordset(NULL::site, $1) o ON o.id = s.id AND o.behind_id IS DISTINCT FROM s.behind_id AND o.behind_id `+x.was+
			" WHERE s.deleted_at IS NULL", old)
		if err != nil {
			return err
		}
		if len(codes) > 0 {
			tx.Warn("%s: %s.%s", many(len(codes), x.one, x.more), refsOf(codes), x.then)
		}
	}
	return nil
}

// warnRoles names the interfaces that get another role, or that are measured in another way: without the right one, their traffic is in no total.
func (tx *Tx) warnRoles(ctx context.Context, old json.RawMessage) error {
	for _, x := range []struct{ was, one, more, then string }{
		{"o.role <> i.role AND o.role = 'not-set'", "interface loses its role", "interfaces lose their roles", " New flows that come in there are in no total until someone sets a role again."},
		{"o.role <> i.role AND o.role <> 'not-set'", "interface gets its older role back", "interfaces get their older roles back", ""},
		{"coalesce(o.measured, 'arriving') <> i.measured", "interface is measured in its older way again", "interfaces are measured in their older ways again", " Where the router does not measure so, what comes in there is in no total."},
	} {
		names, err := list[string](ctx, tx, `SELECT to_jsonb(r.name || ' ' || i.name) FROM interface i JOIN router r ON r.id = i.router_id AND r.deleted_at IS NULL
			JOIN jsonb_populate_recordset(NULL::interface, $1) o ON o.id = i.id AND `+x.was+" WHERE i.deleted_at IS NULL", old)
		if err != nil {
			return err
		}
		if len(names) > 0 {
			tx.Warn("%s: %s.%s", many(len(names), x.one, x.more), refsOf(names), x.then)
		}
	}
	return nil
}
