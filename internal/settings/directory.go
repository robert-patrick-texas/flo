package settings

import (
	"context"
	"net/netip"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/model"
)

var _ model.Directory = (*Store)(nil)
var _ model.SettingsSource = (*Store)(nil)

func nilIfZero(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// HostNames gives the names from reverse DNS. An address without one is missing.
func (s *Store) HostNames(ctx context.Context, list []netip.Addr) (map[netip.Addr]string, error) {
	rows, err := s.db.Query(ctx, "SELECT address, name FROM host_name WHERE address = ANY($1::inet[]) AND name IS NOT NULL", list)
	if err != nil {
		return nil, err
	}
	return pairs[netip.Addr](rows)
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

// FindHosts gives the addresses of the names that begin with a text.
func (s *Store) FindHosts(ctx context.Context, begin string) ([]netip.Addr, error) {
	pattern := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.ToLower(begin)) + "%"
	rows, err := s.db.Query(ctx, "SELECT address FROM host_name WHERE name LIKE $1 ORDER BY name, address LIMIT $2", pattern, maxFound)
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
	return said(ctx, s.db, " AND prefix >>= $1", a.Unmap().WithZone(""))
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
	return said(ctx, s.db, " AND prefix = ANY($1::cidr[])", could)
}
