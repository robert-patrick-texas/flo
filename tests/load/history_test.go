//go:build load

package load

import (
	"context"
	"fmt"
	"hash/fnv"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/migrate"
	"github.com/robert-patrick-texas/flo/internal/testdb"
	"github.com/robert-patrick-texas/flo/internal/truth"
	"github.com/robert-patrick-texas/flo/tests/rig"
)

// historyDatabase holds the days of flows. Both tests that need them use one, and FLO_TEST_KEEP=1 leaves it for the next run.
const historyDatabase = "flo_test_history"

// perRecord is how many bytes of disk a record of the history takes, with its part of the summaries.
const perRecord = 40

// history is a flow database with days of flows, and when they end.
type history struct {
	flows   *chpool.Pool
	records uint64 // asked for
	stored  uint64
	days    int
	to      time.Time
	took    time.Duration // to fill it. 0: it was there already
}

func TestMain(m *testing.M) {
	code := m.Run()
	if os.Getenv("FLO_TEST_KEEP") == "" {
		if err := dropHistory(context.Background()); err != nil {
			fmt.Fprintln(os.Stderr, "the history stays:", err)
			code = 1
		}
	}
	os.Exit(code)
}

// openHistory has as many connections as flo-api: the usual query.at_once and 8. With fewer, the questions wait for one another here.
func openHistory(ctx context.Context) (*chpool.Pool, error) {
	return chdb.Open(ctx, chdb.Options{Address: os.Getenv("FLO_TEST_CLICKHOUSE"), Database: historyDatabase, User: "default", Conns: 16 + 8})
}

func dropHistory(ctx context.Context) error {
	if os.Getenv("FLO_TEST_CLICKHOUSE") == "" {
		return nil
	}
	p, err := openHistory(ctx)
	if err != nil {
		return err
	}
	defer p.Close()
	return chdb.Exec(ctx, p, "DROP DATABASE "+historyDatabase+" SYNC")
}

// past gives the history for the settings of n. It fills the database when it is not there, or when it is of another size.
//
// The real flod stores one hour of the real flogen, so every table has what flo puts there. Then the database repeats that hour: more
// often in the afternoon than at night. A billion records take minutes, and their total is known. Every host of the hour comes back in
// every hour, and no host is new.
func past(t *testing.T, n *network) *history {
	t.Helper()
	h := &history{days: days(t), records: uint64(records(t))}
	p, err := openHistory(context.WithoutCancel(t.Context()))
	if err != nil {
		t.Fatal(err)
	}
	h.flows = p
	t.Cleanup(p.Close)
	key := h.key(n)
	if there, err := chdb.Number(t.Context(), p, "SELECT max(filled) AS n FROM load_history WHERE key = '"+key+"'"); err == nil && there > 0 {
		h.to = time.Unix(int64(there), 0).UTC()
		h.stored = space(t, h.flows)["flow"][1]
		t.Logf("the history of %s to %s is there already", word(h.records), h.to.Format(time.RFC3339))
		return h
	}
	began := time.Now()
	if err := chdb.Exec(t.Context(), p, "DROP DATABASE "+historyDatabase+" SYNC"); err != nil {
		t.Fatal(err)
	}
	p.Close()
	if h.flows, err = openHistory(context.WithoutCancel(t.Context())); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.flows.Close)
	h.fill(t, n)
	if err := chdb.Exec(t.Context(), h.flows, "CREATE TABLE load_history (key String, filled UInt64) ENGINE = MergeTree ORDER BY key"); err != nil {
		t.Fatal(err)
	}
	if err := chdb.Exec(t.Context(), h.flows, fmt.Sprintf("INSERT INTO load_history SELECT '%s', %d", key, h.to.Unix())); err != nil {
		t.Fatal(err)
	}
	h.took, h.stored = time.Since(began), space(t, h.flows)["flow"][1]
	h.report(t)
	return h
}

// key says which history it is. The numbers of sites, ranges and interfaces stand in the flows, so it holds each number with its name.
func (h *history) key(n *network) string {
	sum := fnv.New64a()
	s := n.store.Current()
	for _, x := range s.Sites {
		fmt.Fprintln(sum, "site", x.ID, x.Code)
	}
	for _, x := range s.Routers {
		fmt.Fprintln(sum, "router", x.ID, x.Name)
	}
	for _, x := range s.Interfaces {
		fmt.Fprintln(sum, "interface", x.ID, x.Router, x.Name)
	}
	for _, x := range s.Ranges {
		fmt.Fprintln(sum, "range", x.Number, x.Prefix)
	}
	for _, x := range s.Providers {
		fmt.Fprintln(sum, "provider", x.Number, x.Name)
	}
	for _, x := range s.Categories {
		fmt.Fprintln(sum, "category", x.ID, x.Name)
	}
	return fmt.Sprintf("%d-%d-%x", h.records, h.days, sum.Sum64())
}

func (h *history) fill(t *testing.T, n *network) {
	t.Helper()
	free, want := disk(t, h.flows), float64(h.records)*perRecord
	if float64(free) < want*1.2 {
		t.Fatalf("a history of %s records takes about %.0f GB, and the disk of ClickHouse has %d GB: make FLO_LOAD_HISTORY smaller", word(h.records), want/1e9, free/1e9)
	}
	hour := n.hour(t)
	rows, err := chdb.Number(t.Context(), hour.flows, fmt.Sprintf("SELECT count() AS n FROM flow WHERE time >= %d AND time < %d", hour.truth.From.Unix(), hour.truth.To.Unix()))
	if err != nil {
		t.Fatal(err)
	}
	h.to = time.Now().UTC().Truncate(time.Hour)
	made := flogen.History{Days: h.days, Records: h.records, To: h.to}
	times := made.Repeats(rows)
	if _, err := migrate.ClickHouse(t.Context(), h.flows, contract.ClickHouse); err != nil {
		t.Fatal(err)
	}
	from := h.to.Add(-time.Duration(h.days) * 24 * time.Hour)
	for day := range h.days {
		for _, table := range tables(t, hour) {
			if err := chdb.Exec(t.Context(), h.flows, h.copy(t, hour, table, from.AddDate(0, 0, day), times[day*24:(day+1)*24])); err != nil {
				t.Fatalf("day %d of %s: %v", day+1, table, err)
			}
		}
		t.Logf("day %d of %d is stored", day+1, h.days)
	}
	h.settle(t)
	h.check(t, hour, times)
}

// tables are those that hold a time for each row, and that the hour filled.
func tables(t *testing.T, hour *traffic) []string {
	t.Helper()
	out := []string{}
	for name, s := range space(t, hour.flows) {
		if s[1] > 0 && !slices.Contains([]string{"migration", "router_state", "router_event", "router_interface", "sender_1m"}, name) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// copy writes one day of a table: the rows of the hour, 24 times, moved in time. The records of flow come as often as times says, each
// time with another client port, so that no two of them are the same. In the other tables the amounts grow instead.
func (h *history) copy(t *testing.T, hour *traffic, table string, day time.Time, times []uint64) string {
	t.Helper()
	moved := fmt.Sprintf("toIntervalSecond(%d + hour * 3600)", day.Unix()-hour.truth.From.Unix())
	var names, values []string
	for _, c := range columns(t, hour.flows, table) {
		name, kind := c[0], c[1]
		value := name
		switch {
		case strings.HasPrefix(kind, "DateTime"):
			value += " + " + moved
		case table == "flow" && strings.HasSuffix(name, "_port"):
			value = fmt.Sprintf("toUInt16(if(%[1]s >= 49152, 49152 + (%[1]s - 49152 + 101 * again) %% 16384, %[1]s))", name)
		case table != "flow" && slices.Contains([]string{"bytes", "packets", "flows", "records"}, name):
			value = "toUInt64(" + name + " * n)"
		}
		names, values = append(names, name), append(values, value)
	}
	again := "0 AS again"
	if table == "flow" {
		again = "arrayJoin(range(n)) AS again"
	}
	list := strings.Trim(strings.Join(strings.Fields(fmt.Sprint(times)), ","), "[]")
	return fmt.Sprintf(`INSERT INTO %s (%s) SELECT %s FROM %s.%s AS source CROSS JOIN (SELECT number AS hour, [%s][number + 1] AS n, %s FROM numbers(24)) AS r
		WHERE source.time >= %d AND source.time < %d SETTINGS max_insert_threads = 16, max_threads = 16, min_insert_block_size_rows = 4000000`,
		table, strings.Join(names, ", "), strings.Join(values, ", "), hour.database, table, list, again, hour.truth.From.Unix(), hour.truth.To.Unix())
}

// settle waits until ClickHouse has joined the parts, as it would have over ten days.
func (h *history) settle(t *testing.T) {
	t.Helper()
	quiet := 0
	for deadline := time.Now().Add(15 * time.Minute); quiet < 5 && time.Now().Before(deadline); time.Sleep(time.Second) {
		n, err := chdb.Number(t.Context(), h.flows, "SELECT count() AS n FROM system.merges WHERE database = currentDatabase()")
		if err != nil {
			t.Fatal(err)
		}
		if quiet++; n > 0 {
			quiet = 0
		}
	}
}

// check holds the sum of all flows against the truth of the hour.
func (h *history) check(t *testing.T, hour *traffic, times []uint64) {
	t.Helper()
	all := uint64(0)
	for _, n := range times {
		all += n
	}
	want := truth.MustShow(hour.truth)
	for _, table := range []string{"site_pair_1h", "range_pair_1h"} {
		for _, n := range numbers(t, h.flows, "SELECT [sum(bytes), sum(packets), sum(flows)] AS n FROM "+table) {
			if n[0] != want.Bytes*all || n[1] != want.Packets*all || n[2] != want.Flows*all {
				t.Fatalf("%s of the history has %v, and the truth of its hour, %d times, is %+v", table, n, all, want)
			}
		}
	}
	for _, n := range numbers(t, h.flows, "SELECT [count(), sum(bytes)] AS n FROM flow WHERE mark = 1") {
		if n[1] != want.Bytes*all {
			t.Fatalf("the records of the history have %d bytes, and the truth of its hour, %d times, is %d", n[1], all, want.Bytes*all)
		}
	}
}

func (h *history) report(t *testing.T) {
	t.Helper()
	out := &table{Title: fmt.Sprintf("The history: %d days, filled in %.0f s", h.days, h.took.Seconds()), Columns: []string{"Table", "Rows", "MB on disk", "Bytes for each row"}}
	all := uint64(0)
	s := space(t, h.flows)
	for _, name := range slices.Sorted(maps.Keys(s)) {
		if s[name][1] > 0 {
			out.add(name, s[name][1], s[name][0]/1_000_000, float64(s[name][0])/float64(s[name][1]))
			all += s[name][0]
		}
	}
	out.add("all", s["flow"][1], all/1_000_000, float64(all)/float64(max(1, s["flow"][1])))
	say(t, out)

}

// hour lets the real flod store the hour that the history repeats.
func (n *network) hour(t *testing.T) *traffic {
	t.Helper()
	r := &traffic{flows: testdb.ClickHouse(t)}
	r.database = testdb.Reach(t, r.flows).Database
	dir := t.TempDir()
	flod := rig.Flod{Dir: dir, Settings: n.published, Database: r.database, Clock: "traffic"}.Start(t)
	out, err := exec.CommandContext(t.Context(), filepath.Join(rig.Bin, "flogen"), "send", n.scenario, "--loopback", "--out", filepath.Join(dir, "flogen"), "--to", flod.Address, "--rate", "50000").CombinedOutput()
	if err != nil {
		t.Fatalf("flogen: %v\n%s", err, out)
	}
	flod.Drain(t, 10*time.Minute)
	flod.Stop(t)
	if r.truth, err = truth.Read(filepath.Join(dir, "flogen", "truth.json")); err != nil {
		t.Fatal(err)
	}
	return r
}
