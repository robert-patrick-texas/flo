package settings

import (
	"context"
	"math"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/servers"
)

// serverCache keeps all servers until something changes one, in this program or in another.
type serverCache struct {
	mu   sync.Mutex
	kept *allServers
}

type allServers struct {
	number uint64
	table  *servers.Table
	names  []servers.Server
	list   []apitypes.EnterpriseServer
	last   map[int64]int64 // server to the moment in which its last address ends, in ms
}

// Servers gives the enterprise servers in force and a number that grows with each change (model.Directory).
func (s *Store) Servers(ctx context.Context) (*servers.Table, uint64, error) {
	all, err := s.allServers(ctx)
	if err != nil {
		return nil, 0, err
	}
	return all.table, all.number, nil
}

// ServerNames gives the name of every server, and since when it is counted (model.Directory).
func (s *Store) ServerNames(ctx context.Context) ([]servers.Server, error) {
	all, err := s.allServers(ctx)
	if err != nil {
		return nil, err
	}
	return all.names, nil
}

// EveryServer gives all servers in the order of their names, without what the settings database does not know of them. Nobody changes what it
// returns, nor the entries in it. inForce says whether a server has an address after a moment. One that a person ended can have one: an import brought
// its public address again (docs/DECISIONS.md, D-69).
func (s *Store) EveryServer(ctx context.Context) (list []apitypes.EnterpriseServer, inForce func(id int64, at time.Time) bool, err error) {
	all, err := s.allServers(ctx)
	if err != nil {
		return nil, nil, err
	}
	return all.list, func(id int64, at time.Time) bool { return all.last[id] > at.UnixMilli() }, nil
}

func (s *Store) allServers(ctx context.Context) (*allServers, error) {
	c := &s.servers
	c.mu.Lock()
	defer c.mu.Unlock()
	var number uint64
	if err := s.db.QueryRow(ctx, "SELECT number FROM server_change").Scan(&number); err != nil {
		return nil, err
	}
	if c.kept != nil && c.kept.number == number {
		return c.kept, nil
	}
	all := &allServers{last: map[int64]int64{}}
	// One view of the tables for all of it.
	err := pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "SELECT number FROM server_change").Scan(&all.number); err != nil {
			return err
		}
		parts, err := serverParts(ctx, tx, "true")
		if err != nil {
			return err
		}
		rule := make([]servers.Entry, 0, len(parts))
		for _, p := range parts {
			end := p.rule.To
			if end == 0 {
				end = math.MaxInt64
			}
			all.last[int64(p.rule.Server)] = max(all.last[int64(p.rule.Server)], end)
			if p.rule.From == 0 || p.rule.To == 0 || p.rule.From < p.rule.To { // a millisecond is the smallest time that a flow has
				rule = append(rule, p.rule)
			}
		}
		if all.table, err = servers.New(rule); err != nil {
			return err
		}
		all.list, err = everyServer(ctx, tx, s.EnterpriseServers, natural("x.name"), parts)
		return err
	})
	if err != nil {
		return nil, err
	}
	for i := range all.list {
		x := &all.list[i]
		one := servers.Server{Number: uint32(x.Id), Name: x.Name, Slug: x.Slug}
		if x.CountedSince != nil {
			one.CountedSince = *x.CountedSince
		}
		all.names = append(all.names, one)
	}
	c.kept = all
	return all, nil
}

// EveryServer gives all servers as they are in this change.
func (tx *Tx) EveryServer(ctx context.Context) ([]apitypes.EnterpriseServer, error) {
	parts, err := serverParts(ctx, tx, "true")
	if err != nil {
		return nil, err
	}
	return everyServer(ctx, tx, tx.s.EnterpriseServers, "x.id", parts)
}

// everyServer reads all servers in an order, for the store itself: nobody's rights are asked. parts has the entries of all.
func everyServer(ctx context.Context, db querier, t *Set[apitypes.EnterpriseServerInput, apitypes.EnterpriseServer], by string, parts []serverPart) ([]apitypes.EnterpriseServer, error) {
	rows, err := db.Query(ctx, t.body("NULL", t.where(), " ORDER BY "+by+", x.id"), t.args(audit.System.Viewer))
	if err != nil {
		return nil, err
	}
	var all []apitypes.EnterpriseServer
	var raw []byte
	_, err = pgx.ForEachRow(rows, []any{&raw, nil, nil}, func() error {
		x, err := t.read(audit.System.Viewer, raw)
		if err == nil {
			all = append(all, *x)
		}
		return err
	})
	putEntries(pointers(all), parts)
	return all, err
}

// serverPart is a row of server_part: as the form shows it, and as the rule takes it.
type serverPart struct {
	entry apitypes.ServerEntry
	rule  servers.Entry
	shown bool
}

func serverParts(ctx context.Context, db querier, where string, args ...any) ([]serverPart, error) {
	rows, err := db.Query(ctx, "SELECT server_id, range, protocol, ports, public, public_address, coalesce(public_port, 0), source, held, shown, valid FROM server_part WHERE NOT isempty(valid) AND "+where, args...)
	if err != nil {
		return nil, err
	}
	var p serverPart
	var protocol int16
	var ports pgtype.Multirange[pgtype.Range[pgtype.Int4]]
	var outside *netip.Addr
	var valid pgtype.Range[pgtype.Timestamptz]
	var list []serverPart
	_, err = pgx.ForEachRow(rows, []any{&p.rule.Server, &p.rule.Range, &protocol, &ports, (*string)(&p.entry.Public), &outside, &p.entry.PublicPort, &p.entry.Source, &p.rule.Own, &p.shown, &valid}, func() error {
		x := p
		x.rule.Protocol, x.rule.Public, x.rule.From, x.rule.To = uint8(protocol), p.entry.Public != "no", bound(valid.Lower, valid.LowerType), bound(valid.Upper, valid.UpperType)
		for _, r := range ports {
			x.rule.Ports = append(x.rule.Ports, servers.PortRange{From: uint16(r.Lower.Int32), To: uint16(r.Upper.Int32 - 1)})
			x.entry.Ports = append(x.entry.Ports, apitypes.PortSpan{From: int64(r.Lower.Int32), To: int64(r.Upper.Int32 - 1)})
		}
		if x.entry.Protocol, x.entry.Range = int64(protocol), rangeText(x.rule.Range); outside != nil {
			x.entry.PublicAddress = outside.String()
		}
		x.entry.Tags = map[string]string{}
		list = append(list, x)
		return nil
	})
	return list, err
}

// putEntries gives each server its entries of now, in their order.
func putEntries(list []*apitypes.EnterpriseServer, parts []serverPart) {
	at := make(map[int64]*apitypes.EnterpriseServer, len(list))
	for _, x := range list {
		at[x.Id] = x
	}
	for _, p := range parts {
		if x := at[int64(p.rule.Server)]; x != nil && p.shown {
			x.Entries = append(x.Entries, p.entry)
		}
	}
	order := func(a, b apitypes.ServerEntry) int { return inPlace(Typed(a), Typed(b)) }
	for _, x := range list {
		slices.SortStableFunc(x.Entries, order)
		// One public address stands there twice when it ended with the server, and an import brought it again.
		x.Entries = slices.CompactFunc(x.Entries, func(a, b apitypes.ServerEntry) bool { return order(a, b) == 0 })
	}
}

// bound gives the moment of a bound in ms, and 0 for none. A flow has whole milliseconds: one that begins within a millisecond comes after it.
func bound(t pgtype.Timestamptz, kind pgtype.BoundType) int64 {
	if kind == pgtype.Unbounded || !t.Valid {
		return 0
	}
	return int64(math.Ceil(float64(t.Time.UnixMicro()) / 1000))
}

// ServersCounted notes that the stored days are counted from since on, by the servers of a table. It sets counted_since of each server in the table
// that has none yet, and of one that has no entry. A server that came while flo counted is not in the table: it stays "not counted" until the next
// count, or its days before that would show as zero.
func (s *Store) ServersCounted(ctx context.Context, by *servers.Table, since time.Time) error {
	ids := []int64{}
	for _, id := range by.Servers() {
		ids = append(ids, int64(id))
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := lock(ctx, tx); err != nil { // as every change of a server
			return err
		}
		_, err := tx.Exec(ctx, "UPDATE server s SET counted_since = $2 WHERE counted_since IS NULL AND (id = ANY($1) OR NOT EXISTS (SELECT FROM server_part p WHERE p.server_id = s.id))", ids, since)
		return err
	})
}

// ServersCountedFrom moves counted_since of each counted server on to since: some traffic before it was never counted, and its flow records are gone.
func (s *Store) ServersCountedFrom(ctx context.Context, since time.Time) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := lock(ctx, tx); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "UPDATE server SET counted_since = $1 WHERE counted_since < $1", since)
		return err
	})
}
