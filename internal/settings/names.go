package settings

import (
	"context"
	"net/netip"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

// Names of hosts are in two tables: given_name has those of people and files, and host_name what the name servers said. The view name_of_host
// has the one that holds for each address (contract/postgres/0459_host_names.sql).

const hostNameKind = "host-name"

func (s *Store) names() { s.GivenNames, s.Names = s.namesIn("given_name"), s.namesIn("name_of_host") }

// namesIn works with a table that has the columns of given_name. The view only lists.
func (s *Store) namesIn(table string) *Set[apitypes.HostNameInput, apitypes.HostName] {
	const given = "(x.source <> 'dns')"
	return &Set[apitypes.HostNameInput, apitypes.HostName]{s: s, kind: hostNameKind, word: "host name", op: "HostName", table: table, hard: true, sourced: true,
		fields: "x.id, x.revision, host(x.address) AS address, x.name, " + given + " AS given, x.source, x.updated_at AS changed_at, (SELECT a.name FROM account a WHERE a.id = x.updated_by) AS updated_by",
		order:  "x.name", find: "x.name || ' ' || host(x.address)", around: "x.address <<= @range",
		sorts:   map[string]string{"address": "x.address", "name": natural("x.name"), "given": given, "changed_at": "x.updated_at"},
		filters: map[string]string{"given": given + " = @given"},
		taken:   map[string]string{"given_name_address_key": "address"},
		check: func(_ context.Context, _ *Tx, _ *apitypes.HostName, in *apitypes.HostNameInput) error {
			var m mistakes
			m.address("address", &in.Address)
			name, ok := HostName(strings.TrimSpace(in.Name))
			if !ok {
				m.add("name", "%q %s", in.Name, NoHostName)
			}
			in.Name = name
			return m.problem()
		},
		columns: func(in *apitypes.HostNameInput) map[string]any {
			return map[string]any{"address": in.Address, "name": in.Name}
		},
	}
}

// NoHostName says what is wrong with a name that HostName refuses.
const NoHostName = "is not a name of a host, such as s01-ph-073.example.com. It has 253 characters at most: letters, digits, and between them hyphens, underscores and single dots. It does not end in .arpa"

// HostName brings the name of a host into the form that flo stores and a search looks for: in small letters, without the dot at its end. What a
// name server says of an address can be anything, so what is no name is refused.
func HostName(name string) (string, bool) {
	name = strings.ToLower(strings.TrimSuffix(name, "."))
	const signs = "-_."
	ok := len(name) <= 253 && strings.Trim(name, signs) != "" && strings.Trim(name, "abcdefghijklmnopqrstuvwxyz0123456789"+signs) == ""
	return name, ok && !strings.Contains("."+name+".", "..") && !strings.HasSuffix(name, ".arpa")
}

// GivenName is the name that a file gives to an address.
type GivenName struct {
	Address netip.Addr
	Name    string
}

// PutHostNames writes the names of a file in one go, and takes away those of the list remove. The caller has read the names with HostName, each
// address once, and shown what changes.
func (tx *Tx) PutHostNames(ctx context.Context, file string, rows []GivenName, remove []netip.Addr) error {
	addresses, names := make([]netip.Addr, len(rows)), make([]string, len(rows))
	for i, r := range rows {
		addresses[i], names[i] = r.Address, r.Name
	}
	var added, changed int
	err := tx.QueryRow(ctx, `WITH put AS (INSERT INTO given_name (address, name, source, updated_by) SELECT a, n, $3, $4 FROM unnest($1::inet[], $2::text[]) q (a, n)
		ON CONFLICT (address) DO UPDATE SET name = EXCLUDED.name, source = EXCLUDED.source, revision = given_name.revision + 1, updated_at = now(), updated_by = EXCLUDED.updated_by RETURNING revision = 1 AS fresh)
		SELECT count(*) FILTER (WHERE fresh), count(*) FILTER (WHERE NOT fresh) FROM put`, addresses, names, tx.source(), tx.Who.ID()).Scan(&added, &changed)
	if err != nil {
		return explain(err, "host name", nil)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM given_name WHERE address = ANY($1::inet[])", remove); err != nil {
		return err
	}
	// Else each connection goes on with its plans for the table as it was, a small or an empty one, until PostgreSQL looks by itself. A dry run
	// needs it too: its rows are gone, but they still take their space, and such a plan reads all of it again and again.
	if _, err := tx.Exec(ctx, "ANALYZE given_name"); err != nil {
		return err
	}
	tx.sayFirst("Names of hosts: %s.", format.Changes(added, changed, len(remove)))
	return audit.Write(ctx, tx, audit.Entry{Who: tx.Who, Action: audit.Changed, Kind: hostNameKind, Name: file,
		After: map[string]any{"names_added": added, "names_changed": changed, "names_removed": len(remove)}})
}

// ClearHostNames forgets what the name servers said, of all addresses or of those in a range, so that flo asks them again. A host for which they
// had no name is asked for again too, but it does not count here. Given names stay.
func (s *Store) ClearHostNames(ctx context.Context, who audit.Actor, in apitypes.HostNameClearing, dry bool) (*apitypes.HostNamesCleared, error) {
	if err := Check(who.Viewer, "clearHostNames"); err != nil {
		return nil, err
	}
	in.Range = strings.TrimSpace(in.Range)
	inside, name := everyAddress, "Looked-up names"
	if in.Range != "" {
		var err error
		if inside, err = parseRange(in.Range); err != nil {
			return nil, apitypes.Mistakes([]apitypes.FieldProblem{{Field: "range", Message: err.Error()}})
		}
		name += " in " + in.Range
	}
	take := "WITH gone AS (DELETE FROM host_name WHERE address <<= ANY($1::cidr[]) RETURNING name) SELECT count(name), count(*) FROM gone"
	if dry {
		take = "SELECT count(name), count(*) FROM host_name WHERE address <<= ANY($1::cidr[])"
	}
	out, rows := new(apitypes.HostNamesCleared), 0
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if !dry { // the lookups write some names at a time, in any order: each side could wait for a row of the other one
			if _, err := tx.Exec(ctx, "LOCK TABLE host_name IN SHARE ROW EXCLUSIVE MODE"); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(ctx, take, inside).Scan(&out.Names, &rows); err != nil || dry || rows == 0 {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{Who: who, Action: audit.Deleted, Kind: hostNameKind, Name: name, After: map[string]any{"names_removed": out.Names}})
	})
	return out, err
}

var everyAddress = ranges.Prefixes("0.0.0.0/0", "::/0")
