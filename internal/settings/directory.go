package settings

import (
	"context"
	"net/netip"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/model"
)

var _ model.Directory = (*Store)(nil)
var _ model.SettingsSource = (*Store)(nil)

// HostNames gives the name of each address: the given one, or else the one from reverse DNS. An address without one is missing.
func (s *Store) HostNames(ctx context.Context, list []netip.Addr) (map[netip.Addr]string, error) {
	rows, err := s.db.Query(ctx, "SELECT address, name FROM name_of_host WHERE address = ANY($1::inet[])", list)
	if err != nil {
		return nil, err
	}
	return pairs[netip.Addr](rows)
}

// NameGiven says whether a person or a file gave the name of an address.
func (s *Store) NameGiven(ctx context.Context, a netip.Addr) (given bool, err error) {
	err = s.db.QueryRow(ctx, "SELECT EXISTS (SELECT FROM given_name WHERE address = $1)", a).Scan(&given)
	return given, err
}

func pairs[K comparable](rows pgx.Rows) (map[K]string, error) {
	out := map[K]string{}
	var k K
	var name string
	_, err := pgx.ForEachRow(rows, []any{&k, &name}, func() error { out[k] = name; return nil })
	return out, err
}

// maxFound is how many hosts a search by the beginning of a name gives.
const maxFound = 100

// foundHosts reads both tables in the order of the names, and stops early. With the view, or with NOT EXISTS in place of IS NULL, PostgreSQL
// would first read all names that match. When the given names fill the answer, it reads no looked-up one after the last of them: a file can hide
// all of those. With fewer given names it reads each hidden one that matches: 200,000 in 0.2 seconds.
const foundHosts = `WITH first AS (SELECT name, address FROM given_name WHERE name >= $1 AND name < $2 ORDER BY name, address LIMIT $3)
	SELECT address FROM (SELECT name, address FROM first UNION ALL
	(SELECT name, address FROM host_name h WHERE name >= $1 AND name < $2 AND name <= coalesce((SELECT max(name) FROM first HAVING count(*) = $3), $2)
		AND (SELECT g.id FROM given_name g WHERE g.address = h.address) IS NULL ORDER BY name, address LIMIT $3)
	) q ORDER BY name, address LIMIT $3`

// FindHosts gives the addresses of the names that begin with a text. A name that a given one replaced is not found.
func (s *Store) FindHosts(ctx context.Context, begin string) ([]netip.Addr, error) {
	begin = strings.ToLower(begin)
	rows, err := s.db.Query(ctx, foundHosts, begin, begin+string(unicode.MaxRune), maxFound)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[netip.Addr])
}

// ASNames gives the names of AS numbers.
func (s *Store) ASNames(ctx context.Context, numbers []uint32) (map[uint32]string, error) {
	wide := make([]int64, len(numbers))
	for i, n := range numbers {
		wide[i] = int64(n)
	}
	rows, err := s.db.Query(ctx, "SELECT asn, name FROM as_name WHERE asn = ANY($1)", wide)
	if err != nil {
		return nil, err
	}
	return pairs[uint32](rows)
}

// Covering gives what each source, and the watch list, say of the ranges that hold an address. Values that an overruling
// row masks, and the watch list, are for some eyes only: see ranges.Unmasked and model.Class.ForReader.
func (s *Store) Covering(ctx context.Context, a netip.Addr) ([]model.SourceRange, error) {
	return s.said(ctx, s.db, " AND prefix >>= $1", model.PlainAddress(a))
}

// Around gives what each source, and the watch list, say of the ranges that hold any one of a list: for a page of the merged
// ranges. As for Covering, a viewer may not see all of it.
func (s *Store) Around(ctx context.Context, list []netip.Prefix) ([]model.SourceRange, error) {
	// Every prefix that could hold one of them. PostgreSQL looks these up at once, and would try >>= with each pair.
	seen, could := map[netip.Prefix]bool{}, []netip.Prefix{}
	for _, p := range list {
		for bits := p.Bits(); bits >= 0; bits-- {
			around := netip.PrefixFrom(p.Addr(), bits).Masked()
			if seen[around] {
				break // and all that hold it
			}
			seen[around], could = true, append(could, around)
		}
	}
	return s.said(ctx, s.db, " AND prefix = ANY($1::cidr[])", could)
}
