package api

import (
	"context"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/ClickHouse/ch-go/proto"
	"github.com/gaissmai/bart"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

// serverBook keeps what the lists of servers need beside the settings database.
type serverBook struct {
	mu     sync.Mutex
	tree   *rangeTree
	number uint64            // of the servers that daily and mark are about
	mark   uint64            // servers.Table.Mark
	daily  *kept[*serverDay] // see serverDay
}

// rangeTree finds the merged range around an address or a range, for one version of the settings.
type rangeTree struct {
	of   *model.Settings
	tree bart.Table[*model.Range]
}

func (b *serverBook) ranges(now *model.Settings) *rangeTree {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.tree == nil || b.tree.of != now {
		b.tree = &rangeTree{of: now}
		for i := range now.Ranges {
			if r := &now.Ranges[i]; r.Ended == nil {
				b.tree.tree.Insert(r.Prefix, r)
			}
		}
	}
	return b.tree
}

// around gives the smallest range that holds all of a prefix. nil: none.
func (t *rangeTree) around(p netip.Prefix) *model.Range {
	r, _ := t.tree.LookupPrefix(p)
	return r
}

// serverDay is the traffic of the past day by server. It ends where the counting ends: what is not counted yet would pass for no traffic.
type serverDay struct {
	at      map[serverSite]float64 // nil: no amount is known
	twice   map[serverPair]double
	marks   []uint64         // of the servers by which each collector was counted last. 0: never
	reached map[uint32]int64 // query.Querier.ServersReached. nil: not known
}

type serverSite struct{ server, site uint32 }

type serverPair struct{ server, site, far uint32 }

// double is what a server received from another one, or from itself, and so has a second row (contract/clickhouse/0505_servers.sql).
type double struct{ here, all float64 } // here: the other end is at the same site

// serverDay reads the day, or gives that of a moment ago. nil: not known. A change of a server makes a new one: one that was counted a moment ago has
// no traffic in the older one.
func (s *Server) serverDay(ctx context.Context) *serverDay {
	if !s.figures.ready(ctx) {
		return nil
	}
	table, number, err := s.Settings.Servers(ctx)
	if err != nil {
		s.figures.failed(err)
		return nil
	}
	b := &s.servers
	b.mu.Lock()
	if b.daily == nil || b.number != number {
		b.daily, b.number, b.mark = &kept[*serverDay]{keep: figuresKept}, number, table.Mark()
	}
	daily := b.daily
	b.mu.Unlock()
	day, err := daily.try(ctx, s.Now(), s.readServerDay)
	if err != nil {
		s.figures.failed(err)
		return nil
	}
	return day
}

func (s *Server) readServerDay(ctx context.Context) (*serverDay, error) {
	type row struct {
		Until int64
		Mark  uint64
	}
	counted, err := query.Small[row](ctx, s.Questions, "SELECT toUnixTimestamp(until) AS Until, servers AS Mark FROM server_counted FINAL", &query.Args{})
	if err == nil && len(counted) == 0 { // flo-worker makes this row when it finds a first flow record, and counts then
		counted, err = query.Small[row](ctx, s.Questions, "SELECT toInt64(0) AS Until, toUInt64(0) AS Mark FROM flow LIMIT 1", &query.Args{})
	}
	if err != nil || len(counted) == 0 {
		return nil, err
	}
	d := &serverDay{}
	until := unix(counted[0].Until)
	for _, x := range counted {
		d.marks = append(d.marks, x.Mark)
		if at := unix(x.Until); at.Before(until) {
			until = at
		}
	}
	from := until.Add(-day).Truncate(5 * time.Minute)
	if whole, err := s.wholeFrom(ctx, "server_5m"); err != nil || from.Before(whole) { // also while a collector was never counted
		return d, err
	}
	if all, err := s.readServerSums(ctx, d, from); err != nil {
		return nil, err
	} else if !all {
		s.Log.Warn("the servers show no amounts: too many of them talk to each other", "limit", maxServerSums)
		return &serverDay{marks: d.marks}, nil
	}
	if d.reached, err = s.Questions.ServersReached(ctx, own); err != nil { // the amounts are right all the same
		s.figures.failed(err)
		d.reached = nil
	}
	return d, nil
}

// maxServerSums is how many rows one question about servers gives: a server that talks to all others, such as a scanner, makes one for each. In memory
// they take about 60 MB. A network with more shows no figures by server.
const maxServerSums = 1_000_000

// readServerSums reads the sums of the day. false: there are too many.
func (s *Server) readServerSums(ctx context.Context, d *serverDay, from time.Time) (bool, error) {
	d.at, d.twice = map[serverSite]float64{}, map[serverPair]double{}
	var server, site, far proto.ColUInt32
	var here, all proto.ColUInt64
	place := func(i int) uint32 {
		if site.Row(i) < model.FirstNumber {
			return 0
		}
		return site.Row(i)
	}
	rows := 0
	read := func(what, where, by string, result proto.Results, each func(i int)) error {
		a := &query.Args{}
		rows = 0
		return s.Questions.Read(ctx, own, "SELECT "+what+" FROM server_5m WHERE time >= "+a.Moment(from)+where+" GROUP BY "+by+" LIMIT "+strconv.Itoa(maxServerSums+1), a, result, func(n int) error {
			rows += n
			for i := range n {
				each(i)
			}
			return nil
		})
	}
	sums := proto.Results{{Name: "server", Data: &server}, {Name: "site", Data: &site}, {Name: "b", Data: &all}}
	err := read("server, site, sum(bytes) AS b", "", "server, site", sums, func(i int) { d.at[serverSite{server.Row(i), place(i)}] += float64(all.Row(i)) })
	if err == nil && rows <= maxServerSums {
		in := " AND direction = " + strconv.Itoa(int(model.In)) + " AND far_server != 0"
		err = read("server, site, sum(bytes) AS b, far_server, sumIf(bytes, far_site = site) AS h", in, "server, site, far_server", append(sums, proto.ResultColumn{Name: "far_server", Data: &far}, proto.ResultColumn{Name: "h", Data: &here}), func(i int) {
			k := serverPair{server.Row(i), place(i), far.Row(i)}
			x := d.twice[k]
			d.twice[k] = double{x.here + float64(here.Row(i)), x.all + float64(all.Row(i))}
		})
	}
	return rows <= maxServerSums, err
}

// bySite adds up what the servers of each site sent and received there, and counts once what two of them exchange there. A site is missing when none of
// its servers is counted yet.
func (d *serverDay) bySite(at map[uint32][]*apitypes.EnterpriseServer) map[uint32]*float64 {
	if d == nil || d.at == nil {
		return nil
	}
	sums, in := map[uint32]*float64{}, map[serverSite]bool{}
	for site, list := range at {
		for _, x := range list {
			if x.CountedSince == nil {
				continue
			}
			if sums[site] == nil {
				sums[site] = new(float64)
			}
			k := serverSite{uint32(x.Id), site}
			in[k] = true
			*sums[site] += d.at[k]
		}
	}
	for k, x := range d.twice {
		if in[serverSite{k.server, k.site}] && in[serverSite{k.far, k.site}] {
			*sums[k.site] -= x.here
		}
	}
	return sums
}

// serverFigures adds what the flow database knows of servers. While it is away, that is null.
func (s *Server) serverFigures(ctx context.Context, list []apitypes.EnterpriseServer) error {
	d := s.serverDay(ctx)
	if d == nil {
		return nil
	}
	sums := map[uint32]float64{}
	for k, n := range d.at {
		sums[k.server] += n
	}
	for k, x := range d.twice {
		if k.server == k.far {
			sums[k.server] -= x.all
		}
	}
	counting := false
	s.servers.mu.Lock()
	for _, m := range d.marks {
		counting = counting || m != s.servers.mark
	}
	s.servers.mu.Unlock()
	for i := range list {
		x := &list[i]
		if x.Counting = counting; d.at != nil && x.CountedSince != nil {
			x.BytesDay = new(sums[uint32(x.Id)])
		}
		if n, known := d.reached[uint32(x.Id)]; known { // one that is not there is not counted yet, and that is not 0
			x.Reached = new(n)
		}
	}
	return nil
}
