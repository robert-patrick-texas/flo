package servercount

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/tally"
)

// What these tests have in common: something was not counted, and nobody may call it counted.

// The only batch of a new collector is not known to be whole when flo-worker sees it first, and the jobs come before the next batch.
func TestTheFirstBatchOfACollector(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.put(1, 1, several(920, 500, newYear))
	w.put(2, 1, several(930, 500, newYear))
	w.flod.away = true
	w.tick()
	w.count()
	w.flod.away = false
	for i := range uint64(3) {
		w.put(1, 2+i, several(921+i, 500, newYear.Add(20*time.Minute)))
		w.put(2, 2+i, several(931+i, 500, newYear.Add(20*time.Minute)))
	}
	w.tick()
	w.right("the first batches", w.plainWhole(2, 4))
	for _, what := range []tally.What{tally.Servers, tally.Pairs, tally.Tunnels} {
		if s := w.statesOf(what); s[1].Batch != 4 || int64(s[1].Until) != w.clock.Now().Unix() || s[2].Batch < 3 {
			t.Errorf("%s: %+v", what, s)
		}
	}
}

// plainWhole is plain without the newest batch of a collector: only flod knows whether its own is whole.
func (w *world) plainWhole(collector uint16, batch uint64) rows {
	flows := w.flows[collector][batch]
	delete(w.flows[collector], batch)
	defer func() { w.flows[collector][batch] = flows }()
	return w.plain(w.servers.table, nil)
}

// Host pairs take all of their share, and the job runs because a second collector came, or because the flow database lost flows and has them again. A
// day that is there is made again: it takes no more room than before.
func TestTheJobMendsWhatIsThereWhenPairsAreFull(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.fill(1, 1, 940)
	w.tick()
	w.count()
	w.keep.PairPercent = 0
	for i := range uint64(3) {
		w.put(2, 1+i, several(950+i, 500, newYear.Add(20*time.Minute)))
	}
	w.tick()
	w.run(KindPairs)
	w.right("a second collector", w.plainWhole(2, 3).of("host_pair_1h"))
	must(t, chdb.Exec(t.Context(), w.db, "ALTER TABLE host_pair_1h DELETE WHERE cityHash64(client) % 2 = 0 SETTINGS mutations_sync = 1"))
	w.flod.status.Spool.Again = &control.Again{At: time.Now().Add(-time.Second)}
	w.waiting()
	w.tick()
	if got := w.waiting(); !strings.Contains(got, KindPairs) {
		t.Fatalf("lost flows are there again, and these jobs wait: %q", got)
	}
	w.run(KindPairs)
	w.right("lost flows", w.plainWhole(2, 3).of("host_pair_1h"))
}

// failsOnce are settings that are away for a moment.
type failsOnce struct {
	*settings
	failed bool
}

func (f *failsOnce) ServersCountedFrom(ctx context.Context, since time.Time) error {
	if !f.failed {
		f.failed = true
		return errors.New("the settings are away")
	}
	return f.settings.ServersCountedFrom(ctx, since)
}

// flo-worker was off for days, and their flow records are gone. It cannot write that down at its first look, so it does at the second one.
func TestAGapIsNotedLater(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	next := w.fill(1, 1, 960)
	w.tick()
	w.count()
	w.put(1, next, several(970, 500, newYear.Add(36*time.Hour)))
	w.put(1, next+1, several(971, 500, newYear.Add(84*time.Hour)))
	for _, day := range []string{"20261230", "20261231", "20270101", "20270102"} {
		must(t, chdb.Exec(t.Context(), w.db, "ALTER TABLE flow DROP PARTITION "+day))
	}
	w.clock.Set(newYear.Add(85 * time.Hour))
	o := w.options()
	o.Servers = &failsOnce{settings: w.servers}
	w.c = New(o)
	if err := w.c.Tick(t.Context()); err == nil || len(w.servers.from) != 0 {
		t.Fatalf("the settings are away, and the tick says %v", err)
	}
	w.clock.Add(time.Minute)
	w.tick()
	w.tick()
	if want := newYear.Add(72 * time.Hour); len(w.servers.from) != 1 || !w.servers.from[0].Equal(want) || w.begins("host_pair_1h") != want.Format(time.DateTime) {
		t.Errorf("the servers begin at %v and Host pairs at %s, want %s once", w.servers.from, w.begins("host_pair_1h"), want)
	}
}

// A person turns Host pairs off and on again, and only flod sees it: it removes all days. That can come between two looks of flo-worker, in the middle
// of one, and while the job runs. The days are not counted then, whatever flo-worker was doing.
func TestOnlyFlodSeesThatHostPairsAreOff(t *testing.T) {
	t.Parallel()
	for _, when := range []string{"between two looks", "INSERT INTO counted", "host_pair_1h", "CREATE TABLE count_host_pair_1h", "EXCHANGE TABLES host_pair_1h"} {
		t.Run(when, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			next := w.fill(1, 1, 980)
			w.tick()
			w.count()
			w.put(1, next, several(990, 1000, newYear.Add(40*time.Minute)))
			var seen atomic.Bool // several tables are written side by side
			offAndOn := func() {
				w.keep.Pairs = 0
				_, err := w.store.Tidy(context.WithoutCancel(t.Context()))
				w.keep.Pairs = 30
				must(t, err)
			}
			o := w.options()
			o.step = func(does string) {
				if strings.HasPrefix(does, when) && !seen.Swap(true) {
					offAndOn()
				}
			}
			w.c = New(o)
			if when == "between two looks" && !seen.Swap(true) {
				offAndOn()
			}
			w.tick()
			if strings.Contains(when, "TABLE") {
				w.run(KindPairs)
				w.tick()
			}
			if !seen.Load() {
				t.Fatal("it was never turned off")
			}
			w.tick()
			if s := w.statesOf(tally.Pairs)[1]; s.Until != 0 || s.Rule != 0 {
				t.Errorf("the days are gone, and the state says counted: %+v", s)
			}
			if got := w.waiting(); !strings.Contains(got, KindPairs) {
				t.Fatalf("these jobs wait: %q", got)
			}
			w.run(KindPairs)
			w.right("after the job", w.plain(w.servers.table, nil))
			w.tick()
			if got := w.waiting(); got != "" {
				t.Errorf("all is counted, and these jobs wait: %q", got)
			}
		})
	}
}
