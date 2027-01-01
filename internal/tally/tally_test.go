package tally

import (
	"maps"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

func TestTheNewestStateOfEachCollector(t *testing.T) {
	db := testdb.ClickHouse(t)
	first := State{Collector: 1, Batch: 7, Taken: 9, Oldest: 1_800_000_000, Until: 1_800_000_060, Rule: 1, Version: 1}
	newer, other, tunnels := first, first, first
	newer.Batch, newer.Oldest, newer.Version = 9, 0, 2
	other.Collector, tunnels.Rule = 2, 1<<63+5
	store := func(all ...string) {
		t.Helper()
		for _, sql := range all {
			testdb.Must(t, chdb.Exec(t.Context(), db, sql))
		}
	}
	want := func(want map[What]map[uint16]State) {
		t.Helper()
		for what, want := range want {
			if got, err := Read(t.Context(), db.Do, what); err != nil || !maps.Equal(got, want) {
				t.Errorf("%s: %+v, %v. Want %+v", what, got, err, want)
			}
		}
	}
	store(Forget(Pairs), Insert(Pairs, first), Insert(Pairs, newer), Insert(Pairs, other), Insert(Tunnels, tunnels), Insert(Servers, other))
	want(map[What]map[uint16]State{Pairs: {1: newer, 2: other}, Tunnels: {1: tunnels}, Servers: {2: other}, "nothing": {}})

	// What flo-worker writes of a count that was forgotten in the meantime counts for nothing.
	late, again := newer, State{Collector: 2, Batch: 3, Taken: 3, Version: era + 1}
	late.Batch, late.Version = 11, 3
	store(Forget(Pairs), Insert(Pairs, late), Insert(Pairs, again))
	forgotten := State{Collector: 1, Version: era}
	want(map[What]map[uint16]State{Pairs: {1: forgotten, 2: again}, Tunnels: {1: tunnels}, Servers: {2: other}})
	if !forgotten.New() || !(State{}).New() || again.New() || again.Era() == other.Era() || again.Era() != forgotten.Era() {
		t.Error("a count that was forgotten does not look new")
	}
	store(Forget(Pairs))
	want(map[What]map[uint16]State{Pairs: {1: {Collector: 1, Version: 2 * era}, 2: {Collector: 2, Version: 2 * era}}})
}
