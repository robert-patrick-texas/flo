package chstore

import (
	"context"
	"io"
	"math/rand/v2"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/spread/madeup"
)

func testClock(at time.Time) *model.TestClock {
	c := new(model.TestClock)
	c.Set(at)
	return c
}

func spoolOptions(dir string, dbs ...spool.Database) spool.Options {
	return spool.Options{Directory: dir, Collector: 1, Databases: dbs, Clock: testClock(midnight), Log: quiet(),
		Limits: func() spool.Limits { return spool.Limits{Bytes: 1 << 30, Records: 5_000, Wait: 100 * time.Millisecond} }}
}

func runSpool(t *testing.T, s *spool.Spool) (stop func()) {
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error)
	go func() { done <- s.Run(ctx) }()
	return func() {
		t.Helper()
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}

// proxy stands between the store and the database, and breaks what a network and a server can break.
type proxy struct {
	net.Listener
	target string

	mu    sync.Mutex
	away  bool
	conns map[net.Conn]net.Conn // of the store, and its other side
}

func newProxy(t *testing.T, target string) *proxy {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &proxy{Listener: l, target: target, conns: map[net.Conn]net.Conn{}}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go p.serve(c)
		}
	}()
	t.Cleanup(func() { _ = l.Close(); p.cut(false) })
	return p
}

func (p *proxy) serve(c net.Conn) {
	p.mu.Lock()
	defer p.mu.Unlock()
	server, err := net.Dial("tcp", p.target)
	if p.away || err != nil {
		_ = c.Close()
		return
	}
	p.conns[c] = server
	go func() { _, _ = io.Copy(server, c); _ = server.(*net.TCPConn).CloseWrite() }()
	go func() { _, _ = io.Copy(c, server); _ = c.Close() }()
}

// cut ends every connection. With lost, only the store sees it: the server has all that was sent, and works on.
func (p *proxy) cut(lost bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for c, server := range p.conns {
		if lost {
			_ = c.(*net.TCPConn).SetLinger(0)
			_ = c.Close()
			time.AfterFunc(time.Second, func() { _ = server.Close() })
		} else {
			_ = c.Close()
			_ = server.Close()
		}
		delete(p.conns, c)
	}
}

func (p *proxy) setAway(away bool) {
	p.mu.Lock()
	p.away = away
	p.mu.Unlock()
	if away {
		p.cut(false)
	}
}

// The connection breaks at random moments, half of the time while the server works on without a client. Each batch is
// stored once.
func TestLostAnswers(t *testing.T) {
	db, o := database(t)
	p := newProxy(t, o.Address)
	o.Address = p.Addr().String()
	s := newStore(t, o)
	cuts := make(chan struct{})
	go func() {
		defer close(cuts)
		for range 120 {
			time.Sleep(time.Duration(rand.IntN(40)) * time.Millisecond) // a random moment is the point here
			p.cut(rand.IntN(2) == 0)
		}
	}()
	var all []model.Flow
	failed := 0
	for n := uint64(1); n <= 15; n++ {
		b := batch(n, 5_000, midnight)
		all = append(all, b.Flows...)
		send := s.Prepare(b)
		for ask := false; ; ask = true {
			err := send(t.Context(), ask)
			if err == nil {
				break
			}
			for failed++; s.Begin(t.Context(), 1) != nil; failed++ {
			}
		}
	}
	<-cuts
	checkRecords(t, db, all)
	checkSummaries(t, db)
	if failed < 5 {
		t.Errorf("only %d tries failed: the test proves too little", failed)
	}
	t.Logf("%d tries failed", failed)
}

// health is what flod would measure in a minute.
func health(minute int) model.Health {
	at := midnight.Unix() + int64(minute)*60
	h := model.Health{Collector: model.CollectorMinute{Time: at, Name: "flo1", Records: 2_000}}
	for r := range uint32(10) {
		h.Routers = append(h.Routers, model.RouterMinute{Time: at, Router: 100 + r, Site: 100 + r, Reporting: true, Records: 200})
		h.Coverage = append(h.Coverage, model.CoverageMinute{Time: at, Site: 100 + r, Direction: model.Out, Expected: 1, Reporting: 1, Share: 1})
	}
	return h
}

// PT-05, at the level of the store: one spool feeds two databases. One of them is away for a while, also over a restart
// with an empty spool folder. At the end both hold the same rows in every table: flows, summaries, coverage and measures.
func TestAnOutageLeavesNoTrace(t *testing.T) {
	always, o1 := database(t)
	broken, o2 := database(t)
	p := newProxy(t, o2.Address)
	o2.Address, o2.Name = p.Addr().String(), "second"
	one, two := newStore(t, o1), newStore(t, o2)
	var all []model.Flow
	minute := 0
	pass := func(s *spool.Spool, minutes int) {
		for range minutes {
			flows := madeup.Flows(uint64(minute), 2_000, midnight.Add(time.Duration(minute)*time.Minute))
			all = append(all, flows...)
			if err := s.Put(t.Context(), flows); err != nil {
				t.Fatal(err)
			}
			if err := s.PutHealth(t.Context(), health(minute)); err != nil {
				t.Fatal(err)
			}
			minute++
			time.Sleep(20 * time.Millisecond)
		}
	}
	for _, phase := range []struct{ awayAtStart, awayLater bool }{{false, true}, {false, false}, {true, false}} {
		if phase.awayAtStart {
			p.setAway(true)
		}
		s, err := spool.Open(t.Context(), spoolOptions(t.TempDir(), one, two))
		if err != nil {
			t.Fatal(err)
		}
		stop := runSpool(t, s)
		pass(s, 10)
		p.setAway(phase.awayLater)
		pass(s, 20)
		p.setAway(false)
		pass(s, 10)
		if err := s.Drain(t.Context()); err != nil {
			t.Fatal(err)
		}
		stop()
	}
	for _, db := range []*chpool.Pool{always, broken} {
		checkRecords(t, db, all)
		checkSummaries(t, db)
	}
	names := []string{"router_1m", "coverage_1m", "collector_1m"}
	for _, t := range tables {
		names = append(names, t.name)
	}
	for _, name := range names {
		var got [2]string
		for i, db := range []*chpool.Pool{always, broken} {
			if err := execute(t, db, "OPTIMIZE TABLE "+name+" FINAL"); err != nil {
				t.Fatal(err)
			}
			got[i] = text(t, db, "SELECT concat(toString(count()), ' rows, ', toString(groupBitXor(cityHash64(*)))) AS n FROM "+name)
		}
		if got[0] != got[1] || got[0] == "0 rows, 0" {
			t.Errorf("%s: %s without the outage, and %s with it", name, got[0], got[1])
		}
	}
	if n := count(t, broken, "SELECT count() AS n FROM coverage_1m FINAL"); n != uint64(minute*10) {
		t.Errorf("the coverage has %d rows, want 10 for each of %d minutes", n, minute)
	}
}
