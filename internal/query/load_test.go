package query

import (
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// load writes rows of TSV to a table.
func load(t *testing.T, p *chpool.Pool, table, columns string, rows []string) {
	t.Helper()
	if len(rows) == 0 {
		return
	}
	var names []string
	for _, c := range strings.Split(columns, ", ") {
		names = append(names, strings.Fields(c)[0])
	}
	for len(rows) > 0 {
		n := min(len(rows), 20_000)
		err := chdb.Exec(t.Context(), p, "INSERT INTO "+table+" ("+strings.Join(names, ", ")+") SELECT * FROM format(TSV, '"+columns+"', {data:String})",
			proto.Parameter{Key: "data", Value: quote(tsv(strings.Join(rows[:n], "\n")))})
		if err != nil {
			t.Fatal(table, err)
		}
		rows = rows[n:]
	}
}

func row(values ...any) string {
	var out []string
	for _, v := range values {
		switch x := v.(type) {
		case netip.Addr:
			out = append(out, mapped(x))
		case time.Duration: // ms since 1970, for a DateTime64
			out = append(out, fmt.Sprintf("%d.%03d", x/1000, x%1000))
		default:
			out = append(out, fmt.Sprint(x))
		}
	}
	return strings.Join(out, "\t")
}

const flowColumns = "time UInt32, router UInt32, collector UInt16, batch UInt64, start DateTime64(3), end DateTime64(3), exported DateTime64(3), received DateTime64(3), stored UInt32, clock_shift Int64, " +
	"src_addr IPv6, dst_addr IPv6, src_port UInt16, dst_port UInt16, src_range UInt32, dst_range UInt32, src_site UInt32, dst_site UInt32, src_scope UInt8, dst_scope UInt8, src_class UInt8, dst_class UInt8, src_as UInt32, dst_as UInt32, " +
	"ip_version UInt8, protocol UInt8, tcp_flags UInt16, dscp UInt8, next_hop IPv6, bytes UInt64, packets UInt64, in_if UInt32, out_if UInt32, in_role UInt8, category UInt16, rule UInt32, initiator UInt8, tags Array(UInt32), mark UInt8, settings UInt32"

func flowRow(f *model.Flow) string {
	from, _ := f.Span()
	tags := "[]"
	if len(f.Tags) > 0 {
		tags = "[" + strings.Trim(strings.Join(strings.Fields(fmt.Sprint(f.Tags)), ","), "[]") + "]"
	}
	ms := func(n int64) time.Duration { return time.Duration(n) }
	hop := f.NextHop
	if !hop.IsValid() {
		hop = netip.IPv6Unspecified()
	}
	return row(from/1000, f.Router, 1, 1, ms(f.Start), ms(f.End), ms(f.Exported), ms(f.Received), f.Received/1000, f.ClockShift,
		f.Src, f.Dst, f.SrcPort, f.DstPort, f.SrcFacts.Range, f.DstFacts.Range, f.SrcFacts.Site, f.DstFacts.Site, uint8(f.SrcFacts.Scope), uint8(f.DstFacts.Scope), uint8(f.SrcFacts.Class), uint8(f.DstFacts.Class), f.SrcFacts.AS, f.DstFacts.AS,
		4, f.Protocol, f.TCPFlags, f.DSCP, hop, f.Bytes, f.Packets, f.InIf, f.OutIf, uint8(f.InRole), f.Category, f.Rule, uint8(f.Initiator), tags, uint8(f.Mark), f.Settings)
}

// summary is one table that the collector fills beside the records, by the rules of 0002_summaries.sql.
type summary struct {
	name, columns string
	steps         map[string]int64 // suffix to seconds
	rows          func(*model.Flow) []string
}

var summaries = []summary{
	{"interface", "router UInt32, interface UInt32, direction UInt8, category UInt16, dscp UInt8", map[string]int64{"1m": 60, "1h": 3600}, func(f *model.Flow) []string {
		return []string{row(f.Router, f.InIf, 1, f.Category, f.DSCP), row(f.Router, f.OutIf, 2, f.Category, f.DSCP)}
	}},
	{"site_pair", "src_site UInt32, dst_site UInt32, category UInt16, initiator UInt8", map[string]int64{"1m": 60, "1h": 3600}, func(f *model.Flow) []string {
		return only(f.Mark == model.Counted, row(f.SrcFacts.Site, f.DstFacts.Site, f.Category, uint8(f.Initiator)))
	}},
	{"range_pair", "src_range UInt32, dst_range UInt32, src_site UInt32, dst_site UInt32, src_scope UInt8, dst_scope UInt8, src_class UInt8, dst_class UInt8, category UInt16, initiator UInt8", map[string]int64{"5m": 300, "1h": 3600}, func(f *model.Flow) []string {
		s, d := f.SrcFacts, f.DstFacts
		return only(f.Mark == model.Counted, row(s.Range, d.Range, s.Site, d.Site, uint8(s.Scope), uint8(d.Scope), uint8(s.Class), uint8(d.Class), f.Category, uint8(f.Initiator)))
	}},
	{"outside", "mark UInt8, site UInt32, direction UInt8, provider UInt32, asn UInt32, category UInt16", map[string]int64{"5m": 300, "1h": 3600}, func(f *model.Flow) []string {
		s, d := f.SrcFacts, f.DstFacts
		list := func(n uint32) uint32 {
			if n == microsoft {
				return n
			}
			return 1
		}
		switch {
		case f.Mark == model.Kept || f.Mark == model.Extra:
			return nil
		case d.Scope.Outside() || (f.Mark == model.Outside && !s.Scope.Outside()):
			return []string{row(uint8(f.Mark), s.Site, 2, list(d.Range), d.AS, f.Category)}
		case s.Scope.Outside():
			return []string{row(uint8(f.Mark), d.Site, 1, list(s.Range), s.AS, f.Category)}
		}
		return nil
	}},
	{"host", "site UInt32, far_site UInt32, host IPv6, direction UInt8", map[string]int64{"5m": 300}, func(f *model.Flow) []string {
		var out []string
		if f.Mark == model.Counted && f.SrcFacts.Scope.Enterprise() {
			out = append(out, row(f.SrcFacts.Site, f.DstFacts.Site, f.Src, 2))
		}
		if f.Mark == model.Counted && f.DstFacts.Scope.Enterprise() {
			out = append(out, row(f.DstFacts.Site, f.SrcFacts.Site, f.Dst, 1))
		}
		return out
	}},
}

func only(yes bool, s string) []string {
	if yes {
		return []string{s}
	}
	return nil
}

// store writes flows to every table, as the collector would.
func store(t *testing.T, p *chpool.Pool, flows []model.Flow) {
	t.Helper()
	storeBatch(t, p, flows, 1, 1)
}

func storeBatch(t *testing.T, p *chpool.Pool, flows []model.Flow, collector, batch int) {
	t.Helper()
	var rows []string
	for i := range flows {
		rows = append(rows, strings.Replace(flowRow(&flows[i]), "\t1\t1\t", fmt.Sprintf("\t%d\t%d\t", collector, batch), 1)) // behind time and router
	}
	load(t, p, "flow", flowColumns, rows)
	summarize(t, p, flows, summaries, collector, batch)
}

// summarize adds flows to some tables.
func summarize(t *testing.T, p *chpool.Pool, flows []model.Flow, into []summary, collector, batch int) {
	t.Helper()
	var rows []string
	for _, s := range into {
		for suffix, step := range s.steps {
			sums := map[string][3]uint64{}
			for i := range flows {
				f := &flows[i]
				if f.Mark == model.Extra {
					continue
				}
				from, to := f.Span()
				for cell := from / (step * 1000) * step; cell*1000 <= max(to-1, from); cell += step {
					a, z := cell*1000, (cell+step)*1000
					first := uint64(0)
					if from >= a && from < z {
						first = 1
					}
					for _, k := range s.rows(f) {
						key := row(cell, k)
						v := sums[key]
						b, n := share(f.Bytes, from, to, a, z), share(f.Packets, from, to, a, z)
						if from == to { // no time at all: all of it is in this step
							b, n = f.Bytes, f.Packets
						}
						sums[key] = [3]uint64{v[0] + b, v[1] + n, v[2] + first}
					}
				}
			}
			rows = rows[:0]
			for k, v := range sums {
				rows = append(rows, row(k, v[0], v[1], v[2], batch, collector))
			}
			load(t, p, s.name+"_"+suffix, "time UInt32, "+s.columns+", bytes UInt64, packets UInt64, flows UInt64, batch UInt64, collector UInt16", rows)
		}
	}
}

// healthy writes that every router reported in each minute. broken gives the share of a site's own traffic, or -1 for
// no row; nil: 1 always.
func healthy(t *testing.T, p *chpool.Pool, from, to time.Time, broken func(site uint32, d model.Direction, at time.Time) float64) {
	t.Helper()
	var cov, health, ran []string
	for at := from; at.Before(to); at = at.Add(time.Minute) {
		ran = append(ran, row(at.Unix(), 1))
		for _, site := range []uint32{s01, s02, s05, dc1} {
			for _, d := range []model.Direction{model.In, model.Out} {
				share := 1.0
				if broken != nil {
					share = broken(site, d, at)
				}
				if share >= 0 {
					cov = append(cov, row(at.Unix(), site, uint8(d), 1, 1, 1, share))
				}
			}
		}
		for router, site := range map[uint32]uint32{r01: s01, r02: s02, r05: s05, hub: dc1, inside: dc1, edge: dc1} {
			on := broken == nil || router == edge || broken(site, model.Out, at) > 0
			health = append(health, row(at.Unix(), router, site, 1, on, 100, 1))
		}
	}
	load(t, p, "collector_1m", "time UInt32, collector UInt16", ran)
	load(t, p, "coverage_1m", "time UInt32, site UInt32, direction UInt8, collector UInt16, expected UInt16, reporting UInt16, share Float32", cov)
	load(t, p, "router_1m", "time UInt32, router UInt32, site UInt32, collector UInt16, reporting Bool, records UInt64, sampling UInt32", health)
}

// querier asks as an operator would, at the time now.
func querier(p *chpool.Pool, s *model.Settings, change ...func(*Options)) *Querier {
	clock := new(model.TestClock)
	clock.Set(now)
	o := Options{Pool: p, Settings: fake.Settings{S: s}, Clock: clock, Limits: func() Limits { // the time is for a slow machine: a test of the limit sets its own
		return Limits{Timeout: 2 * time.Minute, Memory: 4 << 30, ReadRecords: 1e9, AtOnce: 16, PerAccount: 6, Cores: 4, ExportRows: 1e6, ExportSize: 1 << 30}
	}, Directory: fake.Directory{Hosts: map[netip.Addr]string{ip("198.18.1.10"): "s01-ws-010.example.com"}, AS: map[uint32]string{64500: "Example Cloud", 64501: "Example Suite"}}}
	for _, c := range change {
		c(&o)
	}
	return New(o)
}

var operator = model.Viewer{Key: "account:100", Account: 100, Name: "Example Operator", Role: model.Operator}
var reader = model.Viewer{Key: "account:101", Account: 101, Name: "Example Reader", Role: model.ReadOnly}

// database gives a test tables of its own, so the tests run side by side.
func database(t *testing.T) *chpool.Pool {
	t.Helper()
	t.Parallel()
	return testdb.ClickHouse(t)
}
