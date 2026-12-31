package entity

import (
	"fmt"
	"net/netip"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/servers"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// TestThePageOfAnEnterpriseServer: a client of two of its addresses counts once, and what the two exchange is not its use.
func TestThePageOfAnEnterpriseServer(t *testing.T) {
	t.Parallel()
	db := testdb.ClickHouse(t)
	for _, f := range []struct {
		src, dst    string
		from, to    int
		port, bytes int
	}{{"198.18.1.5", "198.18.3.10", 101, 201, 443, 100}, {"198.18.1.5", "198.18.3.11", 101, 201, 443, 200}, {"198.18.2.7", "198.18.3.11", 102, 201, 445, 400}, {"203.0.113.5", "198.18.3.10", 1, 201, 443, 800}, {"198.18.3.10", "198.18.3.11", 201, 201, 5432, 1600}, {"198.18.3.11", "198.18.2.20", 201, 102, 53, 3200}} {
		scope := func(site int) int { return map[bool]int{true: 5, false: 1}[site == 1] }
		testdb.Must(t, chdb.Exec(t.Context(), db, fmt.Sprintf("INSERT INTO flow (time, router, collector, batch, start, end, exported, received, src_addr, dst_addr, src_port, dst_port, src_site, dst_site, src_scope, dst_scope, protocol, bytes, packets, mark, initiator, category) "+
			"SELECT %[1]d, 301, 1, 1, fromUnixTimestamp64Milli(%[1]d * 1000), fromUnixTimestamp64Milli(%[1]d * 1000 + 1000), now64(), now64(), toIPv6('::ffff:%[2]s'), toIPv6('::ffff:%[3]s'), 50000, %[4]d, %[5]d, %[6]d, %[7]d, %[8]d, 6, %[9]d, 1, 1, 1, 104",
			noon.Unix(), f.src, f.dst, f.port, f.from, f.to, scope(f.from), scope(f.to), f.bytes)))
	}
	table, err := servers.New([]servers.Entry{{Server: 501, Range: netip.MustParsePrefix("198.18.3.10/32"), Own: true}, {Server: 501, Range: netip.MustParsePrefix("198.18.3.11/32"), Own: true}})
	testdb.Must(t, err)
	clock := new(model.TestClock)
	clock.Set(noon.Add(30 * time.Minute))
	settings := fake.Settings{S: &model.Settings{Version: 1, Sites: []model.Site{{ID: 101, Code: "S01"}, {ID: 102, Code: "S02"}, {ID: 201, Code: "DC1", Kind: model.DataCenter}}}}
	p := &Pages{Settings: settings, Questions: query.New(query.Options{Pool: db, Settings: settings, Clock: clock, Directory: fake.Directory{Table: *table, Named: []servers.Server{{Number: 501, Name: "Payroll"}}},
		Limits: func() query.Limits {
			return query.Limits{Timeout: time.Minute, Memory: 4 << 30, ReadRecords: 1e9, AtOnce: 8, PerAccount: 6, Cores: 4}
		}})}
	x, err := p.EnterpriseServer(t.Context(), model.Viewer{Key: "account:101", Role: model.ReadOnly}, &apitypes.EnterpriseServer{Id: 501, Name: "Payroll"}, About(model.Focus{Time: apitypes.TimeRange{Last: "1h"}}, "server", "501"))
	testdb.Must(t, err)
	if x.Server.Name != "Payroll" || x.Clients == nil || *x.Clients != 2 || *x.Outside != 1 || *x.Bytes != 1500 || len(x.Services) != 2 || len(x.Sites) != 3 || len(x.Needs) != 1 || x.Needs[0].Server.Address != "198.18.2.20" || *x.Unstarted != 0 {
		t.Errorf("%+v", x)
	}
}
