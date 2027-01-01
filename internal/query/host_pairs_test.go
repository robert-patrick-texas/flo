package query

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/tally"
)

// pairUp writes what flo-worker writes for some stored records: contract/clickhouse/0506_pairs.sql. where chooses the records, and also the hours: h is one, as
// a number since 1970.
func pairUp(t *testing.T, p *chpool.Pool, where string) {
	t.Helper()
	first := func(one, other string) string {
		return "if(initiator = 1 OR initiator = 3 AND src_addr <= dst_addr, " + one + ", " + other + ")"
	}
	columns, values := []string{"time", "category", "known", "collector", "batch", "client", "server"}, []string{"toDateTime(h * 3600)", "category", "initiator != 3", "collector", "batch", first("src_addr", "dst_addr"), first("dst_addr", "src_addr")}
	for _, f := range endFacts {
		columns, values = append(columns, "client_"+f, "server_"+f), append(values, first("src_"+f, "dst_"+f), first("dst_"+f, "src_"+f))
	}
	columns, values = append(columns, "sent", "received", "sent_records", "received_records"), append(values, first("part", "0"), first("0", "part"), first("1", "0"), first("0", "1"))
	sql := "INSERT INTO host_pair_1h (" + strings.Join(columns, ", ") + ") WITH arrayJoin(range(toUInt32(intDiv(from_ms, 3600000)), toUInt32(intDiv(greatest(to_ms - 1, from_ms), 3600000)) + 1)) AS h, toInt64(h) * 3600000 AS c_lo, c_lo + 3600000 AS c_hi, " +
		part("bytes") + " AS part SELECT " + strings.Join(values, ", ") + " FROM flow WHERE mark = 1 AND " + where
	if err := chdb.Exec(t.Context(), p, sql); err != nil {
		t.Fatal(err)
	}
}

// pairsCounted says how far the pairs of a collector are counted.
func pairsCounted(t *testing.T, p *chpool.Pool, s tally.State) {
	t.Helper()
	s.Version = uint64(time.Now().UnixNano())
	if err := chdb.Exec(t.Context(), p, tally.Insert(tally.Pairs, s)); err != nil {
		t.Fatal(err)
	}
}

func withPairs(o *Options) {
	limits := o.Limits()
	limits.Pairs = true
	o.Limits = func() Limits { return limits }
}

// met fills a database with 6 days of flows from two collectors. Batch 5 is counted, 6 and 7 are being counted now, so that a part of them is in the table,
// and 8 came later. One in eight of the transfers was begun by nobody knows whom, and some only go one way.
func met(t *testing.T, busy bool) (*chpool.Pool, *model.Settings, []talk) {
	t.Helper()
	p, s := database(t), settings()
	list := slices.Concat(talks(s, 3000, 6*24*time.Hour, 91), talks(s, 800, 4*time.Hour, 92), edges(s),
		[]talk{between(s, "198.18.1.10", "239.1.1.1", at(12, 0), 4_000_000), between(s, "10.9.9.9", "198.18.200.5", at(12, 30), 9_000_000), between(s, "198.18.2.10", "198.18.2.77", at(11, 30), 3_000)})
	r := rand.New(rand.NewPCG(9, 1))
	parts := map[[2]int][]model.Flow{}
	for i := range list {
		one := &list[i]
		if i%8 == 0 {
			one.started = model.ByUnknown
		}
		batch := 5
		switch {
		case one.to > now.Add(-2*time.Hour).UnixMilli():
			batch = 6 + r.IntN(3)
		case r.IntN(20) == 0: // late ones of any time
			batch = 8
		}
		key := [2]int{1 + r.IntN(2), batch}
		parts[key] = append(parts[key], counted([]talk{*one})...)
	}
	for key, flows := range parts {
		storeBatch(t, p, flows, key[0], key[1])
	}
	pairUp(t, p, "batch <= 5")
	healthy(t, p, december(14, 0, 0), at(15, 0), nil)
	for collector := uint16(1); collector <= 2; collector++ {
		state := tally.State{Collector: collector, Batch: 5, Taken: 5, Until: uint32(now.Add(-time.Minute).Unix()), Rule: pairRule}
		if busy {
			state.Taken, state.Oldest = 7, uint32(at(11, 0).Unix())
		}
		pairsCounted(t, p, state)
	}
	if busy {
		pairUp(t, p, fmt.Sprintf("batch IN (6, 7) AND cityHash64(src_addr, src_port, bytes) %% 2 = 0 AND h >= %d", at(11, 0).Unix()/3600))
	}
	return p, s, list
}

// pairsFirst makes a Querier whose pages read Host pairs also where the flow records would do.
func pairsFirst(p *chpool.Pool, s *model.Settings) *Querier {
	q := querier(p, s, withPairs)
	q.pairsFirst = true
	return q
}

// readsOfPairs is how many statements read Host pairs in this database so far. The look at how far each table goes back is none of them.
func readsOfPairs(t *testing.T, p *chpool.Pool) uint64 { return readsOf(t, p, "host_pair_1h") }

func readsOf(t *testing.T, p *chpool.Pool, table string) uint64 {
	t.Helper()
	if err := chdb.Exec(t.Context(), p, "SYSTEM FLUSH LOGS query_log"); err != nil {
		t.Fatal(err)
	}
	n, err := rowsBy[struct{ N uint64 }](t.Context(), querier(p, settings()), "SELECT count() AS n FROM system.query_log WHERE type = 'QueryFinish' AND query_kind = 'Select' AND has(tables, concat(currentDatabase(), '."+table+"')) AND NOT has(tables, 'system.tables')", &args{})
	if err != nil {
		t.Fatal(err)
	}
	return n[0].N
}

// sameBothWays asks each question with the table, without it, and as flo is installed, where the question chooses. All but where it was read from is the same.
func sameBothWays(t *testing.T, p *chpool.Pool, s *model.Settings, list []probe) {
	t.Helper()
	table, plain, usual := pairsFirst(p, s), querier(p, s), querier(p, s, withPairs)
	answer := func(q *Querier, x probe) (string, *model.Info) {
		a, info, err := x.ask(q)
		if known, ok := errors.AsType[apitypes.Problem](err); ok {
			return known.Title, &model.Info{}
		}
		if err != nil {
			t.Errorf("%s: %v", x.name, err)
			return "", &model.Info{}
		}
		read := *info
		info.Resolution = ""
		text, err := json.Marshal(a, json.Deterministic(true))
		if err != nil {
			t.Error(err)
		}
		return string(text), &read
	}
	places := make(chan probe)
	var all sync.WaitGroup
	for range 6 {
		all.Go(func() {
			for x := range places {
				one, info := answer(table, x)
				other, _ := answer(plain, x)
				if chosen, _ := answer(usual, x); chosen != other {
					t.Errorf("%s: where the question chooses it is\n %s\n and by the records\n %s", x.name, chosen, other)
				}
				if one != other {
					i := 0
					for i < min(len(one), len(other)) && one[i] == other[i] {
						i++
					}
					from := max(0, i-300)
					t.Errorf("%s (%s):\n by the table   ...%s\n by the records ...%s", x.name, info.Resolution, one[from:min(len(one), i+200)], other[from:min(len(other), i+200)])
				}
			}
		})
	}
	for _, x := range list {
		places <- x
	}
	close(places)
	all.Wait()
}

// reallyBothWays is sameBothWays, and fails also when nothing was read from the table: then the two answers say nothing.
func reallyBothWays(t *testing.T, p *chpool.Pool, s *model.Settings, list []probe) {
	t.Helper()
	before := readsOfPairs(t, p)
	sameBothWays(t, p, s, list)
	if readsOfPairs(t, p) == before {
		t.Errorf("none of %d questions read the table", len(list))
	}
}

// TestWhoMetByTheTableAndByTheRecords: the number of hosts that met is the same from Host pairs as from the flow records, to the host.
func TestWhoMetByTheTableAndByTheRecords(t *testing.T) {
	t.Parallel()
	for _, busy := range []bool{false, true} {
		t.Run(fmt.Sprintf("busy %v", busy), func(t *testing.T) {
			p, s, _ := met(t, busy)
			reallyBothWays(t, p, s, metQuestions(t))
		})
	}
}

// TestPagesByTheTableAndByTheRecords is the same for each page that reads Host pairs in its own way.
func TestPagesByTheTableAndByTheRecords(t *testing.T) {
	t.Parallel()
	for _, busy := range []bool{false, true} {
		t.Run(fmt.Sprintf("busy %v", busy), func(t *testing.T) {
			p, s, _ := met(t, busy)
			for name, list := range map[string][]probe{"graph": neighborProbes(t), "fan-out": fanProbes(t), "new": newProbes(t), "talkers": talkerProbes(t), "list": listProbes(t), "two hosts": twoHosts(t)} {
				t.Run(name, func(t *testing.T) { reallyBothWays(t, p, s, list) })
			}
		})
	}
}

// markPairs says that the stored days of a collector are counted.
func markPairs(t *testing.T, p *chpool.Pool, collector uint16, batch, taken uint64, until time.Time) {
	t.Helper()
	pairsCounted(t, p, tally.State{Collector: collector, Batch: batch, Taken: taken, Until: uint32(until.Unix()), Rule: pairRule})
}

// readBy asks how many hosts the busiest one met, and says from where the answer came.
func readBy(t *testing.T, q *Querier, when model.TimeRange) (n uint64, a *model.Answer) {
	t.Helper()
	a = ask(t, q, model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"near.host"}, Measure: "hosts", Order: "out", Time: when, Limit: 1})
	if len(a.Rows) == 0 {
		return 0, a
	}
	return number(a.Rows[0].Out), a
}

// TestWhatIsNotCountedIsNotZero: while the table is empty, behind, counted by another rule or made again, the records answer. With the table turned off, nobody
// asks how far it is.
func TestWhatIsNotCountedIsNotZero(t *testing.T) {
	p, s := database(t), settings()
	var list []talk
	for i := range 30 {
		list = append(list, between(s, "198.18.1.10", fmt.Sprintf("203.0.113.%d", 100+i), at(8+i%6, 10), 1000))
	}
	store(t, p, counted(list))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	when := model.TimeRange{From: at(8, 0), To: at(15, 0)}
	q := querier(p, s, withPairs)
	state := tally.State{Collector: 1, Batch: 1, Taken: 1, Until: uint32(now.Add(-time.Minute).Unix()), Rule: pairRule}
	exec := func(sql string) {
		t.Helper()
		if err := chdb.Exec(t.Context(), p, sql); err != nil {
			t.Fatal(err)
		}
	}
	for _, x := range []struct {
		name string
		do   func()
		read apitypes.InfoResolution
	}{
		{"no row says how far it is", func() {}, "records"},
		{"the stored days were never counted", func() { pairsCounted(t, p, tally.State{Collector: 1}) }, "records"},
		{"counted, and nothing talked in the table", func() { pairsCounted(t, p, state) }, "records"}, // an empty table has no first hour
		{"counted", func() { pairUp(t, p, "1") }, "hour"},
		{"a second collector is new", func() { pairsCounted(t, p, tally.State{Collector: 2}) }, "records"},
		{"it is counted too", func() { other := state; other.Collector = 2; pairsCounted(t, p, other) }, "hour"},
		{"by another rule", func() { old := state; old.Rule = 7; pairsCounted(t, p, old) }, "records"},
		{"again by this one", func() { pairsCounted(t, p, state) }, "hour"},
		{"a day is corrected, and its pairs are of before", func() {
			exec("TRUNCATE TABLE host_pair_1h")
			pairUp(t, p, fmt.Sprintf("h < %d", at(11, 0).Unix()/3600))
			exec(fmt.Sprintf("INSERT INTO half_day SELECT 20261226, %d, %d", at(11, 0).Unix(), at(15, 0).Unix()))
		}, "hour"},
		{"all of the day is corrected", func() {
			exec(fmt.Sprintf("INSERT INTO half_day SELECT 20261226, %d, %d", at(8, 0).Unix(), at(15, 0).Unix()))
		}, "records"},
	} {
		x.do()
		if n, a := readBy(t, q, when); n != 30 || a.Info.Resolution != x.read || a.Info.From != when.From || a.Info.To != when.To {
			t.Errorf("%s: %d hosts from %s to %s by %s, want 30 by %s", x.name, n, a.Info.From, a.Info.To, a.Info.Resolution, x.read)
		}
	}
	if n, a := readBy(t, querier(p, s), when); n != 30 || a.Info.Resolution != "records" {
		t.Errorf("turned off: %d by %s", n, a.Info.Resolution)
	}
}

// TestAPartThatNobodyCounted: the count stopped, and the records of a part of that time are gone. The answer is incomplete, and says why.
func TestAPartThatNobodyCounted(t *testing.T) {
	p, s := database(t), settings()
	var early, late []talk
	for day := 20; day <= 26; day++ {
		x := between(s, "198.18.1.10", fmt.Sprintf("203.0.113.%d", 100+day), december(day, 9, 10), 1000)
		if day < 22 {
			early = append(early, x)
		} else {
			late = append(late, x)
		}
	}
	storeBatch(t, p, counted(early), 1, 1)
	pairUp(t, p, "1")
	markPairs(t, p, 1, 1, 1, december(22, 0, 0))
	storeBatch(t, p, counted(late), 1, 2)
	healthy(t, p, december(20, 0, 0), at(15, 0), nil)
	for day := 20; day < 24; day++ {
		if err := chdb.Exec(t.Context(), p, fmt.Sprintf("ALTER TABLE flow DROP PARTITION 202612%02d", day)); err != nil {
			t.Fatal(err)
		}
	}
	n, a := readBy(t, querier(p, s, withPairs), model.TimeRange{From: december(20, 0, 0), To: at(15, 0)})
	want := "Host pairs between December 22, 00:00 and December 24, 01:00 were never counted, and their records have expired."
	if n != 5 || a.Info.Coverage.Status != "incomplete" || !slices.Contains(a.Info.Coverage.Notes, want) {
		t.Errorf("%d hosts: %+v", n, a.Info.Coverage)
	}
	// What is usual, and what is new, are not held against that part: nobody knows what was in it.
	sameBothWays(t, p, s, []probe{{"new", func(q *Querier) (any, *model.Info, error) {
		a, err := q.NewDestinations(t.Context(), operator, apitypes.Focus{Time: model.TimeRange{From: at(0, 0), To: at(15, 0)}})
		if err != nil {
			return nil, nil, err
		}
		if a.Info.TookMs = 0; !a.ComparedFrom.Equal(december(24, 1, 0)) {
			t.Errorf("compared from %s", a.ComparedFrom)
		}
		return a, &a.Info, nil
	}}, {"fan-out", func(q *Querier) (any, *model.Info, error) {
		a, err := q.FanOut(t.Context(), operator, apitypes.FanOutQuery{Time: model.TimeRange{From: at(9, 0), To: at(10, 0)}})
		if err != nil {
			return nil, nil, err
		}
		if a.Info.TookMs = 0; len(a.Items) != 1 || a.Items[0].Usual != nil {
			t.Errorf("%+v", a.Items)
		}
		return a, &a.Info, nil
	}}})
}

// TestNewDestinationsOfManyPairs: the days before the period have millions of different pairs in a few networks. Only the networks may stay in memory.
func TestNewDestinationsOfManyPairs(t *testing.T) {
	p, s := database(t), settings()
	store(t, p, counted([]talk{between(s, "198.18.1.10", "198.18.200.5", december(24, 9, 10), 1000), between(s, "198.18.1.10", "203.0.113.5", at(12, 10), 1000)}))
	pairUp(t, p, "1")
	if err := chdb.Exec(t.Context(), p, "INSERT INTO host_pair_1h SELECT f.* REPLACE (time + INTERVAL number % 24 HOUR AS time, toIPv6(concat('2001:db8::', hex(intDiv(number, 60000)), ':', hex(number % 60000))) AS server) FROM host_pair_1h AS f CROSS JOIN numbers(3000000) AS n WHERE f.time < '2026-12-25'"); err != nil {
		t.Fatal(err)
	}
	markPairs(t, p, 1, 1, 1, now)
	healthy(t, p, december(24, 0, 0), at(15, 0), nil)
	q := querier(p, s, withPairs)
	a, err := q.NewDestinations(t.Context(), operator, apitypes.Focus{Time: model.TimeRange{From: at(12, 0), To: at(13, 0)}})
	if err != nil || len(a.Items) != 1 || a.Items[0].Far.Address != "203.0.113.5" || !a.ComparedFrom.Equal(december(24, 9, 10)) {
		t.Errorf("%+v (%v)", a, err)
	}
	if err := chdb.Exec(t.Context(), p, "SYSTEM FLUSH LOGS query_log"); err != nil {
		t.Fatal(err)
	}
	most, err := rowsBy[struct{ Bytes uint64 }](t.Context(), q, "SELECT max(memory_usage) AS bytes FROM system.query_log WHERE current_database = currentDatabase() AND type = 'QueryFinish' AND query_kind = 'Select' AND query LIKE '%host_pair_1h%'", &args{})
	if err != nil || most[0].Bytes == 0 || most[0].Bytes > 100<<20 {
		t.Errorf("it took %d MB (%v)", most[0].Bytes>>20, err)
	}
}

// TestSomebodyCountsWhileFloReads: new batches that come into the table between the look at how far it is and the answer make flo read again.
func TestSomebodyCountsWhileFloReads(t *testing.T) {
	p, s := database(t), settings()
	store(t, p, counted([]talk{between(s, "198.18.1.10", "198.18.200.5", at(12, 0), 1000)}))
	markPairs(t, p, 1, 0, 0, now)
	q := querier(p, s, withPairs)
	qu := &question{ix: q.current(), family: hostPairs}
	tries := 0
	err := q.gated(t.Context(), operator, 0, func(ctx context.Context) error {
		return q.steady(ctx, qu, anyTime, func(context.Context) error {
			if tries++; tries == 1 {
				markPairs(t, p, 1, 0, 1, now)
			}
			return nil
		})
	})
	if err != nil || tries != 2 {
		t.Errorf("%d tries, want 2 (%v)", tries, err)
	}
}
