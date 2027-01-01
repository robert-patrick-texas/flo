package query

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/servers"
)

const payroll, files, archive, oldMail = 501, 502, 503, 504

// farm has servers of each kind: one inside the range of another one, one with ports, one at two sites, and one that ended.
func farm(t *testing.T) *servers.Table {
	t.Helper()
	x, err := servers.New([]servers.Entry{
		{Server: payroll, Range: prefix("198.18.200.5/32"), Protocol: 6, Ports: []servers.PortRange{{From: 443, To: 443}, {From: 50100, To: 50400}}, Public: true, Own: true},
		{Server: payroll, Range: prefix("198.18.1.10/32"), Own: true},
		{Server: files, Range: prefix("198.18.200.0/24"), Own: true},
		{Server: archive, Range: prefix("198.18.2.0/24"), Protocol: 6, Own: true},
		{Server: archive, Range: prefix("198.18.2.10/32"), Protocol: 17, Ports: []servers.PortRange{{From: 53, To: 53}}, Own: true},
		{Server: oldMail, Range: prefix("198.18.5.10/32"), Own: true, To: now.Add(-30 * time.Hour).UnixMilli()},
	})
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// withFarm gives the servers of farm to a Querier, counted from a moment on.
func withFarm(x *servers.Table, since time.Time) func(*Options) {
	return func(o *Options) {
		d := o.Directory.(fake.Directory)
		d.Table = *x
		for id, name := range map[uint32]string{payroll: "Payroll", files: "File server", archive: "Archive", oldMail: "Old mail"} {
			d.Named = append(d.Named, servers.Server{Number: id, Name: name, Slug: model.Slug(name), CountedSince: since})
		}
		slices.SortFunc(d.Named, func(a, b servers.Server) int { return strings.Compare(a.Name, b.Name) })
		o.Directory = d
	}
}

func findOf(x *servers.Table, f *model.Flow) (src, dst uint32) {
	from, _ := f.Span()
	return x.Find(f.Src, f.Protocol, f.SrcPort, from), x.Find(f.Dst, f.Protocol, f.DstPort, from)
}

// byServers is what flo-worker writes: contract/clickhouse/0505_servers.sql.
func byServers(x *servers.Table) []summary {
	return []summary{{"server", "server UInt32, direction UInt8, site UInt32, far_server UInt32, far_site UInt32, category UInt16, initiator UInt8", map[string]int64{"5m": 300, "1h": 3600}, func(f *model.Flow) (out []string) {
		src, dst := findOf(x, f)
		if f.Mark == model.Counted && src != 0 {
			out = append(out, row(src, 2, f.SrcFacts.Site, dst, f.DstFacts.Site, f.Category, uint8(f.Initiator)))
		}
		if f.Mark == model.Counted && dst != 0 {
			out = append(out, row(dst, 1, f.DstFacts.Site, src, f.SrcFacts.Site, f.Category, uint8(f.Initiator)))
		}
		return out
	}}}
}

// markCounted writes a row of server_counted. It is newer than those before.
func markCounted(t *testing.T, p *chpool.Pool, collector, batch, taken int, oldest, until time.Time, mark uint64) {
	t.Helper()
	at := int64(0)
	if batch != taken {
		at = oldest.Unix()
	}
	sql := fmt.Sprintf("INSERT INTO server_counted SELECT %d, %d, %d, %d, %d, %d, toUInt64(max(version)) + 1 FROM server_counted", collector, batch, taken, at, until.Unix(), mark)
	if err := chdb.Exec(t.Context(), p, sql); err != nil {
		t.Fatal(err)
	}
}

// aFarm fills a database: 28 days, two collectors, late batches, and newer ones that nobody counted. busy: some of those are being counted now, and a part
// of them is in the tables already.
func aFarm(t *testing.T, p *chpool.Pool, s *model.Settings, x *servers.Table, busy bool) []talk {
	t.Helper()
	list := append(talks(s, 2500, 28*24*time.Hour, 61), talks(s, 500, 3*time.Hour, 62)...)
	r := rand.New(rand.NewPCG(6, 1))
	parts := map[[2]int][]model.Flow{}
	for _, one := range list {
		batch := 5
		switch {
		case one.to > now.Add(-20*time.Minute).UnixMilli(): // the newest ones
			batch = 6 + r.IntN(4)
		case r.IntN(20) == 0: // late ones of any time
			batch = 8
		}
		key := [2]int{1 + r.IntN(2), batch}
		parts[key] = append(parts[key], one.flows()...)
	}
	oldest := now
	for _, key := range slices.SortedFunc(maps.Keys(parts), func(a, b [2]int) int { return a[0]*100 + a[1] - b[0]*100 - b[1] }) {
		flows := parts[key]
		storeBatch(t, p, flows, key[0], key[1])
		if key[1] > 7 || key[1] > 5 && !busy {
			continue
		}
		if key[1] > 5 { // a half of what is being counted
			for i := range flows {
				from, _ := flows[i].Span()
				if at := time.UnixMilli(from).Truncate(5 * time.Minute); at.Before(oldest) {
					oldest = at
				}
			}
			flows = flows[:len(flows)/2]
		}
		summarize(t, p, flows, byServers(x), key[0], key[1])
	}
	for collector := 1; collector <= 2; collector++ {
		taken := 5
		if busy {
			taken = 7
		}
		markCounted(t, p, collector, 5, taken, oldest, now.Add(-time.Minute), x.Mark())
	}
	healthy(t, p, december(24, 0, 0), at(15, 0), nil)
	return list
}

// serverOf gives the server of each end of a transfer.
func (t talk) servers(x *servers.Table) (src, dst uint32) { return findOf(x, &t.flows()[0]) }

// ofServer is what one server sent and received. What it exchanges with itself counts once, as out.
func ofServer(x *servers.Table, list []talk, id uint32, when model.TimeRange, keep func(talk) bool) (sum [2]uint64) {
	for _, one := range list {
		src, dst := one.servers(x)
		if keep != nil && !keep(one) {
			continue
		}
		n := one.within(when.From.UnixMilli(), when.To.UnixMilli()).Bytes
		switch id {
		case src:
			sum[1] += n
		case dst:
			sum[0] += n
		}
	}
	return sum
}

// TestAServerByTheTableAndByTheRecords asks each question twice. The records know nothing of what is counted, so both must be the bytes that the
// transfers hold.
func TestAServerByTheTableAndByTheRecords(t *testing.T) {
	t.Parallel()
	for _, busy := range []bool{false, true} {
		t.Run(fmt.Sprintf("busy %v", busy), func(t *testing.T) {
			p, s, x := database(t), settings(), farm(t)
			list := aFarm(t, p, s, x, busy)
			table, records := querier(p, s, withFarm(x, now.Add(-28*24*time.Hour).Truncate(24*time.Hour))), querier(p, s, withFarm(x, time.Time{}))
			for _, when := range []model.TimeRange{{From: at(9, 0), To: at(15, 0)}, {From: at(9, 2).Add(1500 * time.Millisecond), To: at(14, 58)}, {From: december(24, 0, 0), To: at(15, 0)}, {From: now.Add(-27 * 24 * time.Hour).Truncate(24 * time.Hour), To: at(15, 0)}} {
				for id, name := range map[uint32]string{payroll: "Payroll", files: "File server", archive: "Archive", oldMail: "Old mail"} {
					want := ofServer(x, list, id, when, nil)
					in := model.Query{View: "counted", Kind: "total", Time: when, Selection: []model.Term{is("server", itoa(id))}}
					a, b := ask(t, table, in), ask(t, records, in)
					if both(a.Total) != want || both(b.Total) != want || a.Info.Resolution == "records" || b.Info.Resolution != "records" {
						t.Errorf("%s from %s: %v by %s and %v by %s, want %v", name, when.From, both(a.Total), a.Info.Resolution, both(b.Total), b.Info.Resolution, want)
					}
					if a.Info.To != when.To || a.Info.From != when.From {
						t.Errorf("%s is about %s to %s", name, a.Info.From, a.Info.To)
					}
				}
				for i, terms := range [][]model.Term{{is("server", "501", "502")}, {is("near.server", "501")}, {is("far.server", "501")}, {is("site", "101"), is("server", "501")}, {is("near.server", "501"), is("far.server", "502")},
					{is("server", "501"), isNot("server", "502")}, {is("src.server", "501")}, {is("server", "502"), is("app", "102"), is("initiator", "far")}, {is("region", "101"), is("far.server", "501", "502")}} {
					by := [][]string{{"app"}, {"near.site", "far.site"}, {"initiator"}}[i%3]
					in := model.Query{View: "counted", Kind: "ranking", GroupBy: by, Limit: 100, Time: when, Selection: terms}
					sameRows(t, fmt.Sprint(terms, by), ask(t, table, in), ask(t, records, in))
				}
			}
			in := model.Query{View: "counted", Kind: "series", GroupBy: []string{"near.site"}, Step: 3600, Time: model.TimeRange{From: december(25, 0, 0), To: at(15, 0)}, Selection: []model.Term{is("server", "501")}}
			a, b := ask(t, table, in), ask(t, records, in)
			sameRows(t, "points", a, b)
			for i := range a.Total.PointsIn {
				if number(a.Total.PointsIn[i]) != number(b.Total.PointsIn[i]) || number(a.Total.PointsOut[i]) != number(b.Total.PointsOut[i]) {
					t.Errorf("point %d differs", i)
				}
			}
		})
	}
}

// rowsOf gives the amounts of each row by its keys.
func rowsOf(a *model.Answer) map[string][2]uint64 {
	out := map[string][2]uint64{"total": both(a.Total)}
	for _, r := range a.Rows {
		key := ""
		for _, k := range r.Key {
			key += k.Id + " "
		}
		out[key] = both(r)
	}
	return out
}

func sameRows(t *testing.T, what string, a, b *model.Answer) {
	t.Helper()
	if x, y := rowsOf(a), rowsOf(b); !maps.Equal(x, y) {
		t.Errorf("%s:\n%s %v\n%s %v", what, a.Info.Resolution, x, b.Info.Resolution, y)
	}
}

// TestAChartByServer: the rows with a server and the one without are all of the traffic.
func TestAChartByServer(t *testing.T) {
	p, s, x := database(t), settings(), farm(t)
	list := aFarm(t, p, s, x, false)
	q := querier(p, s, withFarm(x, now.Add(-28*24*time.Hour).Truncate(24*time.Hour)))
	for _, when := range []model.TimeRange{{From: at(9, 0), To: at(14, 0)}, {From: december(3, 0, 0), To: at(12, 0)}} {
		for _, terms := range [][]model.Term{nil, {is("site", "101")}, {is("app", "102"), isNot("site", "102")}, {is("initiator", "far")}} {
			for _, name := range []string{"near.server", "far.server", "src.server", "dst.server"} {
				in := model.Query{View: "counted", Kind: "ranking", GroupBy: []string{name}, Limit: 100, Time: when, Selection: terms}
				a := ask(t, q, in)
				in.GroupBy, in.Kind = nil, "total"
				all := ask(t, q, in)
				sum := [2]uint64{}
				for _, r := range a.Rows {
					sum[0], sum[1] = sum[0]+both(r)[0], sum[1]+both(r)[1]
				}
				if both(a.Total) != both(all.Total) || sum != both(all.Total) || a.Info.Resolution == "records" {
					t.Errorf("%v by %s from %s: the rows are %v and their total %v, want %v", terms, name, a.Info.Resolution, sum, both(a.Total), both(all.Total))
				}
			}
		}
		// The late batches are not counted yet, and are in the total alone.
		a := ask(t, q, model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"near.server"}, BothEnds: true, Limit: 100, Time: when})
		if !a.BothEnds || slices.ContainsFunc(a.Rows, func(r model.Row) bool { return r.Key[0].Id == "0" }) || len(a.Rows) < 3 {
			t.Errorf("%d servers, want 3 or 4 and no row without one: %v", len(a.Rows), rowsOf(a))
		}
		for _, r := range a.Rows {
			var id uint32
			fmt.Sscan(r.Key[0].Id, &id)
			most := ofServer(x, list, id, when, nil)
			if got := both(r); got[0] > most[0] || got[1] > most[1] || got[0] < most[0]/2 {
				t.Errorf("%s: %v, and all of it is %v", r.Key[0].Name, got, most)
			}
		}
	}
	var file strings.Builder
	in := model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"near.server"}, BothEnds: true, Time: lastHours(3)}
	if _, _, err := q.Export(t.Context(), reader, apitypes.ExportRequest{Format: "csv", Query: in}, &file); err != nil || !strings.Contains(file.String(), "501,Payroll,") || !strings.Contains(file.String(), "is in both rows") {
		t.Errorf("the file has %q (%v)", file.String(), err)
	}
	in.Kind, in.BothEnds, in.Step = "series", false, 900
	points := ask(t, q, in)
	for i, all := range points.Total.PointsIn {
		sum := number(points.Rest.Row.PointsIn[i])
		for _, r := range points.Rows {
			sum += number(r.PointsIn[i])
		}
		if sum != number(all) {
			t.Errorf("point %d: the rows have %d, and the total %d", i, sum, number(all))
		}
	}
	a := ask(t, q, model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"near.server"}, Time: model.TimeRange{Last: "1h"}})
	if want := at(14, 55); a.Info.To != want {
		t.Errorf("it ends at %s, want %s", a.Info.To, want)
	}
}

// TestBothEnds: each host, site and server of a list has all of its own traffic, as on its own page.
func TestBothEnds(t *testing.T) {
	p, s, x := database(t), settings(), farm(t)
	list := talks(s, 1200, 20*time.Hour, 71)
	list = append(list, between(s, "198.18.1.10", "198.18.1.11", at(13, 0), 5_000_000_000), between(s, "198.18.99.9", "198.18.200.5", at(13, 0), 7_000_000), between(s, "10.9.9.9", "198.18.200.5", at(12, 0), 9_000_000),
		between(s, "198.18.1.10", "239.1.1.1", at(12, 0), 4_000_000), between(s, "198.18.1.10", "198.51.100.8", at(12, 0), 3_000_000)) // multicast, and the firewall, are no hosts
	flows := counted(list)
	store(t, p, flows)
	summarize(t, p, flows, byServers(x), 1, 1)
	markCounted(t, p, 1, 1, 1, now, now, x.Mark())
	healthy(t, p, december(25, 0, 0), at(15, 0), nil)
	q := querier(p, s, withFarm(x, december(1, 0, 0)))
	when := model.TimeRange{From: at(8, 0), To: at(14, 0)}
	for _, field := range []string{"host", "site", "server"} {
		for _, more := range [][]model.Term{nil, {is("app", "102")}, {is("protocol", "6")}, {is("initiator", "unknown")}, {is("dst.site", "101")}} {
			for _, measure := range []apitypes.Measure{"bytes", "packets", "hosts"} {
				if field == "server" && (measure == "hosts" || more != nil && more[0].Field != "app") {
					continue
				}
				for _, dir := range []apitypes.QueryDirection{"", "in", "out"} {
					bothOf(t, q, field, model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"near." + field}, BothEnds: true, Limit: 100, Measure: measure, Direction: dir, Time: when, Selection: more, Compare: apitypes.Compare{With: "previous"}})
				}
			}
		}
	}
	for _, field := range []string{"near.host", "near.site", "near.server"} {
		for _, r := range ask(t, q, model.Query{View: "counted", Kind: "ranking", GroupBy: []string{field}, BothEnds: true, Trend: true, Time: when}).Rows {
			sum := uint64(0)
			for _, point := range r.Trend {
				sum += number(point)
			}
			if sum != both(r)[0]+both(r)[1] {
				t.Errorf("%s %s: its line has %d, and the row %v", field, r.Key[0].Name, sum, both(r))
			}
		}
	}
	// A selection that says which end is near changes nothing.
	for _, terms := range [][]model.Term{{is("site", "101")}, {is("far.site", "201")}, {is("server", "501")}, {is("label", "101")}} {
		in := model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"near.host"}, Limit: 100, Time: when, Selection: terms}
		plain := ask(t, q, in)
		in.BothEnds = true
		if a := ask(t, q, in); a.BothEnds || !maps.Equal(rowsOf(a), rowsOf(plain)) {
			t.Errorf("%v: %v at both ends (%v), and %v", terms, rowsOf(a), a.BothEnds, rowsOf(plain))
		}
	}
}

// bothOf holds each row of a list against the page of the same thing, and the rest against the rows that a short list leaves out.
func bothOf(t *testing.T, q *Querier, field string, in model.Query) {
	t.Helper()
	what := fmt.Sprintf("%s by %s with %v, %q", in.Measure, field, in.Selection, in.Direction)
	a := ask(t, q, in)
	if !a.BothEnds || len(a.Rows) < 3 && in.Selection == nil {
		t.Fatalf("%s: %d rows, both ends %v", what, len(a.Rows), a.BothEnds)
	}
	sum := func(a *model.Answer) (n uint64) {
		for _, r := range append(slices.Clone(a.Rows), a.Rest.Row) {
			n += both(r)[0] + both(r)[1]
		}
		return n
	}
	for _, r := range a.Rows {
		id := r.Key[0].Id
		if field == "site" && (id == "1" || id == "3") || field == "host" && !strings.HasPrefix(id, "198.18.") && !strings.HasPrefix(id, "10.") || id == "0" {
			t.Errorf("%s: %s has a row", what, id)
		}
		page := ask(t, q, model.Query{View: "counted", Kind: "total", Measure: in.Measure, Direction: in.Direction, Time: in.Time, Selection: append(slices.Clone(in.Selection), is(field, id)), Compare: in.Compare})
		if both(r) != both(page.Total) || number(r.BeforeIn) != number(page.Total.BeforeIn) || number(r.BeforeOut) != number(page.Total.BeforeOut) {
			t.Errorf("%s: %s has %v in the list (%s), and %v on its page (%s)", what, r.Key[0].Name, both(r), a.Info.Resolution, both(page.Total), page.Info.Resolution)
		}
	}
	plain := in
	plain.BothEnds = false
	if x := ask(t, q, plain); both(x.Total) != both(a.Total) || x.BothEnds {
		t.Errorf("%s: the total is %v, and %v without both ends", what, both(a.Total), both(x.Total))
	}
	in.Limit = 2
	if short := ask(t, q, in); in.Measure != "hosts" && sum(short) != sum(a) || int(short.Rest.Count)+len(short.Rows) != len(a.Rows) {
		t.Errorf("%s: two rows and the rest are %d, and all rows %d", what, sum(short), sum(a))
	}
}
