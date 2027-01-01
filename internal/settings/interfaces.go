package settings

import (
	"cmp"
	"context"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/counting"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func (s *Store) interfaces() *Set[apitypes.InterfaceInput, apitypes.Interface] {
	return &Set[apitypes.InterfaceInput, apitypes.Interface]{s: s, kind: "interface", op: "Interface", table: "interface", publishes: true,
		fields: storedFields + `, x.name, x.description, x.speed, x.role, x.measured, x.class, to_jsonb(x.addresses) AS addresses, to_jsonb(x.only_sites) AS only_sites, x.source,
			(SELECT jsonb_agg(` + ref("site", "g.id", "g.code", "g.name") + ` ORDER BY u.n) FROM unnest(x.only_sites) WITH ORDINALITY u (id, n) JOIN site g ON g.id = u.id) AS only,
			(SELECT p.index FROM interface_index p WHERE p.interface_id = x.id AND upper_inf(p.valid) ORDER BY lower(p.valid) DESC LIMIT 1) AS index,
			coalesce((SELECT jsonb_agg(jsonb_strip_nulls(jsonb_build_object('index', p.index, 'from', lower(p.valid), 'to', upper(p.valid))) ORDER BY lower(p.valid) DESC) FROM interface_index p WHERE p.interface_id = x.id), '[]') AS indexes,
			(SELECT ` + ref("circuit", "c.id", "c.name", "NULL") + ` FROM circuit c WHERE c.interface_id = x.id AND c.deleted_at IS NULL ORDER BY c.backup, c.id LIMIT 1) AS circuit,
			` + ref("router", "o.id", "o.name", "NULL") + " AS router, " + refSite + " AS site",
		from:  "JOIN router o ON o.id = x.router_id LEFT JOIN site s ON s.id = o.site_id",
		order: "concat_ws(' ', o.name, x.name)", find: "concat_ws(' ', x.name, x.description, o.name, s.code)",
		sorts: map[string]string{"name": natural("concat_ws(' ', o.name, x.name)"),
			"role": inTurn("x.role", "router", "cloud", "tunnel", "firewall", "outside", "not-set", "unused", "hosts", "wan")}, // as the page words them, from Another router to WAN
		filters: map[string]string{"router": "x.router_id = @router", "site": "o.site_id = @site", "role": "x.role = @role"},
		uses:    used("circuit", "circuit", "name", "o.interface_id = {id}"),
		check:   checkInterface,
		columns: func(in *apitypes.InterfaceInput) map[string]any {
			return map[string]any{"role": string(in.Role), "measured": string(in.Measured), "class": in.Class, "description": in.Description, "addresses": addresses(in.Addresses), "only_sites": in.OnlySites}
		},
		fix: func(_ model.Viewer, out *apitypes.Interface) {
			if out.Role == "not-set" {
				role, why := suggestRole(out.Name, out.Description)
				out.SuggestedRole, out.SuggestedWhy = apitypes.InterfaceRole(role), why
			}
		}}
}

func addresses(list []string) []netip.Addr {
	out := make([]netip.Addr, 0, len(list))
	for _, a := range list {
		out = append(out, netip.MustParseAddr(a)) // checked before
	}
	return out
}

// checkInterface fills what was not said from what is there. The word none takes the class away, and an empty list the addresses.
func checkInterface(ctx context.Context, tx *Tx, old *apitypes.Interface, in *apitypes.InterfaceInput) error {
	var m mistakes
	var role model.Role
	if in.Role == "" {
		in.Role = old.Role
	} else if role.UnmarshalText([]byte(in.Role)) != nil {
		m.add("role", "is not one that flo knows")
	}
	if in.Measured == "" {
		in.Measured = old.Measured
	} else if !in.Measured.Valid() {
		m.add("measured", "is arriving or leaving")
	}
	switch in.Class {
	case "":
		in.Class = old.Class
	case "extranet":
	case "none":
		in.Class = ""
	default:
		m.add("class", "is extranet, or none to take it away")
	}
	if in.Addresses == nil {
		in.Addresses = old.Addresses
	}
	for i := range in.Addresses {
		m.address(fmt.Sprintf("addresses.%d", i), &in.Addresses[i])
	}
	if err := m.checkOnly(ctx, tx, old, in); err != nil {
		return err
	}
	if in.Description == "" {
		in.Description = old.Description
	} else if m.text("description", &in.Description, 0); in.Description != old.Description && tx.Source == "" {
		var from string
		if err := tx.QueryRow(ctx, "SELECT interfaces_from FROM router WHERE id = $1", refID(old.Router)).Scan(&from); err != nil {
			return err
		}
		if from != "csv" {
			m.add("description", "comes from the router (%s), so it is changed there", from)
		}
	}
	if role != 0 && in.Role != old.Role {
		if err := tx.warnRole(ctx, old, role); err != nil {
			return err
		}
	}
	if in.Measured == model.MeasuredLeaving && old.Measured != in.Measured {
		tx.warnLeaving(old, cmp.Or(in.Role, old.Role))
	}
	return m.problem()
}

// warnLeaving says what the router must do now, or nothing that comes in there counts.
func (tx *Tx) warnLeaving(old *apitypes.Interface, role apitypes.InterfaceRole) {
	tx.Warn("What arrives on %s of %s counts only where the router measures it as it leaves. So every LAN needs a monitor with output, and its records need the input interface and the direction.", old.Name, old.Router.Name)
	if role == "hosts" || role == "cloud" {
		tx.Warn("%s of %s has the role %s. Measure such an interface as traffic arrives. People there also use the lines and tunnels of the router, and those have no monitor with output.", old.Name, old.Router.Name, role)
	}
}

// warnRole says where a role makes totals wrong: two mistakes count traffic twice. At a site behind a firewall the role does less than people think.
func (tx *Tx) warnRole(ctx context.Context, old *apitypes.Interface, role model.Role) error {
	var position string
	var peers int
	var gateways []string
	err := tx.QueryRow(ctx, `SELECT r.position, (SELECT count(DISTINCT o.id) FROM router o JOIN interface i ON i.router_id = o.id
		WHERE o.site_id = r.site_id AND o.id <> r.id AND o.state = 'accepted' AND o.deleted_at IS NULL AND i.deleted_at IS NULL AND i.role IN ('hosts', 'cloud')),
		ARRAY(SELECT b.code FROM site_gateway g JOIN site b ON b.id = g.gateway_id WHERE g.site_id = r.site_id ORDER BY g.place)
		FROM router r WHERE r.id = $1`, refID(old.Router)).Scan(&position, &peers, &gateways)
	if err != nil {
		return err
	}
	if position == "internet-edge" && role != model.RoleOutside && role != model.RoleRouter && role != model.RoleUnused {
		tx.Warn("%s is an Internet edge router. Its interfaces have the role outside, or Internet traffic counts twice.", old.Router.Name)
	}
	if (role == model.RoleHosts || role == model.RoleCloud) && peers > 0 && len(old.Addresses) == 0 {
		tx.Warn("%s of %s has no addresses, and another router of the site counts too. Give the addresses, or traffic between the two counts twice.", old.Name, old.Router.Name)
	}
	if (role == model.RoleHosts || role == model.RoleCloud) && len(gateways) > 0 {
		tx.Warn("%s", counting.OnlyFrom(old.Site.Name, gateways...))
	}
	return nil
}

// RoleRebuild is the input of the job rebuild after a change of roles: Rebuild, with several interfaces.
type RoleRebuild struct {
	apitypes.Rebuild
	Interfaces []int64 `json:"interfaces"`
}

// SetRoles gives several interfaces one role, and one way of measuring when it says one. With RebuildFrom, the stored flows are counted again from there on.
func (s *Store) SetRoles(ctx context.Context, who audit.Actor, in apitypes.RoleChange, dry bool) (*Preview, error) {
	if err := Check(who.Viewer, "setRoles"); err != nil {
		return nil, err
	}
	return s.Change(ctx, who, dry, func(ctx context.Context, tx *Tx) error {
		var what, reason []string
		if in.Role != "" {
			what, reason = append(what, many(len(in.Interfaces), "interface gets", "interfaces get")+" the role "+string(in.Role)), append(reason, "new role: "+string(in.Role))
		}
		if in.Measured != "" {
			what, reason = append(what, many(len(in.Interfaces), "interface is", "interfaces are")+" measured as traffic is "+string(in.Measured)), append(reason, "measured as traffic is "+string(in.Measured))
		}
		if in.OnlySites != nil {
			what, reason = append(what, many(len(in.Interfaces), "interface counts", "interfaces count")+" "+fromWhere(in.OnlySites)), append(reason, "new sites whose traffic enters there")
		}
		if len(what) == 0 {
			return apitypes.Mistakes([]apitypes.FieldProblem{{Field: "role", Message: "is not there, and measured and only_sites are not either: give one of them"}})
		}
		tx.Say("%s.", strings.Join(what, ". "))
		why := strings.Join(reason, ", ")
		for _, id := range in.Interfaces {
			if _, err := s.Interfaces.UpdateIn(ctx, tx, id, Newest, apitypes.InterfaceInput{Role: in.Role, Measured: in.Measured, OnlySites: in.OnlySites}); err != nil {
				return err
			}
		}
		if in.RebuildFrom.IsZero() {
			return nil
		}
		tx.countAgain(RoleRebuild{Interfaces: in.Interfaces, Rebuild: apitypes.Rebuild{Kind: apitypes.RebuildKindRole, From: in.RebuildFrom, Reason: strings.ToUpper(why[:1]) + why[1:]}})
		return nil
	})
}

func fromWhere(only []int64) string {
	if len(only) == 0 {
		return "what comes from any source"
	}
	return "only what comes from " + many(len(only), "site", "sites")
}

// hints lead from a word of a description to a role. The first match wins.
var hints = []struct {
	role  model.Role
	words []string
}{
	{model.RoleTunnel, []string{"tunnel", "dmvpn", "vti"}},
	{model.RoleFirewall, []string{"firewall", "fw", "asa", "palo"}},
	{model.RoleCloud, []string{"cloud", "aws", "azure", "expressroute", "directconnect"}},
	{model.RoleOutside, []string{"internet", "isp"}},
	{model.RoleWAN, []string{"wan", "mpls", "sdwan", "sd-wan", "carrier", "circuit"}},
	{model.RoleRouter, []string{"core", "hub", "uplink", "router", "peer", "interco"}},
	{model.RoleHosts, []string{"lan", "users", "user", "servers", "server", "hosts", "voice", "data", "access", "switch"}},
}

// suggestRole guesses a role from the words of a name and a description. A person decides.
func suggestRole(name, description string) (role, why string) {
	if strings.HasPrefix(strings.ToLower(name), "tu") {
		return model.RoleTunnel.String(), "The name begins like that of a tunnel"
	}
	words := strings.FieldsFunc(strings.ToLower(description), func(r rune) bool { return (r < 'a' || r > 'z') && r != '-' })
	for _, h := range hints {
		for _, w := range words {
			if slices.Contains(h.words, w) {
				return h.role.String(), "The description holds the word " + w
			}
		}
	}
	return "", ""
}
