package servercount

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/chstore"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/jobs/rebuild"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/servers"
	"github.com/robert-patrick-texas/flo/internal/spread"
	"github.com/robert-patrick-texas/flo/internal/tally"
)

// The jobs that count all stored days again by the rule of the moment in which they begin. Tick makes them.
const (
	Kind        = "count-servers"
	KindPairs   = "count-pairs"
	KindTunnels = "count-tunnels"
)

// kind is one of the things that are counted.
type kind struct {
	what         tally.What
	job          string
	fine, byHour string // its tables. byHour "": the fine one goes by the hour, and there is no other
	keys         string // the columns of both tables, but for the time, the amounts and the batch
	words        string // what is counted, for a person
	options      string // that make its tables smaller
	least        uint64 // how much space one of its days needs beside its own size

	// rule gives the one of now. nil: a person has turned the kind off.
	rule func(context.Context) (*rule, error)
	// since notes that the stored days are counted by a rule from a moment on. first: they never were before.
	since func(ctx context.Context, db *chpool.Pool, by *rule, since time.Time, first bool) error
	// later notes that some traffic before a moment was never counted, and never will be.
	later func(ctx context.Context, db *chpool.Pool, since time.Time) error
	// wants leaves out days that would go again at once. nil: it wants all
	wants func(context.Context, *chpool.Pool, []rebuild.Day) ([]rebuild.Day, error)
	// enough says before a day of the job that there is no room for it and each older one, and never will be. first: the stored days were never
	// counted, so flo can say that the table begins later. nil: never
	enough func(ctx context.Context, db *chpool.Pool, d rebuild.Day, first bool) (bool, error)

	running *rule // by which its job counts now, with the lock batches. New batches follow it too: else some would stay by others when a change is taken back
	noted   bool  // since was called for the rule of now. With the lock batches
}

// rule says which rows the records give.
type rule struct {
	number uint64 // stands for the rule: another number is another rule
	none   bool   // no record gives a row, so none needs to be read
	mark   model.Mark
	where  string // of the records with that mark, these only. "": all
	facts  bool   // it needs what flo knows of both ends too
	empty  func(begin, end int64) sum
	done   string         // what is counted, for the end of the job
	table  *servers.Table // for the settings. nil: it is no rule of servers
}

// sum adds up the rows of some records. One goroutine works with it.
type sum interface {
	add(r *records, i int)
	Len() int
	pieces(collector uint16, batch uint64) []chstore.Piece // for the fine table
	// together gives the rows of all sums for each table of the kind, without a key that stands twice, and the start of the oldest one. They are
	// empty after that.
	together(all []sum, collector uint16, batch uint64) (tables [][]chstore.Piece, oldest uint32)
}

// adder is the sum for one form of a row.
type adder[K comparable] struct {
	*spread.Sum[K]
	k    *kind
	give func(r *records, i int)
	cut  func(table string, rows []spread.Row[K], collector uint16, batch uint64) []chstore.Piece
	at   func(*K) uint32
}

func (a *adder[K]) add(r *records, i int) { a.give(r, i) }

func (a *adder[K]) pieces(collector uint16, batch uint64) []chstore.Piece {
	return a.cut(a.k.fine, a.Rows(), collector, batch)
}

func (a *adder[K]) together(all []sum, collector uint16, batch uint64) (tables [][]chstore.Piece, oldest uint32) {
	sums := make([]*spread.Sum[K], len(all))
	for i := range all {
		sums[i] = all[i].(*adder[K]).Sum
	}
	fine, byHour := spread.Together(a.k.byHour != "", sums...)
	if len(fine) == 0 {
		return nil, 0
	}
	oldest = a.at(&fine[0].Key)
	for i := range fine {
		oldest = min(oldest, a.at(&fine[i].Key))
	}
	tables = [][]chstore.Piece{a.cut(a.k.fine, fine, collector, batch)}
	if a.k.byHour != "" {
		tables = append(tables, a.cut(a.k.byHour, byHour, collector, batch))
	}
	return tables, oldest
}

// kindsOf gives those that a Counter counts.
func kindsOf(o *Options) []*kind {
	all := []*kind{ofServers(o), ofPairs(o), ofTunnels(o)}
	for _, k := range all {
		k.least = 256 << 20 // for a day that has no rows yet
	}
	return all
}

func ofServers(o *Options) *kind {
	k := &kind{what: tally.Servers, job: Kind, fine: "server_5m", byHour: "server_1h", words: "servers", options: "retention.minute_days, retention.hour_days",
		keys: "server, direction, site, far_server, far_site, category, initiator, collector"}
	k.rule = func(ctx context.Context) (*rule, error) {
		t, _, err := o.Servers.Servers(ctx)
		if err != nil {
			return nil, err
		}
		return &rule{number: t.Mark(), none: len(t.Servers()) == 0, mark: model.Counted, table: t, done: format.Plural(len(t.Servers()), "server"), empty: func(begin, end int64) sum {
			s := spread.NewServers(begin, end)
			return &adder[spread.Server]{Sum: s.Sum, k: k, cut: chstore.ServerPieces, at: func(r *spread.Server) uint32 { return r.Time }, give: func(r *records, i int) {
				at, protocol := r.from[i], r.protocol[i]
				s.Add(at, r.to[i], r.amount(i), spread.Ends{
					SrcServer: t.Find(netip.AddrFrom16(r.src.addr[i]), protocol, r.src.port[i], at), DstServer: t.Find(netip.AddrFrom16(r.dst.addr[i]), protocol, r.dst.port[i], at),
					SrcSite: r.src.site[i], DstSite: r.dst.site[i], Category: r.category[i], Initiator: model.Initiator(r.initiator[i])})
			}}
		}}, nil
	}
	k.since = func(ctx context.Context, _ *chpool.Pool, by *rule, since time.Time, _ bool) error {
		return o.Servers.ServersCounted(ctx, by.table, since)
	}
	k.later = func(ctx context.Context, _ *chpool.Pool, since time.Time) error {
		return o.Servers.ServersCountedFrom(ctx, since)
	}
	return k
}

func ofPairs(o *Options) *kind {
	k := &kind{what: tally.Pairs, job: KindPairs, fine: "host_pair_1h", words: "Host pairs", options: "retention.pair_days"}
	by := &rule{number: 1, mark: model.Counted, facts: true, done: "Host pairs", empty: func(begin, end int64) sum {
		s := spread.NewPairs(begin, end)
		return &adder[spread.Pair]{Sum: s.Sum, k: k, cut: chstore.PairPieces, at: func(r *spread.Pair) uint32 { return r.Time }, give: func(r *records, i int) {
			s.Add(r.from[i], r.to[i], r.amount(i), r.src.pairEnd(i), r.dst.pairEnd(i), r.category[i], model.Initiator(r.initiator[i]))
		}}
	}}
	k.rule = func(context.Context) (*rule, error) {
		if o.Keep().Pairs == 0 {
			return nil, nil
		}
		return by, nil
	}
	k.wants = func(ctx context.Context, db *chpool.Pool, list []rebuild.Day) ([]rebuild.Day, error) {
		return pairDays(ctx, db, o.Keep(), o.Clock.Now(), list)
	}
	k.enough = func(ctx context.Context, db *chpool.Pool, d rebuild.Day, first bool) (bool, error) {
		if o.Keep().Pairs == 0 {
			return true, nil
		}
		full, err := o.Keep().PairsFull(ctx, db, o.Clock.Now(), d.From)
		if full || err != nil || !first {
			return full, err
		}
		parts, times := k.copied(d)
		need, free, err := rebuild.Space(ctx, db, parts, times, k.least)
		return free < need, err
	}
	return k.byItself()
}

// pairDays leaves out the days of Host pairs that flod would remove at once, as they are too old, and those that no page reads: the table begins after them,
// because a day went early or was never counted.
func pairDays(ctx context.Context, db *chpool.Pool, keep chstore.Keep, now time.Time, list []rebuild.Day) ([]rebuild.Day, error) {
	begins, err := chdb.Number(ctx, db, fmt.Sprintf("SELECT toUInt64(toUnixTimestamp(max(until))) AS n FROM removed_part WHERE table = 'host_pair_1h' AND until <= %d", now.Add(24*time.Hour).Unix()))
	return slices.DeleteFunc(slices.Clone(list), func(d rebuild.Day) bool {
		return !d.From.Truncate(24*time.Hour).AddDate(0, 0, 1+keep.Pairs).After(now) || d.To.Unix() <= int64(begins)
	}), err
}

func ofTunnels(o *Options) *kind {
	k := &kind{what: tally.Tunnels, job: KindTunnels, fine: "tunnel_5m", byHour: "tunnel_1h", words: "tunnels", options: "retention.minute_days, retention.hour_days",
		keys: "tunnel, direction, wrap, ip_version, collector"}
	k.rule = func(ctx context.Context) (*rule, error) {
		t, err := o.Tunnels(ctx)
		if err != nil {
			return nil, fmt.Errorf("flo cannot count the tunnels: %w", err)
		}
		gateways := t.Gateways()
		return &rule{number: t.Mark(), none: len(gateways) == 0, mark: model.Outside, where: ofGateways(gateways), done: "VPN and partners", empty: func(begin, end int64) sum {
			s := spread.NewTunnels(begin, end)
			return &adder[spread.Tunnel]{Sum: s.Sum, k: k, cut: chstore.TunnelPieces, at: func(r *spread.Tunnel) uint32 { return r.Time }, give: func(r *records, i int) {
				src, dst := netip.AddrFrom16(r.src.addr[i]), netip.AddrFrom16(r.dst.addr[i])
				tunnel, in, wrap := t.Find(src, dst, r.protocol[i], r.src.port[i], r.dst.port[i])
				if tunnel == 0 {
					return
				}
				row := spread.Tunnel{Tunnel: tunnel, Direction: model.Out, Wrap: uint8(wrap), IPVersion: 6}
				if in {
					row.Direction = model.In
				}
				if src.Is4In6() {
					row.IPVersion = 4
				}
				s.Add(r.from[i], r.to[i], r.amount(i), row)
			}}
		}}, nil
	}
	return k.byItself()
}

// byItself is for a kind of which the settings know nothing: the flow database says from when on its tables have everything.
func (k *kind) byItself() *kind {
	k.noted = true
	k.later = func(ctx context.Context, db *chpool.Pool, since time.Time) error {
		err := chstore.Begins(ctx, db, k.fine, since)
		if err == nil && k.byHour != "" {
			err = chstore.Begins(ctx, db, k.byHour, since)
		}
		return err
	}
	k.since = func(ctx context.Context, db *chpool.Pool, _ *rule, since time.Time, first bool) error {
		if !first {
			return nil // older days stay as they were counted
		}
		return k.later(ctx, db, since)
	}
	return k
}

// mostGateways is how many addresses a question names. ClickHouse takes no question of more than 256 KB.
const mostGateways = 1000

// ofGateways is the condition for the records with one of these addresses. It holds nothing that a person typed as text. "": there are too many, so all
// records outside the firewall are read, and Find leaves out the others.
func ofGateways(list []netip.Addr) string {
	if len(list) > mostGateways {
		return ""
	}
	var each []string
	for _, a := range list {
		each = append(each, "toIPv6('"+netip.AddrFrom16(a.As16()).String()+"')")
	}
	all := strings.Join(each, ", ")
	return "(src_addr IN (" + all + ") OR dst_addr IN (" + all + "))"
}
