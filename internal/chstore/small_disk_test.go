package chstore

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// smallDisk starts a ClickHouse of its own whose disk has 500 MB, and gives a flow database there. FLO_TEST_SMALL_DISK is a free port for it, such
// as 19701.
func smallDisk(t *testing.T) (*chpool.Pool, Options) {
	t.Helper()
	port := os.Getenv("FLO_TEST_SMALL_DISK")
	if port == "" {
		t.Skip("set FLO_TEST_SMALL_DISK to a free port: this test starts a ClickHouse with Docker")
	}
	name := "flo-small-disk-" + port + "-ch"
	config, err := filepath.Abs("../../tools/ch-test.xml")
	testdb.Must(t, err)
	// Ten minutes last no second in this test, and ClickHouse keeps the files of joined parts for eight.
	soon := filepath.Join(t.TempDir(), "soon.xml")
	testdb.Must(t, os.WriteFile(soon, []byte("<clickhouse><merge_tree><old_parts_lifetime>0</old_parts_lifetime><cleanup_delay_period>0</cleanup_delay_period>"+
		"<cleanup_delay_period_random_add>0</cleanup_delay_period_random_add><max_cleanup_delay_period>1</max_cleanup_delay_period></merge_tree></clickhouse>"), 0o644))
	docker(t, "run", "-d", "--name", name, "--network", "host", "--memory", "8g", "--cpus", "8", "--ulimit", "nofile=262144:262144", "--tmpfs", "/var/lib/clickhouse:size=500m",
		"-e", "FLO_CH_PORT="+port, "-e", "CLICKHOUSE_SKIP_USER_SETUP=1", "-v", config+":/etc/clickhouse-server/config.d/zz-flo-test.xml:ro", "-v", soon+":/etc/clickhouse-server/config.d/zz-soon.xml:ro", "clickhouse/clickhouse-server:26.8")
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", "-v", "flo-small-disk-"+port+"-ch").Run() })
	o := Options{Name: "main", Clock: testClock(ten), Options: chdb.Options{Address: "127.0.0.1:" + port, Database: "flo", User: "default"}}
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		db, err := chdb.Open(t.Context(), o.Options)
		if err == nil {
			t.Cleanup(db.Close)
			return db, o
		}
		if time.Now().After(end) {
			t.Fatal(err)
		}
	}
}

// onDisk is a small disk that fills. waits are the batches that ClickHouse refused, as in the spool.
type onDisk struct {
	*testing.T
	db     *chpool.Pool
	s      *Store
	clock  *model.TestClock
	number uint64
	sent   map[string]uint64 // the flows of each day
	waits  []func(context.Context, bool) error
}

// put stores a batch of now, after those that wait. full: the disk has no space for it.
func (d *onDisk) put(n int) (full bool) {
	d.Helper()
	d.number++
	b := batch(d.number, n, d.clock.Now().UTC())
	for i := range b.Flows {
		from, _ := b.Flows[i].Span()
		d.sent[time.UnixMilli(from).UTC().Format("20060102")]++
	}
	d.waits = append(d.waits, d.s.Prepare(b))
	return d.again()
}

func (d *onDisk) again() (full bool) {
	d.Helper()
	for len(d.waits) > 0 {
		if err := d.waits[0](d.Context(), true); ch.IsErr(err, proto.ErrNotEnoughSpace) {
			return true
		} else if err != nil {
			d.Fatal(err)
		}
		d.waits = d.waits[1:]
	}
	return false
}

// settle waits until the files of the parts that are joined or gone have left the disk.
func (d *onDisk) settle() {
	d.Helper()
	for end := time.Now().Add(time.Minute); count(d.T, d.db, "SELECT count() AS n FROM system.parts WHERE database = currentDatabase() AND NOT active") > 0; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			d.Fatal("ClickHouse keeps the files of the parts that are joined or gone")
		}
	}
}

// tidy is a clean-up ten minutes later. Each day of records that is there after it is whole.
func (d *onDisk) tidy() (says string) {
	d.Helper()
	d.clock.Add(earlyEvery)
	d.settle()
	disk, err := d.s.Tidy(d.Context())
	if err != nil {
		d.Fatal(err)
	}
	if len(d.waits) == 0 {
		for _, day := range strings.Fields(partitionsOf(d.T, d.db, "flow")) {
			if got := count(d.T, d.db, "SELECT count() AS n FROM flow WHERE toYYYYMMDD(time) = "+day); got != d.sent[day] {
				d.Errorf("%d flows of %s are there, and %d came", got, day, d.sent[day])
			}
		}
	}
	return strings.Join(disk.Notes, " ")
}

// A disk of 500 MB, 70 percent of it allowed, and each day has a seventh of that. For twelve days the oldest ones go in time, and every flow is stored.
// Then comes a day that is larger than the disk. The older part of the summaries goes too, ClickHouse refuses what does not fit, and flo says that
// it can do nothing more. The next day another file takes the rest. A person removes the large day all the same. What waited is stored, and nothing is missing.
func TestASmallDisk(t *testing.T) {
	db, o := smallDisk(t)
	keep := long()
	keep.DiskPercent = 70
	o.Keep = func() Keep { return keep }
	d := &onDisk{T: t, db: db, s: newStore(t, o), clock: o.Clock.(*model.TestClock), sent: map[string]uint64{}}
	for day := range 12 {
		for range 4 {
			d.clock.Add(time.Hour)
			if d.put(75_000) {
				t.Fatalf("the disk is full on day %d", day)
			}
			d.tidy()
		}
		d.clock.Set(ten.AddDate(0, 0, day+1))
	}
	days := strings.Fields(partitionsOf(t, db, "flow"))
	if len(days) < 2 || len(days) > 11 || days[len(days)-1] != "20270106" || len(strings.Fields(partitionsOf(t, db, "host_5m"))) != 12 {
		t.Fatalf("%s\nafter 12 days these are there: %v, and of the summaries %s", testdb.Text(t, db, "SELECT concat(database, ' ', table, ' ', toString(active), ' ', formatReadableSize(sum(bytes_on_disk))) AS n FROM system.parts GROUP BY database, table, active ORDER BY sum(bytes_on_disk) DESC"), days, partitionsOf(t, db, "host_5m"))
	}
	d.s.least = 0 // a real disk has years of summaries by the hour: they are a larger part of it
	var says string
	for full := false; !full || !strings.Contains(says, "can remove nothing more"); says = d.tidy() {
		if full = d.put(150_000); d.clock.Now().Day() != 7 {
			t.Fatalf("the day is over, and flo says %q", says)
		}
	}
	if left := everything(t, db); left["flow"] != "20270107" || left["host_5m"] != "20261231 20270101 20270102 20270103 20270104 20270105 20270106 20270107" || left["site_pair_1h"] != "202612 202701" {
		t.Errorf("of a day that is too large these stay: %v", left)
	}
	d.clock.Set(ten.AddDate(0, 0, 13))
	testdb.Must(t, execute(t, db, "SYSTEM STOP MERGES"))
	d.settle()
	docker(t, "exec", "flo-small-disk-"+os.Getenv("FLO_TEST_SMALL_DISK")+"-ch", "sh", "-c", "dd if=/dev/zero of=/var/lib/clickhouse/other bs=64k 2>/dev/null || true") // to the last byte
	if !d.put(1_000) {
		t.Error("the disk is not full")
	}
	got, err := newStore(t, o).Remove(t.Context(), d.clock.Now(), false, nothing)
	if err != nil || got.Days != 1 {
		t.Fatalf("on a full disk a person removes %+v (%v)", got, err)
	}
	if d.waits = d.waits[len(d.waits)-1:]; d.again() { // the others are of the day that went
		t.Error("there is no space after a removal")
	}
	d.tidy()
	if left := partitionsOf(t, db, "flow"); left != "20270108" {
		t.Errorf("these days are there: %s", left)
	}
}
