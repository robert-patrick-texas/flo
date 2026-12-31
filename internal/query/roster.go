package query

import (
	"context"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/servers"
)

// roster has the enterprise servers in force, for one question. The settings of index do not have them: a server changes without a new version.
//
// The memory of answers needs no number of them. Its key is the SQL with its values, and a server is in that with its addresses. Its name is
// added later. What flo-worker counted is a part of the tables.
type roster struct {
	number uint64
	table  *servers.Table
	list   []servers.Server // in the order of their names
	by     map[uint32]*servers.Server
	mark   func() uint64 // of the table. It takes a while with many servers, and so does all
	all    func() map[uint32][]servers.Piece
}

// roster reads them from the settings database, or gives those of the question before when nothing changed.
func (q *Querier) roster(ctx context.Context) (*roster, error) {
	r := &roster{table: new(servers.Table), by: map[uint32]*servers.Server{}, mark: func() uint64 { return 0 }, all: func() map[uint32][]servers.Piece { return nil }}
	if q.o.Directory == nil {
		return r, nil
	}
	table, number, err := q.o.Directory.Servers(ctx) // before the names: contract of model.Directory
	if err != nil {
		return nil, err
	}
	if known := q.servers.Load(); known != nil && known.number == number && known.table == table {
		return known, nil
	}
	list, err := q.o.Directory.ServerNames(ctx)
	if err != nil {
		return nil, err
	}
	r.number, r.table, r.list, r.mark = number, table, list, sync.OnceValue(table.Mark)
	for i := range list {
		r.by[list[i].Number] = &list[i]
	}
	r.all = sync.OnceValue(func() map[uint32][]servers.Piece {
		all := map[uint32][]servers.Piece{}
		for _, id := range table.Servers() {
			all[id] = table.Pieces(id)
		}
		return all
	})
	q.servers.Store(r)
	return r, nil
}

// with gives the same lookups with the servers of a question.
func (ix *index) with(r *roster) *index {
	x := *ix
	x.servers = r
	return &x
}

func (ix *index) server(id uint32) *servers.Server {
	if ix.servers == nil {
		return nil
	}
	return ix.servers.by[id]
}

// serverAt names the server that has an address now, whatever the port. The zero Ref: none.
func (r *roster) serverAt(a netip.Addr, now time.Time) (ref apitypes.Ref) {
	if s := r.by[r.table.Holding(a, now.UnixMilli())]; s != nil {
		ref = apitypes.Ref{Kind: "server", Id: itoa(s.Number), Name: s.Name}
	}
	return ref
}

// Servers gives the entries of the enterprise servers in force, and the name of each one.
func (q *Querier) Servers(ctx context.Context) (*servers.Table, []servers.Server, error) {
	r, err := q.roster(ctx)
	if err != nil {
		return nil, nil, err
	}
	return r.table, r.list, nil
}

// ServerPieces gives the rule of every enterprise server in force as conditions, by its number, and the name of each one. Nobody may change them.
func (q *Querier) ServerPieces(ctx context.Context) (map[uint32][]servers.Piece, []servers.Server, error) {
	r, err := q.roster(ctx)
	if err != nil {
		return nil, nil, err
	}
	return r.all(), r.list, nil
}

// maxPieces is how many conditions the servers of one question may have. The same condition with other addresses is one for the database, but
// thousands of different ones make a statement that it refuses.
const maxPieces = 1000

// piecesOf gives the entries of some servers, and how many conditions they are.
func (r *roster) piecesOf(ids []uint32) (list []servers.Piece, n int) {
	for _, id := range ids {
		for _, p := range r.table.Pieces(id) {
			list, n = append(list, p), n+1+len(p.Not)
		}
	}
	return list, n
}

// conditionsOf is how many conditions a piece needs where single addresses are looked up in a table: see aimed.
func conditionsOf(p *servers.Piece) int {
	if p.Range.IsSingleIP() {
		return 0
	}
	return 1 + len(p.Not)
}

var tooWide = apitypes.NotPossible("The servers in this question have more than "+strconv.Itoa(maxPieces)+" addresses and exceptions together, which is too many for the flow records.",
	"Select fewer servers. For a server with a large range, select one address or a smaller range.")

// atServer is the condition that an end of a record belongs to a server, by the pieces of internal/servers. It stands in a SELECT once, and here
// is its name.
func (b *builder) atServer(pieces []servers.Piece, side string) string {
	var alike []servers.Entry
	less := map[string][]servers.Entry{} // by what is not in them
	for _, p := range pieces {
		if len(p.Not) == 0 {
			alike = append(alike, p.Entry)
			continue
		}
		except := b.entries(p.Not, side)
		less[except] = append(less[except], p.Entry)
	}
	any := []string{b.entries(alike, side)}
	for _, except := range slices.Sorted(maps.Keys(less)) {
		any = append(any, and(b.entries(less[except], side), not(except)))
	}
	all := or(any...)
	if all == "" {
		return "0" // it has no entry
	}
	i := slices.Index(b.named, all)
	if i < 0 {
		i, b.named = len(b.named), append(b.named, all)
	}
	return "c_at" + itoa(i)
}

// names are the conditions of the SELECT that have one, for its WITH.
func (b *builder) names() (out []string) {
	for i, c := range b.named {
		out = append(out, "("+c+") AS c_at"+itoa(i))
	}
	return out
}

// fewPorts is how many ports of an address flo writes one by one.
const fewPorts = 128

// portsOf gives the ports of an entry for one address when they are few, or nil.
func portsOf(e *servers.Entry) (out []uint16) {
	if !e.Range.IsSingleIP() {
		return nil
	}
	for _, p := range e.Ports {
		if len(out)+int(p.To-p.From) >= fewPorts {
			return nil
		}
		for port := int(p.From); port <= int(p.To); port++ {
			out = append(out, uint16(port))
		}
	}
	return out
}

func differentPorts(list []servers.Entry) bool {
	return slices.ContainsFunc(list, func(e servers.Entry) bool {
		return e.Protocol != list[0].Protocol || !slices.Equal(e.Ports, list[0].Ports)
	})
}

// entries is true for an end that fits one of some entries. The database looks up all addresses with few ports at once, so they are one condition.
// Others that differ in nothing but their range share the rest of it. So do those that all have the same ports, as most servers: that is faster.
func (b *builder) entries(list []servers.Entry, side string) string {
	type group struct {
		hosts, exact []netip.Addr // exact: those with their ports
		nets         []netip.Prefix
		ports        []string
	}
	groups := map[string]*group{}
	apart := differentPorts(list)
	for i := range list {
		e := &list[i]
		var few []uint16
		if apart {
			few = portsOf(e)
		}
		var rest []string
		if len(few) == 0 {
			if e.Protocol != 0 {
				rest = append(rest, "protocol = "+b.a.number(int64(e.Protocol)))
			}
			rest = append(rest, b.ports(e.Ports, side+"_port"))
		}
		if e.From != 0 {
			rest = append(rest, "from_ms >= "+b.a.number(e.From))
		}
		if e.To != 0 {
			rest = append(rest, "from_ms < "+b.a.number(e.To))
		}
		key := and(rest...)
		g := groups[key]
		if g == nil {
			g = &group{}
			groups[key] = g
		}
		switch {
		case len(few) > 0:
			g.exact = append(g.exact, e.Range.Addr())
			for _, port := range few {
				g.ports = append(g.ports, "("+quote(mapped(e.Range.Addr()))+","+itoa(e.Protocol)+","+itoa(port)+")")
			}
		case e.Range.IsSingleIP():
			g.hosts = append(g.hosts, e.Range.Addr())
		default:
			g.nets = append(g.nets, e.Range)
		}
	}
	var any []string
	for _, key := range slices.Sorted(maps.Keys(groups)) {
		g, column := groups[key], side+"_addr"
		hosts, exact := "", ""
		if len(g.hosts) > 0 { // in this form the index of the addresses helps
			hosts = in(column, b.a.addresses(g.hosts))
		}
		if len(g.exact) > 0 {
			exact = and(in(column, b.a.addresses(g.exact)), in("("+column+", protocol, "+side+"_port)", b.a.array("Tuple(IPv6, UInt8, UInt16)", g.ports)))
		}
		any = append(any, and(or(hosts, exact, b.inPrefixes(column, g.nets)), key))
	}
	return or(any...)
}

func (b *builder) ports(list []servers.PortRange, column string) string {
	var one []uint32
	var any []string
	for _, p := range list {
		if p.From == p.To {
			one = append(one, uint32(p.From))
			continue
		}
		any = append(any, "("+column+" >= "+b.a.number(int64(p.From))+" AND "+column+" <= "+b.a.number(int64(p.To))+")")
	}
	if len(one) > 0 {
		any = append(any, in(column, b.a.ids(one)))
	}
	return or(any...)
}
