package chores

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"
	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/jobs"
	"github.com/robert-patrick-texas/flo/internal/ranges"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

const (
	namesJob   = "host-names"
	namesEvery = 10 * time.Minute
	seenIn     = time.Hour      // hosts with traffic in this time get a name
	noneKept   = 24 * time.Hour // flo asks again after this time where there was no name, or after worker.names_kept when that is shorter
	mostHosts  = 200_000        // that one run looks at
	mostNames  = 5000           // and asks for: the others wait for the next one
	askAtOnce  = 20
	askTime    = time.Second   // for the one question about a host
	giveUp     = 400           // questions in a row without any answer: 20 seconds
	failedKept = 2 * time.Hour // a host that gets no name because its server fails is not asked for so long: others get their turn
)

// names looks up the hosts with traffic in the last hour. It never asks about an address outside the enterprise: its owner could see that
// somebody here looks at it.
func (c *Chores) names(ctx context.Context, _ []byte, progress func(float64)) (any, error) {
	if !c.o.ByName() {
		return jobs.Result{Summary: "The option worker.reverse_dns is off."}, nil
	}
	hosts, err := c.active(ctx)
	if err != nil {
		return nil, err
	}
	if hosts, err = c.unknown(ctx, hosts); err != nil {
		return nil, err
	}
	left := max(0, len(hosts)-mostNames)
	hosts = hosts[:len(hosts)-left]
	named, silent, failed := 0, 0, 0
	for some := range slices.Chunk(hosts, askAtOnce) {
		if some, err = c.unknown(ctx, some); err != nil { // somebody can give a host its name while this runs
			return nil, err
		}
		found, unanswered := c.askAll(ctx, some)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		for _, a := range some {
			if _, there := found[a]; !there {
				failed++
				c.failed[a] = c.o.Clock.Now()
			}
		}
		if silent += unanswered; unanswered < len(some) {
			silent = 0
		}
		if silent >= giveUp {
			return nil, fmt.Errorf("the name servers gave no answer for %d hosts in a row, such as %s. Look at worker.dns_servers and at the servers of that reverse zone, or turn worker.reverse_dns off", silent, some[0])
		}
		if err := c.keep(ctx, found); err != nil {
			return nil, err
		}
		for _, name := range found {
			if name != "" {
				named++
			}
		}
		progress(float64(named) / float64(len(hosts)))
	}
	text := fmt.Sprintf("%d of %d hosts have a name.", named, len(hosts))
	if failed > 0 {
		text += fmt.Sprintf(" For %d the name servers failed: flo asks again in %d hours.", failed, int(failedKept.Hours()))
	}
	if left > 0 {
		text += fmt.Sprintf(" %d more wait for the next run.", left)
	}
	return jobs.Result{Summary: text}, nil
}

// active gives the enterprise hosts with traffic, those with the most first. The table has no other ones, and the settings of now are asked
// once more: a range may be outside since then.
func (c *Chores) active(ctx context.Context) (out []netip.Addr, err error) {
	db, err := c.o.Flows(ctx)
	if err != nil {
		return nil, err
	}
	table := ranges.TableOf(c.o.Store.Current())
	var host proto.ColIPv6
	sql := fmt.Sprintf("SELECT host FROM host_5m WHERE time >= %d GROUP BY host ORDER BY sum(bytes) DESC, host LIMIT %d", c.o.Clock.Now().Add(-seenIn).Unix(), mostHosts)
	err = db.Do(ctx, ch.Query{Body: sql, Result: proto.Results{{Name: "host", Data: &host}}, OnResult: func(context.Context, proto.Block) error {
		for _, h := range host {
			if a := h.ToIP().Unmap(); table.Find(a).Scope.Enterprise() {
				out = append(out, a)
			}
		}
		return nil
	}})
	return out, err
}

// unknown leaves out the hosts with a given name, because it wins, those whose name is still fresh, and those whose server failed a short time ago.
// The ones that wait the longest come first, and before them those that flo never asked about: so each host gets its turn, also when more are due
// than one run asks for.
func (c *Chores) unknown(ctx context.Context, hosts []netip.Addr) ([]netip.Addr, error) {
	kept := c.o.Kept()
	rows, err := c.o.DB.Query(ctx, `SELECT address, true, now() FROM given_name WHERE address = ANY($1::inet[]) UNION ALL
		SELECT address, looked_up_at > $2::timestamptz - CASE WHEN name IS NULL THEN $3::interval ELSE $4::interval END, looked_up_at FROM host_name WHERE address = ANY($1::inet[])`, hosts, c.o.Clock.Now(), min(noneKept, kept), kept)
	if err != nil {
		return nil, err
	}
	known, asked := map[netip.Addr]bool{}, map[netip.Addr]time.Time{}
	var a netip.Addr
	var good bool
	var at time.Time
	if _, err := pgx.ForEachRow(rows, []any{&a, &good, &at}, func() error { known[a], asked[a] = known[a] || good, at; return nil }); err != nil {
		return nil, err
	}
	maps.DeleteFunc(c.failed, func(_ netip.Addr, at time.Time) bool { return !at.Add(failedKept).After(c.o.Clock.Now()) })
	hosts = slices.DeleteFunc(hosts, func(a netip.Addr) bool { _, failed := c.failed[a]; return failed || known[a] })
	slices.SortStableFunc(hosts, func(a, b netip.Addr) int { return asked[a].Compare(asked[b]) })
	return hosts, nil
}

// askAll asks for some hosts at the same time. A host without a name is found too, with an empty one. silent counts those that no
// server answered for. A server that says that it cannot tell did answer.
func (c *Chores) askAll(ctx context.Context, some []netip.Addr) (found map[netip.Addr]string, silent int) {
	found = map[netip.Addr]string{}
	var mu sync.Mutex
	var all sync.WaitGroup
	for _, a := range some {
		all.Go(func() {
			one, stop := context.WithTimeout(ctx, askTime)
			defer stop()
			names, err := c.o.lookup(one, a)
			missing, isDNS := errors.AsType[*net.DNSError](err)
			mu.Lock()
			defer mu.Unlock()
			if err != nil && !(isDNS && missing.IsNotFound) {
				if !isDNS || missing.Err != cannotTell {
					silent++
				}
				return
			}
			found[a] = hostName(names)
		})
	}
	all.Wait()
	return found, silent
}

// cannotTell is what package net says when a server answers with SERVFAIL, such as for a zone whose own servers are gone.
const cannotTell = "server misbehaving"

// ask is one question to one name server: those of the options in turn, or the first of this server. Package net would go on to the next
// server, ask each one twice, and repeat a long answer over TCP. So it gets one connection, and no second one.
func (c *Chores) ask(ctx context.Context, a netip.Addr) ([]string, error) {
	asked, answered := false, false
	r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, to string) (net.Conn, error) {
		if asked {
			return nil, errors.New("flo asks once")
		}
		asked = true
		if servers := c.o.Servers(); len(servers) > 0 {
			to = servers[int(c.turn.Add(1)-1)%len(servers)]
		}
		conn, err := new(net.Dialer).DialContext(ctx, network, to)
		if udp, ok := conn.(*net.UDPConn); ok {
			conn = ear{udp, &answered}
		}
		return conn, err
	}}
	names, err := r.LookupAddr(ctx, a.String())
	if wrong, ok := errors.AsType[*net.DNSError](err); ok && answered && !wrong.IsNotFound {
		wrong.Err = cannotTell // package net says why it could not ask again
	}
	return names, err
}

// ear notes that something came back. Package net tells UDP from TCP by the methods of the connection, so it has them all.
type ear struct {
	*net.UDPConn
	answered *bool
}

func (e ear) Read(p []byte) (int, error) {
	n, err := e.UDPConn.Read(p)
	*e.answered = *e.answered || err == nil
	return n, err
}

// hostName takes one name of an address. What is no name of a host is none.
func hostName(names []string) string {
	var good []string
	for _, n := range names {
		if n, ok := settings.HostName(n); ok {
			good = append(good, n)
		}
	}
	if len(good) == 0 {
		return ""
	}
	return slices.Min(good)
}

func (c *Chores) keep(ctx context.Context, found map[netip.Addr]string) error {
	var addresses []netip.Addr
	var names []string
	for a, n := range found {
		addresses, names = append(addresses, a), append(names, n)
	}
	_, err := c.o.DB.Exec(ctx, `INSERT INTO host_name (address, name, looked_up_at) SELECT a, nullif(n, ''), $3 FROM unnest($1::inet[], $2::text[]) q (a, n)
		ON CONFLICT (address) DO UPDATE SET name = EXCLUDED.name, looked_up_at = EXCLUDED.looked_up_at`, addresses, names, c.o.Clock.Now())
	return err
}
