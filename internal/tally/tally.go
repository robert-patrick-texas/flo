// Package tally says how far flo-worker counted the tables that it fills from the stored flow records: the traffic by server, Host pairs, and the
// outside of VPNs and partners. It is the table counted of contract/clickhouse/0506_pairs.sql, and for the servers server_counted. flo-worker writes a
// row before and after new batches, and the query layer and the page VPN and partners read it. 0505_servers.sql says how a question joins such a table
// with the records.
package tally

import (
	"context"
	"fmt"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"
)

// What is a thing that is counted.
type What string

const (
	Servers What = "servers" // server_5m and server_1h. Its rows have a table of their own
	Pairs   What = "pairs"   // host_pair_1h
	Tunnels What = "tunnels" // tunnel_5m and tunnel_1h
)

// State is how far one collector is counted. The columns of the table have the same names, and say more.
type State struct {
	Collector     uint16
	Batch, Taken  uint64
	Oldest, Until uint32 // in seconds. Until is 0 while the stored days were never counted
	Rule          uint64
	Version       uint64 // 0: there is no row yet. See New
}

// Do runs one statement on the flow database, such as chpool.Pool.Do.
type Do func(context.Context, ch.Query) error

// Read gives the state of each collector, by its number. A collector that is not there has not been counted.
func Read(ctx context.Context, do Do, what What) (map[uint16]State, error) {
	out := map[uint16]State{}
	var collector proto.ColUInt16
	var batch, taken, mark, version proto.ColUInt64
	var oldest, until proto.ColUInt32
	rule, from := "rule", "counted FINAL WHERE what = {what:String}"
	if what == Servers {
		rule, from = "servers", "server_counted FINAL WHERE {what:String} != ''"
	}
	err := do(ctx, ch.Query{
		Body:       "SELECT collector, batch, taken, toUnixTimestamp(oldest) AS begins, toUnixTimestamp(until) AS ends, " + rule + " AS mark, version FROM " + from,
		Parameters: ch.Parameters(map[string]any{"what": string(what)}),
		Result: proto.Results{{Name: "collector", Data: &collector}, {Name: "batch", Data: &batch}, {Name: "taken", Data: &taken}, {Name: "begins", Data: &oldest},
			{Name: "ends", Data: &until}, {Name: "mark", Data: &mark}, {Name: "version", Data: &version}},
		OnResult: func(context.Context, proto.Block) error {
			for i, n := range collector {
				out[n] = State{n, batch[i], taken[i], oldest[i], until[i], mark[i], version[i]}
			}
			return nil
		}})
	if err != nil {
		return nil, fmt.Errorf("the flow database does not say how far the %s are counted: %w", what, err)
	}
	return out, nil
}

// era is how many versions a count has. When it is forgotten, the next one begins with the next multiple. So whatever flo-worker still writes of the old
// one counts for nothing, in whatever order the rows come.
const era = 1 << 32

// Era is another number after the count was forgotten.
func (s State) Era() uint64 { return s.Version / era }

// New says that nothing is counted yet, or that the count was forgotten.
func (s State) New() bool { return s.Version%era == 0 }

// Forget is the statement that takes back how far a kind of the table counted is, for all collectors: it begins as after an update then. Whoever empties
// a table of the kind does this first. Else flo-worker would take the empty table for counted.
func Forget(what What) string {
	return fmt.Sprintf("INSERT INTO counted (what, collector, batch, taken, oldest, until, rule, version) SELECT what, collector, 0, 0, toDateTime(0, 'UTC'), toDateTime(0, 'UTC'), 0, (intDiv(max(version), %[1]d) + 1) * %[1]d "+
		"FROM counted WHERE what = '%[2]s' GROUP BY what, collector", era, what)
}

// Insert is the statement that stores a state. Whoever writes it gives it a version one higher than that of before.
func Insert(what What, s State) string {
	into, first := "counted (what, collector, batch, taken, oldest, until, rule, version)", "'"+string(what)+"', "
	if what == Servers {
		into, first = "server_counted (collector, batch, taken, oldest, until, servers, version)", ""
	}
	return fmt.Sprintf("INSERT INTO %s SELECT %stoUInt16(%d), toUInt64(%d), toUInt64(%d), toDateTime(%d, 'UTC'), toDateTime(%d, 'UTC'), toUInt64(%d), toUInt64(%d)",
		into, first, s.Collector, s.Batch, s.Taken, s.Oldest, s.Until, s.Rule, s.Version)
}
