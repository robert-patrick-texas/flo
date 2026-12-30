package settings

import (
	"context"
	"net/http"
	"net/netip"
	"slices"
	"strconv"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
)

var positions = []string{"", "site-core", "site-edge", "hub", "cloud-edge", "inside", "internet-edge"}

func (s *Store) network() {
	s.Routers = s.routers()
	s.Interfaces = s.interfaces()
	s.Circuits = s.circuits()
	s.Credentials = s.credentials()
}

// address brings an address into its normal form.
func (m *mistakes) address(field string, s *string) {
	a, err := netip.ParseAddr(*s)
	if err != nil || a.Zone() != "" {
		m.add(field, "%q is not an address, such as 192.0.2.1", *s)
		return
	}
	*s = a.Unmap().String()
}

// withoutRole counts the interfaces of the router x that nobody gave a role.
const withoutRole = "(SELECT count(*) FROM interface i WHERE i.router_id = x.id AND i.deleted_at IS NULL AND i.role = 'not-set')"

func (s *Store) routers() *Set[apitypes.RouterInput, apitypes.Router] {
	return &Set[apitypes.RouterInput, apitypes.Router]{s: s, kind: "router", op: "Router", table: "router", publishes: true, sourced: true,
		fields: storedFields + `, x.name, x.address, x.site_id, x.location_id, x.position, x.interfaces_from, x.snmp_address, x.snmp_credential_id, x.note, x.source,
			x.discovered_at, x.discover_error, ` + refSite + ` AS site,
			jsonb_build_object('state', '', 'faults', '[]'::jsonb, 'trend', '[]'::jsonb) AS health,
			(SELECT count(*) FROM interface i WHERE i.router_id = x.id AND i.deleted_at IS NULL) AS interfaces,
			` + withoutRole + ` AS without_role`,
		from: joinSite, order: "x.name", find: "concat_ws(' ', x.name, host(x.address), s.code, s.name)",
		sorts:   map[string]string{"name": natural("x.name"), "site": natural("s.code"), "without_role": withoutRole, "interfaces_from": natural("x.interfaces_from"), "discovered_at": "x.discovered_at"},
		visible: "x.state <> 'ignored'",
		filters: map[string]string{"site": "x.site_id = @site"},
		uses: union("SELECT "+ref("circuit", "o.id", "o.name", "NULL")+" FROM circuit o JOIN interface i ON i.id = o.interface_id WHERE o.deleted_at IS NULL AND i.router_id = {id}",
			used("alert_rule", "alert_rule", "name", "o.content->'routers' @> to_jsonb({id})")),
		taken: map[string]string{"router_address_key": "address", "router_name_key": "name"},
		check: checkRouter,
		columns: func(in *apitypes.RouterInput) map[string]any {
			state := "accepted"
			if !in.Enabled {
				state = "retired" // its address is free for another router, and its past flows keep its name
			}
			return map[string]any{"state": state, "name": in.Name, "address": in.Address, "site_id": in.SiteId, "location_id": in.LocationId, "position": in.Position,
				"interfaces_from": string(in.InterfacesFrom), "snmp_address": model.OrNil(in.SnmpAddress), "snmp_credential_id": in.SnmpCredentialId, "note": in.Note}
		},
		removes: func(ctx context.Context, tx *Tx, id int64, _ *apitypes.Router) error {
			if _, err := tx.Exec(ctx, "UPDATE interface SET deleted_at = now(), updated_at = now(), updated_by = $2 WHERE router_id = $1 AND deleted_at IS NULL", id, tx.Who.ID()); err != nil {
				return err
			}
			return tx.endIndexes(ctx, "router_id = $1", id)
		},
	}
}

func checkRouter(ctx context.Context, tx *Tx, old *apitypes.Router, in *apitypes.RouterInput) error {
	var m mistakes
	m.line("name", &in.Name, 1)
	m.text("note", &in.Note, 0)
	m.address("address", &in.Address)
	if in.SnmpAddress != "" {
		m.address("snmp_address", &in.SnmpAddress)
	}
	if !slices.Contains(positions, in.Position) {
		m.add("position", "is not one that flo knows")
	}
	if !slices.Contains([]string{"vakr", "snmp", "router", "csv"}, string(in.InterfacesFrom)) {
		m.add("interfaces_from", "is vakr, snmp, router or csv")
	}
	if old != nil && (in.Name != old.Name || in.SiteId != old.SiteId) {
		if err := tx.suppliedElsewhere(old.Source, "router's name and site"); err != nil {
			return err
		}
	}
	for _, x := range []struct {
		field, table, word string
		id                 *int64
	}{{"site_id", "site", "site", &in.SiteId}, {"location_id", "location", "location", in.LocationId}, {"snmp_credential_id", "snmp_credential", "credential", in.SnmpCredentialId}} {
		if err := m.exists(ctx, tx, x.field, x.table, x.word, x.id); err != nil {
			return err
		}
	}
	if err := m.problem(); err != nil {
		return err
	}
	if in.LocationId != nil {
		var site int64
		if err := tx.QueryRow(ctx, "SELECT site_id FROM location WHERE id = $1", *in.LocationId).Scan(&site); err != nil {
			return err
		}
		if site != in.SiteId {
			return apitypes.NotPossible("The location belongs to another site.", "Choose a location of the same site, or none.")
		}
	}
	// A sender that was ignored is one no more once it has a name.
	return tx.showSender(ctx, in.Address)
}

func (tx *Tx) showSender(ctx context.Context, address string) error {
	tag, err := tx.Exec(ctx, "UPDATE router SET deleted_at = now(), updated_at = now(), updated_by = $2 WHERE address = $1 AND state = 'ignored' AND deleted_at IS NULL", address, tx.Who.ID())
	if tag.RowsAffected() > 0 {
		tx.publish = true
	}
	return err
}

// AcceptSender registers an address that sends. Its flows count from now on.
func (s *Store) AcceptSender(ctx context.Context, who audit.Actor, in apitypes.AcceptSender) (*apitypes.Router, *Preview, error) {
	if err := Check(who.Viewer, "acceptSender"); err != nil {
		return nil, nil, err
	}
	var m mistakes
	if err := m.within(&in); err != nil {
		return nil, nil, err
	}
	var out *apitypes.Router
	p, err := s.Change(ctx, who, false, func(ctx context.Context, tx *Tx) (err error) {
		_, out, err = s.Routers.add(ctx, tx, apitypes.RouterInput{Name: in.Name, Address: in.Address, SiteId: in.SiteId, Position: in.Position, InterfacesFrom: "router", Enabled: true}, nil)
		return err
	})
	return out, p, err
}

// IgnoreSender hides an address that sends, or shows it again.
func (s *Store) IgnoreSender(ctx context.Context, who audit.Actor, in apitypes.SenderAddress) error {
	if err := Check(who.Viewer, "ignoreSender"); err != nil {
		return err
	}
	var m mistakes
	m.address("address", &in.Address)
	if err := m.problem(); err != nil {
		return err
	}
	_, err := s.Change(ctx, who, false, func(ctx context.Context, tx *Tx) error {
		action := audit.Enabled
		if in.Ignored {
			action = audit.Disabled
			var state string
			err := tx.QueryRow(ctx, `INSERT INTO router (state, address, created_by, updated_by) VALUES ('ignored', $1, $2, $2)
				ON CONFLICT (address) WHERE deleted_at IS NULL AND state <> 'retired' DO UPDATE SET updated_at = now() RETURNING state`, in.Address, tx.Who.ID()).Scan(&state)
			if err != nil {
				return err
			}
			if state != "ignored" {
				return conflict("registered", "This address belongs to a router.", "Disable the router instead.")
			}
			tx.publish = true
		} else if err := tx.showSender(ctx, in.Address); err != nil {
			return err
		}
		tx.Say("The sender %s was %s.", in.Address, map[bool]string{true: "hidden", false: "shown again"}[in.Ignored])
		return audit.Write(ctx, tx, audit.Entry{Who: who, Action: action, Kind: "sender", ObjectID: in.Address, Name: in.Address})
	})
	return err
}

func (s *Store) circuits() *Set[apitypes.CircuitInput, apitypes.Circuit] {
	return &Set[apitypes.CircuitInput, apitypes.Circuit]{s: s, kind: "circuit", op: "Circuit", table: "circuit", publishes: true, sourced: true,
		fields: storedFields + ", x.name, x.carrier, x.interface_id, x.rate_in, x.rate_out, x.backup, x.internet, x.source, " +
			ref("interface", "i.id", "i.name", "i.description") + " AS interface, " + ref("router", "o.id", "o.name", "NULL") + " AS router, " + refSite + " AS site",
		from:  "LEFT JOIN interface i ON i.id = x.interface_id LEFT JOIN router o ON o.id = i.router_id LEFT JOIN site s ON s.id = o.site_id",
		order: "x.name", find: "concat_ws(' ', x.name, x.carrier, o.name, s.code)",
		sorts:   map[string]string{"name": natural("x.name"), "site": natural("s.code"), "router": natural("o.name"), "rate_in": "x.rate_in", "rate_out": "x.rate_out", "source": natural("x.source")},
		filters: map[string]string{"site": "s.id = @site"},
		uses:    used("alert_rule", "alert_rule", "name", "o.content->'circuits' @> to_jsonb({id})"),
		taken:   map[string]string{"circuit_name_key": "name"},
		check: func(ctx context.Context, tx *Tx, old *apitypes.Circuit, in *apitypes.CircuitInput) error {
			var m mistakes
			m.line("name", &in.Name, 1)
			m.line("carrier", &in.Carrier, 0)
			if in.RateIn < 1 {
				m.add("rate_in", "is missing: the rate that the carrier sells, in bit/s")
			}
			if in.RateOut < 1 {
				m.add("rate_out", "is missing: the rate that the carrier sells, in bit/s")
			}
			if old != nil && (in.Name != old.Name || in.Carrier != old.Carrier || in.RateIn != old.RateIn || in.RateOut != old.RateOut) {
				if err := tx.suppliedElsewhere(old.Source, "circuit's name, carrier and rates"); err != nil {
					return err
				}
			}
			if err := m.exists(ctx, tx, "interface_id", "interface", "interface", in.InterfaceId); err != nil {
				return err
			}
			if err := m.problem(); err != nil || in.InterfaceId == nil || !in.Enabled || tx.Source != "" { // an import looks when all circuits have their places
				return err
			}
			return tx.oneCircuit(ctx, old, *in.InterfaceId)
		},
		columns: func(in *apitypes.CircuitInput) map[string]any {
			return map[string]any{"name": in.Name, "carrier": in.Carrier, "interface_id": in.InterfaceId, "rate_in": in.RateIn, "rate_out": in.RateOut, "backup": in.Backup, "internet": in.Internet}
		}}
}

// oneCircuit refuses a second circuit on an interface: the traffic of the interface is that of one circuit.
func (tx *Tx) oneCircuit(ctx context.Context, old *apitypes.Circuit, port int64) error {
	var self int64
	if old != nil {
		self = old.Id
	}
	names, err := list[string](ctx, tx, "SELECT to_jsonb(name) FROM circuit WHERE interface_id = $1 AND id <> $2 AND deleted_at IS NULL AND disabled_at IS NULL ORDER BY id LIMIT 1", port, self)
	if err != nil || len(names) == 0 {
		return err
	}
	return apitypes.Problem{Code: "taken", Status: http.StatusConflict, Title: "This interface has the circuit " + names[0] + " already.", Next: "Choose another interface, or disable that circuit first.",
		Fields: []apitypes.FieldProblem{{Field: "interface_id", Message: "has the circuit " + names[0] + " already"}}}
}

// refID turns the ID of a Ref back into a number. 0: there is none.
func refID(r apitypes.Ref) int64 {
	id, _ := strconv.ParseInt(r.Id, 10, 64)
	return id
}
