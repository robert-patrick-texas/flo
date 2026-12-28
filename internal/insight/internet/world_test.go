package internet

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/ClickHouse/ch-go"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/chstore"
	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/testdb"
	"github.com/robert-patrick-texas/flo/tests/rig"
)

// world is the made-up network of flogen after the collector took its flows: S01 and S03 are small, S02 has a line for a backup
// tunnel, S05 has its own line to the Internet, S10 has a core, and S99 has no router in flo.
type world struct {
	*Page
	t        *testing.T
	db       *chpool.Pool
	settings *model.Settings
	truth    *model.Truth
	flows    []model.Flow // what each router sent, by the plan of the network
	servers  []apitypes.PublishedServer
	period   model.TimeRange
}

var reader = model.Viewer{Key: "account:101", Account: 101, Name: "Example Reader", Role: model.ReadOnly}

var must = testdb.Must

func newWorld(t *testing.T, minutes int64, rate int, faults ...flogen.Fault) *world {
	t.Helper()
	t.Parallel()
	db := testdb.ClickHouse(t)
	w := &world{t: t, db: db}
	r := &flogen.Run{Scenario: &flogen.Scenario{Name: "internet", Seed: 7, From: time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC), Minutes: minutes, Clock: "traffic", Hosts: 5, Faults: faults,
		Network: flogen.Plan{Centers: 2, Gateways: 1, SiteList: []int{1, 2, 3, 5, 10, 99}, Extras: true}, Traffic: flogen.Traffic{RecordsPerSecond: rate, IPv6: 0.25}}}
	must(t, r.Prepare())
	w.settings = r.Network.Settings
	w.settings.ASFile = ""
	w.servers = publishedServers(t, r.Network)
	r.OnFlow = func(f *model.Flow) error { w.flows = append(w.flows, *f); return nil }
	batches, truth := rig.Collect(t, r, w.settings, new(model.TestClock))
	w.truth = truth
	var name proto.ColStr
	must(t, db.Do(t.Context(), ch.Query{Body: "SELECT currentDatabase() AS n", Result: proto.Results{{Name: "n", Data: &name}}}))
	keep := chstore.Keep{Flows: 10, Minutes: 30, Hours: 400, RangeHours: 90, Health: 400, DiskPercent: 95}
	st := chstore.New(chstore.Options{Name: "main", Clock: model.SystemClock{}, WithoutTables: true, Keep: func() chstore.Keep { return keep },
		Options: chdb.Options{Address: os.Getenv("FLO_TEST_CLICKHOUSE"), Database: name.Row(0), User: "default"}})
	defer st.Close()
	for _, b := range batches {
		must(t, st.Prepare(b)(t.Context(), false))
	}
	w.period = model.TimeRange{From: w.truth.From, To: w.truth.To}
	// As soon as the last minute has arrived. Later flo sees that the routers are silent, and knows that their last reports never came.
	w.Page = &Page{Settings: fake.Settings{S: w.settings}, Questions: w.questions(2 * time.Minute)}
	return w
}

// questions are asked so long after the traffic.
func (w *world) questions(after time.Duration) *query.Querier {
	clock := new(model.TestClock)
	clock.Set(w.truth.To.Add(after))
	return query.New(query.Options{Pool: w.db, Settings: fake.Settings{S: w.settings}, Clock: clock, Directory: fake.Directory{}, Limits: func() query.Limits {
		return query.Limits{Timeout: 20 * time.Second, Memory: 4 << 30, ReadRecords: 1e9, AtOnce: 8, PerAccount: 6, Cores: 4}
	}})
}

// publishedServers reads them from the file that flogen writes for flo import.
func publishedServers(t *testing.T, n *flogen.Network) (out []apitypes.PublishedServer) {
	t.Helper()
	dir := t.TempDir()
	must(t, n.WriteFiles(dir))
	f, err := os.Open(filepath.Join(dir, "published-servers.csv"))
	must(t, err)
	defer func() { _ = f.Close() }()
	rows, err := csv.NewReader(f).ReadAll()
	must(t, err)
	for i, r := range rows[1:] {
		public, err1 := strconv.ParseInt(r[3], 10, 64)
		inner, err2 := strconv.ParseInt(r[5], 10, 64)
		must(t, err1)
		must(t, err2)
		out = append(out, apitypes.PublishedServer{Id: int64(100 + i), Name: r[0], Protocol: 6, PublicAddress: r[2], PublicPort: public, ServerAddress: r[4], ServerPort: inner, From: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)})
	}
	return out
}

func (w *world) site(code string) string {
	for _, s := range w.settings.Sites {
		if s.Code == code {
			return strconv.Itoa(int(s.ID))
		}
	}
	w.t.Fatalf("there is no site %s", code)
	return ""
}

func (w *world) focus(terms ...model.Term) apitypes.Focus {
	return apitypes.Focus{Time: w.period, Selection: terms}
}

func term(field string, values ...string) model.Term { return model.Term{Field: field, Values: values} }
