package settings

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"golang.org/x/text/unicode/norm"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Observed is what a look at the interfaces of a router changed.
type Observed struct {
	Added, Changed int
	// RebuildFrom is when the earliest index that is new to flo began, where that is in the past. The marks of flows since
	// then used the interface that had the index before. Zero: nothing to rebuild.
	RebuildFrom time.Time
	// Refused is how many indexes got no row, because the router has maxStandIns of them already.
	Refused int
}

const (
	maxInterfaces = 5000 // of one router
	maxStandIns   = 500  // of them that only flows name. An index comes from a packet that anybody can send

	maxSaidName = 200 // bytes, as of a name in option data: internal/decode
	maxSaidText = 500 // bytes, as the contract allows a description
)

// Heard makes a text of a router harmless: nobody can correct it here. What no name should hold stays visible, so two names
// that differ do not become one.
func Heard(text string, most int) string {
	text, _, _ = strings.Cut(text, "\x00")
	text = strings.ToValidUTF8(text[:min(len(text), most)], string(unicode.ReplacementChar))
	return norm.NFC.String(strings.TrimSpace(strings.Map(func(r rune) rune {
		if OneLine(string(r)) {
			return r
		}
		return unicode.ReplacementChar
	}, text)))
}

// Observe takes in what a router, vakr, SNMP or a CSV says of the interfaces of a router. An interface is known by its name,
// and keeps its identity, its role and its class when its index changes. One that is not in the list stays: missing is
// not gone. source is vakr, snmp, router or csv.
func (tx *Tx) Observe(ctx context.Context, router int64, source string, seen []model.ImportedInterface) (*Observed, error) {
	var name string
	var since time.Time
	err := tx.QueryRow(ctx, "SELECT name, created_at FROM router WHERE id = $1 AND deleted_at IS NULL AND state <> 'ignored'", router).Scan(&name, &since)
	if err != nil {
		return nil, explain(err, "router", nil)
	}
	seen = slices.Clone(seen)
	for i := range seen {
		seen[i].Name, seen[i].Description = Heard(seen[i].Name, maxSaidName), Heard(seen[i].Description, maxSaidText)
	}
	seen = slices.DeleteFunc(seen, func(i model.ImportedInterface) bool { return i.Name == "" }) // flows still name its index
	if err := tx.fewInterfaces(ctx, router, name, seen); err != nil {
		return nil, err
	}
	o := &observer{Tx: tx, router: router, registered: since, source: source, now: time.Now().Truncate(time.Microsecond)} // as PostgreSQL gives times back
	for _, i := range seen {
		if err := o.one(ctx, i); err != nil {
			return nil, fmt.Errorf("interface %s of %s: %w", i.Name, name, err)
		}
	}
	names := make([]string, len(seen))
	for i := range seen {
		names[i] = seen[i].Name
	}
	if _, err := tx.Exec(ctx, "UPDATE interface SET seen_at = now() WHERE router_id = $1 AND name = ANY($2) AND deleted_at IS NULL", router, names); err != nil {
		return nil, err
	}
	if o.found.Added+o.found.Changed == 0 {
		return &o.found, nil
	}
	tx.publish = true
	tx.count(audit.Changed, "router", name)
	return &o.found, audit.Write(ctx, tx, audit.Entry{Who: tx.Who, Action: audit.Changed, Kind: "router", ObjectID: strconv.FormatInt(router, 10), Name: name,
		After: map[string]any{"interfaces_from": source, "interfaces_added": o.found.Added, "interfaces_changed": o.found.Changed}})
}

// fewInterfaces refuses more interfaces than flo keeps for one router. Each one costs a few queries under the lock of all
// changes.
func (tx *Tx) fewInterfaces(ctx context.Context, router int64, name string, seen []model.ImportedInterface) error {
	fresh := map[string]bool{}
	for _, i := range seen {
		fresh[i.Name] = true
	}
	have, err := list[string](ctx, tx, "SELECT to_jsonb(name) FROM interface WHERE router_id = $1 AND deleted_at IS NULL", router)
	if err != nil {
		return err
	}
	for _, n := range have {
		delete(fresh, n)
	}
	if n := len(have) + len(fresh); n > maxInterfaces {
		return apitypes.NotPossible(fmt.Sprintf("The router %s would have %d interfaces, and flo keeps %d.", name, n, maxInterfaces), "Leave out those that send no flows.")
	}
	return nil
}

type observer struct {
	*Tx
	router     int64
	registered time.Time
	source     string
	now        time.Time
	found      Observed
}

type known struct {
	id          int64
	name        string
	description string
	speed       *int64
	addresses   []netip.Addr
	source      string
	counts      bool // it has a role or a class, or is measured where its traffic leaves, so its index decides how flows count
}

const knownFields = "SELECT x.id, x.name, x.description, x.speed, x.addresses, x.source, x.role <> 'not-set' OR coalesce(x.class, '') <> '' OR x.measured <> 'arriving' FROM interface x"

func (o *observer) find(ctx context.Context, sql string, args ...any) (*known, error) {
	k := new(known)
	err := o.QueryRow(ctx, knownFields+sql, args...).Scan(&k.id, &k.name, &k.description, &k.speed, &k.addresses, &k.source, &k.counts)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return k, err
}

// placeholder is the name of the stand-in for an index that nothing names. No router calls an interface so, but many have an
// if3 whose index is another number.
func placeholder(index uint32) string { return fmt.Sprintf("ifIndex%d", index) }

func (o *observer) one(ctx context.Context, i model.ImportedInterface) error {
	have, err := o.find(ctx, " WHERE x.router_id = $1 AND x.name = $2 AND x.deleted_at IS NULL", o.router, i.Name)
	if err != nil {
		return err
	}
	if have == nil && i.Index != 0 {
		// Flows named the index before anyone named the interface: the row, and the role that it was given, get the name.
		if have, err = o.find(ctx, " WHERE x.router_id = $1 AND x.name = $2 AND x.deleted_at IS NULL", o.router, placeholder(i.Index)); err != nil {
			return err
		}
	}
	added := have == nil
	if added {
		have = &known{name: i.Name, source: o.source}
		err := o.QueryRow(ctx, "INSERT INTO interface (router_id, name, source, created_by, updated_by) VALUES ($1, $2, $3, $4, $4) RETURNING id", o.router, i.Name, o.source, o.Who.ID()).Scan(&have.id)
		if err != nil {
			return err
		}
		o.found.Added++
	}
	changed, err := o.facts(ctx, have, i)
	if err != nil {
		return err
	}
	moved, err := o.index(ctx, have, i, added)
	if err != nil {
		return err
	}
	if (changed || moved) && !added {
		o.found.Changed++
	}
	if i.Role == 0 && i.Class == 0 && i.Measured == "" && i.OnlySites == nil {
		return nil
	}
	in := apitypes.InterfaceInput{Measured: apitypes.Measured(i.Measured)}
	if i.Role != 0 {
		in.Role = apitypes.InterfaceRole(i.Role.String())
	}
	if i.Class != 0 {
		in.Class = i.Class.String()
	}
	if i.OnlySites != nil {
		if err := o.QueryRow(ctx, `SELECT coalesce(array_agg(s.id ORDER BY u.n), '{}') FROM unnest($1::text[]) WITH ORDINALITY u (code, n) JOIN site s ON upper(s.code) = upper(u.code COLLATE "C") AND s.deleted_at IS NULL`, i.OnlySites).Scan(&in.OnlySites); err != nil {
			return err
		}
	}
	_, err = o.s.Interfaces.UpdateIn(ctx, o.Tx, have.id, Newest, in)
	return err
}

// facts writes what differs of the name, the description, the speed and the addresses. What was not said stays.
func (o *observer) facts(ctx context.Context, have *known, i model.ImportedInterface) (bool, error) {
	want := *have
	if want.addresses == nil {
		want.addresses = []netip.Addr{} // the column is never NULL
	}
	want.name, want.source = i.Name, o.source
	if i.Description != "" {
		want.description = i.Description
	}
	if i.Speed != 0 {
		speed := int64(min(i.Speed, 1<<62))
		want.speed = &speed
	}
	if i.Addresses != nil {
		want.addresses = make([]netip.Addr, 0, len(i.Addresses))
		for _, a := range i.Addresses {
			want.addresses = append(want.addresses, model.PlainAddress(a))
		}
		slices.SortFunc(want.addresses, netip.Addr.Compare)
	}
	same := want.name == have.name && want.source == have.source && want.description == have.description && slices.Equal(want.addresses, have.addresses) &&
		(want.speed == have.speed || want.speed != nil && have.speed != nil && *want.speed == *have.speed)
	if same {
		return false, nil
	}
	_, err := o.Exec(ctx, `UPDATE interface SET name = $2, description = $3, speed = $4, addresses = $5, source = $6,
		revision = revision + 1, updated_at = now(), updated_by = $7 WHERE id = $1`, have.id, want.name, want.description, want.speed, want.addresses, want.source, o.Who.ID())
	return true, err
}

// index says from when on the index means this interface, and ends what it meant before.
func (o *observer) index(ctx context.Context, have *known, i model.ImportedInterface, added bool) (bool, error) {
	id := have.id
	if i.Index == 0 {
		return false, nil
	}
	var now bool
	var used int
	err := o.QueryRow(ctx, `SELECT coalesce(bool_or(interface_id = $2 AND upper_inf(valid)), false), count(*) FILTER (WHERE index = $3)
		FROM interface_index WHERE router_id = $1 AND (index = $3 OR interface_id = $2)`, o.router, id, int64(i.Index)).Scan(&now, &used)
	if err != nil {
		return false, err
	}
	if now {
		var same bool
		if err := o.QueryRow(ctx, "SELECT EXISTS (SELECT FROM interface_index WHERE interface_id = $1 AND index = $2 AND upper_inf(valid))", id, int64(i.Index)).Scan(&same); err != nil || same {
			return false, err
		}
	}
	from := o.now
	switch {
	case !i.Since.IsZero() && i.Since.Before(o.now):
		from = i.Since
	case i.Since.IsZero() && added && used == 0:
		from = o.registered // nobody ever had this index, so it was this interface since flo knows the router
	}
	if i.Since.IsZero() {
		// Flows named the index first, so it has been this interface for as long as the stand-in had it.
		err := o.QueryRow(ctx, "SELECT least($1, min(lower(p.valid))) FROM interface_index p JOIN interface x ON x.id = p.interface_id WHERE x.router_id = $2 AND x.name = $3 AND x.id <> $4 AND x.deleted_at IS NULL AND p.index = $5 AND upper_inf(p.valid)",
			from, o.router, placeholder(i.Index), id, int64(i.Index)).Scan(&from)
		if err != nil {
			return false, err
		}
	}
	if err := o.endAt(ctx, from, "router_id = $2 AND (index = $3 OR interface_id = $4)", o.router, int64(i.Index), id); err != nil {
		return false, err
	}
	if _, err := o.Exec(ctx, "INSERT INTO interface_index (interface_id, router_id, index, valid) VALUES ($1, $2, $3, tstzrange($4, NULL))", id, o.router, int64(i.Index), from); err != nil {
		return false, err
	}
	if _, err := o.Exec(ctx, `UPDATE interface x SET deleted_at = now() WHERE router_id = $1 AND name = $2 AND id <> $3 AND deleted_at IS NULL AND NOT EXISTS (SELECT FROM interface_index p WHERE p.interface_id = x.id)
		AND NOT EXISTS (SELECT FROM circuit c WHERE c.interface_id = x.id AND c.deleted_at IS NULL)`, o.router, placeholder(i.Index), id); err != nil {
		return false, err
	}
	// Flows since then had another role only when the index was that of another interface, or when this one has a role or gets one.
	if marks := used > 0 || i.Role != 0 || i.Class != 0 || i.Measured != "" || i.OnlySites != nil || have.counts; marks && from.Before(o.now) && (o.found.RebuildFrom.IsZero() || from.Before(o.found.RebuildFrom)) {
		o.found.RebuildFrom = from
	}
	return true, nil
}

// endAt cuts the periods that match at a moment: what began later never was.
func (tx *Tx) endAt(ctx context.Context, at time.Time, where string, args ...any) error {
	args = append([]any{at}, args...)
	if _, err := tx.Exec(ctx, "DELETE FROM interface_index WHERE lower(valid) >= $1 AND "+where, args...); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, "UPDATE interface_index SET valid = tstzrange(lower(valid), $1) WHERE (upper_inf(valid) OR upper(valid) > $1) AND "+where, args...)
	return err
}

// endIndexes ends the periods of things that are deleted.
func (tx *Tx) endIndexes(ctx context.Context, where string, id int64) error {
	_, err := tx.Exec(ctx, "UPDATE interface_index SET valid = tstzrange(lower(valid), greatest(now(), lower(valid) + interval '1 ms')) WHERE upper_inf(valid) AND "+where, id)
	return err
}

// NameIndexes gives a row to each index that flows name and nothing else does, so that a person can give it a role. It is
// called ifIndex3 for the index 3, and gets its real name when something names it. A router gets maxStandIns of them at most, and
// Refused says how many had to wait: a person then looks at what sends them.
func (tx *Tx) NameIndexes(ctx context.Context, router int64, indexes []uint32) (*Observed, error) {
	var missing []model.ImportedInterface
	var free int
	if err := tx.QueryRow(ctx, "SELECT greatest(0, $2 - count(*)) FROM interface WHERE router_id = $1 AND deleted_at IS NULL AND name ~ '^ifIndex[0-9]+$'", router, maxStandIns).Scan(&free); err != nil {
		return nil, err
	}
	refused := 0
	for _, n := range indexes {
		if n == 0 {
			continue // the router itself
		}
		var there bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM interface_index WHERE router_id = $1 AND index = $2 AND upper_inf(valid))", router, int64(n)).Scan(&there); err != nil {
			return nil, err
		}
		if there {
			continue
		}
		if len(missing) == free {
			refused++
		} else {
			missing = append(missing, model.ImportedInterface{Name: placeholder(n), Index: n})
		}
	}
	if len(missing) == 0 {
		return &Observed{Refused: refused}, nil
	}
	o, err := tx.Observe(ctx, router, "router", missing)
	if err != nil {
		return nil, err
	}
	o.Refused = refused
	return o, nil
}

// Discovered notes that a look at a router ended, and how. problem is what failed and what to do, or "".
func (tx *Tx) Discovered(ctx context.Context, router int64, problem string) error {
	_, err := tx.Exec(ctx, "UPDATE router SET discovered_at = CASE WHEN $2 = '' THEN now() ELSE discovered_at END, discover_error = nullif($2, '') WHERE id = $1", router, problem)
	return err
}
