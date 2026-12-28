package query

import (
	"context"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// door stands between the queries and the database. It can cut every connection, and let nothing through.
type door struct {
	net.Listener
	mu     sync.Mutex
	conns  []net.Conn
	closed atomic.Bool // nothing passes
}

func newDoor(t *testing.T, target string) *door {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	d := &door{Listener: l}
	t.Cleanup(func() { _ = l.Close(); d.cut() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			server, err := net.Dial("tcp", target)
			if err != nil {
				_ = c.Close()
				continue
			}
			d.mu.Lock()
			d.conns = append(d.conns, c, server)
			d.mu.Unlock()
			go d.pass(server, c)
			go d.pass(c, server)
		}
	}()
	return d
}

func (d *door) pass(to io.Writer, from io.Reader) {
	b := make([]byte, 1<<16)
	for {
		n, err := from.Read(b)
		if d.closed.Load() && err == nil {
			continue
		}
		if _, failed := to.Write(b[:n]); err != nil || failed != nil {
			return
		}
	}
}

func (d *door) cut() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, c := range d.conns {
		_ = c.Close()
	}
	d.conns = nil
}

// TestTheDatabaseComesBack: a restart of the database leaves dead connections in the pool, and no question fails for them.
// While the database hangs, the answer says so, and does not blame the period.
func TestTheDatabaseComesBack(t *testing.T) {
	t.Parallel()
	testdb.EmptyClickHouse(t) // or it skips the test
	d := newDoor(t, os.Getenv("FLO_TEST_CLICKHOUSE"))
	const conns = 5
	p, err := chpool.New(t.Context(), chpool.Options{ClientOptions: ch.Options{Address: d.Addr().String()}, MaxConns: conns})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	q := querier(p, settings())
	fill := func() {
		var held []*chpool.Client
		for range conns {
			c, err := p.Acquire(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			held = append(held, c)
		}
		for _, c := range held {
			c.Release()
		}
	}
	one := func(ctx context.Context, sql string) error {
		var n proto.ColUInt8
		return problemOf(ctx, q.ask(ctx, "SELECT "+sql, &args{}, proto.Results{{Name: "n", Data: &n}}, func(int) error { return nil }))
	}
	fill()
	d.cut()
	for i := range conns + 1 {
		if err := one(t.Context(), "toUInt8(1) AS n"); err != nil {
			t.Errorf("question %d after the restart: %v", i, err)
		}
	}
	d.closed.Store(true)
	ctx, stop := context.WithTimeout(t.Context(), 1500*time.Millisecond)
	defer stop()
	err = one(ctx, "toUInt8(1) AS n")
	d.closed.Store(false)
	if problem(err).Code != "database_away" {
		t.Errorf("the database hangs: %v", err)
	}
	ctx, stop = context.WithTimeout(t.Context(), 1500*time.Millisecond)
	defer stop()
	if err := one(ctx, "sleepEachRow(1) AS n FROM numbers(3) SETTINGS max_block_size = 1"); problem(err).Code != "too_slow" {
		t.Errorf("the database works on: %v", err)
	}
}

// TestAMadeUpCursor: no list of flo goes on for ever.
func TestAMadeUpCursor(t *testing.T) {
	for text, good := range map[string]bool{"0.9223372036854775807.0.0.0": false, "-9223372036854775808.5.0.0.0": false, "1798300000000.1798303600000.1798303500000.77.1": true} {
		if _, err := readMark(text); (err == nil) != good {
			t.Errorf("%s: %v", text, err)
		}
	}
}

// TestWhyAFirewallRecordIsKept: the rule of the peer router holds for the role firewall too.
func TestWhyAFirewallRecordIsKept(t *testing.T) {
	for scope, want := range map[model.Scope]string{model.ScopeInternet: "Its next hop is another router", model.ScopePrivate: "its source is inside"} {
		f := model.Flow{SrcFacts: model.Facts{Scope: scope}, InRole: model.RoleFirewall, Mark: model.Kept}
		if got := newIndex(settings()).whyMark(&f); !strings.Contains(got, want) {
			t.Errorf("a source that is %s: %s", scope, got)
		}
	}
	if !strings.Contains(countsWords[model.RoleFirewall], "next hop") {
		t.Error("the words of the interface leave out the peer router")
	}
}

// TestAnIndexChangesInsideASecond: the collector knows the time to the ms, and the pages name the same interface.
func TestAnIndexChangesInsideASecond(t *testing.T) {
	p, s := database(t), settings()
	change := at(13, 0).Add(500 * time.Millisecond)
	old, next := &s.Interfaces[0], &s.Interfaces[1]
	old.Indexes = []model.IndexPeriod{{Index: 7, From: begin, To: &change}}
	next.Indexes = []model.IndexPeriod{{Index: 7, From: change}}
	x := between(s, "198.18.1.10", "198.18.200.5", at(12, 58), 1000)
	var list []model.Flow
	for _, ms := range []int64{200, 700} {
		f := x.flows()[0]
		f.InIf, f.OutIf, f.Exported = 7, 9, at(13, 0).UnixMilli()+ms
		f.Received = f.Exported
		list = append(list, f)
	}
	store(t, p, list)
	healthy(t, p, at(8, 0), at(15, 0), nil)
	for ms, want := range map[int64]*model.Interface{200: old, 499: old, 500: next, 700: next} {
		if got := newIndex(s).interfaceAt(r01, 7, at(13, 0).UnixMilli()+ms); got == nil || got.ID != want.ID {
			t.Errorf("at %d ms: %+v", ms, got)
		}
	}
	for _, x := range []*model.Interface{old, next} {
		a := ask(t, querier(p, s), model.Query{View: "interface", Kind: "total", Selection: []model.Term{is("interface", itoa(x.ID)), is("protocol", "6")}, Time: lastHours(6)})
		if both(a.Total) != [2]uint64{1000, 0} {
			t.Errorf("%s: %v", x.Name, both(a.Total))
		}
	}
}

// TestNotesNameTheYear: what expired in another year says which.
func TestNotesNameTheYear(t *testing.T) {
	q := &question{ix: newIndex(settings()), family: sitePairs, zone: time.UTC}
	old := time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC)
	for to, want := range map[time.Time]string{now: "since December 1, 2025, 00:00.", old.AddDate(0, 0, 20): "since December 1, 00:00."} {
		p := q.plan(&kept{since: map[string]int64{"site_pair_1h": old.UnixMilli()}}, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), to)
		if notes := strings.Join(p.notes, " "); !strings.Contains(notes, want) {
			t.Errorf("up to %v: %q", to, notes)
		}
	}
}
