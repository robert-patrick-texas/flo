package query

import (
	"cmp"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func pairsList(t *testing.T, q *Querier, v model.Viewer, in apitypes.HostPairsQuery) *apitypes.HostPairs {
	t.Helper()
	out, err := q.HostPairs(t.Context(), v, in)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func listProbes(t *testing.T) (out []probe) {
	orders := []apitypes.HostPairsQueryOrder{"", "bytes", "-sent", "received", "-hours", "first", "-last", "sent"}
	for i, sel := range pairSelections() {
		for j := range 2 {
			when, v := pairPeriods()[(i+2*j)%len(pairPeriods())], []model.Viewer{operator, reader}[(i+j)%2]
			in := apitypes.HostPairsQuery{Selection: sel.terms, Time: when.time, Limit: 30, Order: orders[(i+j)%len(orders)]}
			out = append(out, probe{fmt.Sprintf("the list, %s, %s, %q, %s", sel.name, when.name, in.Order, v.Key), func(q *Querier) (any, *model.Info, error) {
				a, err := q.HostPairs(t.Context(), v, in)
				if err != nil {
					return nil, nil, err
				}
				a.Info.TookMs = 0
				return a, &a.Info, nil
			}})
		}
	}
	return out
}

// pairKey names a row of the list, and pairSum is what it says.
type pairKey struct {
	client, server string
	app            string
	known          bool
}

type pairSum struct {
	sent, received uint64
	hours          int
	first, last    int64
}

// plainPairs adds up the transfers one by one, for a host. The zero address: for all.
func plainPairs(list []talk, host netip.Addr, from, to int64) map[pairKey]pairSum {
	out, hours := map[pairKey]pairSum{}, map[pairKey]map[int64]bool{}
	for _, x := range list {
		if host.IsValid() && x.src.addr != host && x.dst.addr != host || x.from >= to || x.to <= from && x.from < from ||
			!slices.ContainsFunc(x.flows(), func(f model.Flow) bool { return f.Mark == model.Counted }) { // no router counts what the Internet sends to a data center here
			continue
		}
		away := x.started == model.BySource || x.started == model.ByUnknown && x.src.addr.Compare(x.dst.addr) <= 0
		k := pairKey{x.src.addr.String(), x.dst.addr.String(), itoa(x.app), x.started != model.ByUnknown}
		n := x.within(from, to).Bytes
		sum := out[k]
		if !away {
			k.client, k.server = k.server, k.client
			sum = out[k]
			sum.received += n
		} else {
			sum.sent += n
		}
		if hours[k] == nil {
			hours[k] = map[int64]bool{}
		}
		for h := max(x.from, from) / hour; h <= (max(min(x.to, to), max(x.from, from)+1)-1)/hour; h++ {
			hours[k][h] = true
		}
		all := slices.Collect(maps.Keys(hours[k]))
		sum.hours, sum.first, sum.last = len(all), slices.Min(all), slices.Max(all)
		out[k] = sum
	}
	return out
}

func rowsOfPairs(items []apitypes.HostPair) map[pairKey]pairSum {
	out := map[pairKey]pairSum{}
	for _, x := range items {
		out[pairKey{x.Client.Id, x.Server.Id, x.Application.Id, x.Known}] = pairSum{uint64(x.Sent), uint64(x.Received), int(x.Hours), x.First.UnixMilli() / hour, x.Last.UnixMilli() / hour}
	}
	return out
}

// TestTheListOfHostPairs holds the list against the transfers themselves: the bytes, the hours, and who is the client.
func TestTheListOfHostPairs(t *testing.T) {
	p, s, list := met(t, true)
	q := pairsFirst(p, s)
	for _, when := range pairPeriods()[:5] {
		from, to, err := model.Resolve(when.time, model.Settled(now), time.UTC)
		if err != nil {
			t.Fatal(err)
		}
		for _, host := range []string{"198.18.2.10", "198.18.200.5", "203.0.113.5", ""} {
			in, near := apitypes.HostPairsQuery{Time: when.time, Limit: 1000}, netip.Addr{}
			if host != "" {
				in.Selection, near = []model.Term{is("near.host", host)}, ip(host)
			}
			a := pairsList(t, q, operator, in)
			want := plainPairs(list, near, from.UnixMilli(), to.UnixMilli())
			if got := rowsOfPairs(a.Items); !maps.Equal(got, want) || a.Total != int64(len(want)) || a.Info.From != from || a.Info.To != to {
				t.Errorf("%q, %s: %d of %d rows from %s to %s, want %d", host, when.name, len(got), a.Total, a.Info.From, a.Info.To, len(want))
				for k, w := range want {
					if got[k] != w {
						t.Errorf("%v: %v, want %v", k, got[k], w)
						break
					}
				}
			}
		}
	}
	pagesOfPairs(t, q)
	refusedPairs(t, q)
}

// pagesOfPairs reads the list in short pages, in every order, for one chosen host and for two. By sent and received the chosen host counts, and not the client.
func pagesOfPairs(t *testing.T, q *Querier) {
	t.Helper()
	for _, chosen := range [][]string{{"198.18.200.5"}, {"198.18.200.5", "198.18.2.10"}} {
		own := func(x apitypes.HostPair) (sent, received float64) { // as sideOf on the page
			if slices.Contains(chosen, x.Server.Id) && !slices.Contains(chosen, x.Client.Id) {
				return x.Received, x.Sent
			}
			return x.Sent, x.Received
		}
		for column, of := range map[string]func(apitypes.HostPair) float64{"bytes": func(x apitypes.HostPair) float64 { return x.Sent + x.Received }, "sent": func(x apitypes.HostPair) float64 { n, _ := own(x); return n },
			"received": func(x apitypes.HostPair) float64 { _, n := own(x); return n }, "hours": func(x apitypes.HostPair) float64 { return float64(x.Hours) },
			"first": func(x apitypes.HostPair) float64 { return float64(x.First.Unix()) }, "last": func(x apitypes.HostPair) float64 { return float64(x.Last.Unix()) }} {
			for _, sign := range []string{"", "-"} {
				in := apitypes.HostPairsQuery{Selection: []model.Term{is("host", chosen...)}, Time: model.TimeRange{Last: "2d"}, Limit: 7, Order: apitypes.HostPairsQueryOrder(sign + column)}
				var all []apitypes.HostPair
				for {
					a := pairsList(t, q, operator, in)
					all = append(all, a.Items...)
					if in.Cursor = a.Next; in.Cursor == "" {
						if a.Total != int64(len(all)) || len(rowsOfPairs(all)) != len(all) || len(all) < 15 {
							t.Errorf("%v, %s: %d rows on all pages, %d of them different, and the total is %d", chosen, in.Order, len(all), len(rowsOfPairs(all)), a.Total)
						}
						break
					}
				}
				if !slices.IsSortedFunc(all, func(a, b apitypes.HostPair) int {
					if sign == "-" {
						a, b = b, a
					}
					return cmp.Compare(of(a), of(b))
				}) {
					t.Errorf("%v: not by %s", chosen, in.Order)
				}
			}
		}
	}
}

func refusedPairs(t *testing.T, q *Querier) {
	t.Helper()
	for name, in := range map[string]apitypes.HostPairsQuery{"no limit": {Limit: 1001}, "a size": {Selection: []model.Term{{Field: "bytes", Op: "over", Values: []string{"5"}}}}, "a cursor": {Cursor: "x"}, "a threat": {Selection: []model.Term{is("class", "threat")}}} {
		in.Time = model.TimeRange{Last: "1h"}
		if _, err := q.HostPairs(t.Context(), reader, in); err == nil {
			t.Errorf("%s: it has an answer", name)
		}
	}
}

// TestAWatchedRangeInTheList: a reader sees the range around a watched one, and no class that says more. An operator sees both.
func TestAWatchedRangeInTheList(t *testing.T) {
	p, s := database(t), settings()
	const secret = 1500
	s.Ranges = append(s.Ranges, model.Range{Number: secret, Prefix: prefix("203.0.113.200/32"), Parent: model.RangeInternet, Since: begin.AddDate(-1, 0, 0), Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassInternet | model.ClassThreat, WatchOnly: true})
	store(t, p, counted([]talk{between(s, "198.18.1.10", "203.0.113.200", at(12, 0), 5000)}))
	pairUp(t, p, "1")
	markPairs(t, p, 1, 1, 1, now)
	healthy(t, p, at(8, 0), at(15, 0), nil)
	in := apitypes.HostPairsQuery{Selection: []model.Term{is("near.host", "198.18.1.10")}, Time: model.TimeRange{From: at(10, 0), To: at(14, 0)}}
	q := pairsFirst(p, s)
	for v, want := range map[*model.Viewer][2]string{&operator: {itoa(secret), "threat"}, &reader: {itoa(model.RangeInternet), "internet"}} {
		a := pairsList(t, q, *v, in)
		if len(a.Items) != 1 || a.Items[0].Server.Id != "203.0.113.200" || a.Items[0].Server.Range.Id != want[0] || a.Items[0].Server.Class != want[1] || a.Info.Resolution != "hour" || a.Items[0].Client.Name != "s01-ws-010.example.com" {
			t.Errorf("%s: %+v", v.Key, a)
		}
	}
}

// TestHostPairsPastTheRecords: the days without records come from the table alone, and the answer says so.
func TestHostPairsPastTheRecords(t *testing.T) {
	p, s := database(t), settings()
	var list []talk
	for day := 5; day <= 26; day++ {
		x := between(s, "198.18.1.10", "198.18.200.5", december(day, 9, 10), 1000)
		y := between(s, "198.18.1.10", fmt.Sprintf("203.0.113.%d", 100+day), december(day, 9, 20), 50)
		list = append(list, x, y)
	}
	store(t, p, counted(list))
	pairUp(t, p, "1")
	markPairs(t, p, 1, 1, 1, now)
	healthy(t, p, december(5, 0, 0), at(15, 0), nil)
	for day := 5; day < 20; day++ {
		if err := chdb.Exec(t.Context(), p, fmt.Sprintf("ALTER TABLE flow DROP PARTITION 202612%02d", day)); err != nil {
			t.Fatal(err)
		}
	}
	q := querier(p, s, withPairs)
	when := model.TimeRange{From: december(6, 0, 0), To: at(15, 0)}
	near := []model.Term{is("near.host", "198.18.1.10")}
	a := pairsList(t, q, reader, apitypes.HostPairsQuery{Selection: near, Time: when})
	if n := mostReadsOfPairs(t, p); n != 1 {
		t.Errorf("one statement reads the table %d times for one host, want once for both directions", n)
	}
	if a.Total != 22 || a.Items[0].Sent != 21_000 || a.Items[0].Hours != 21 || !a.Items[0].First.Equal(december(6, 9, 0)) || a.Info.From != when.From || !slices.Contains(a.Info.Coverage.Notes, "The flow records are kept since December 20, 01:00. What was before comes from Host pairs, by the hour.") {
		t.Errorf("%+v", a)
	}
	both := ask(t, q, model.Query{View: "counted", Kind: "series", Step: 3600, Time: when, Selection: append(near, is("far.host", "198.18.200.5"))})
	if number(both.Total.Out) != 21_000 || both.Info.From != when.From || both.Info.Resolution != "hour" {
		t.Errorf("two hosts by the hour: %+v", both.Info)
	}
	hosts := ask(t, q, model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"near.host"}, Measure: "hosts", Time: when})
	if number(hosts.Rows[0].Out) != 22 || hosts.Info.From != when.From {
		t.Errorf("%d hosts since %s", number(hosts.Rows[0].Out), hosts.Info.From)
	}
	// What needs a port says that it is no longer kept.
	in := apitypes.HostPairsQuery{Selection: append(slices.Clone(near), is("port", "443")), Time: when}
	if a := pairsList(t, q, reader, in); !a.Info.From.Equal(december(20, 1, 0)) || !slices.Contains(a.Info.Coverage.Notes, "What this page needs is kept only since December 20, 01:00. It begins there.") {
		t.Errorf("by a port: %+v", a.Info)
	}
	talkers := top(t, q, apitypes.TopTalkersQuery{Time: when, By: byHost})
	if value(talkers.Destinations, "198.18.1.10") != 22 || value(talkers.Connections, "198.18.1.10") != 8 {
		t.Errorf("%+v\n%+v", talkers.Destinations, talkers.Connections)
	}
	found, err := q.NewDestinations(t.Context(), reader, apitypes.Focus{Time: model.TimeRange{From: at(0, 0), To: at(15, 0)}})
	if err != nil || !found.ComparedFrom.Equal(december(5, 9, 20)) || len(found.Items) != 0 { // the network outside is 21 days old
		t.Errorf("compared from %s: %+v (%v)", found.ComparedFrom, found.Items, err)
	}
	fans, err := q.FanOut(t.Context(), reader, apitypes.FanOutQuery{Time: model.TimeRange{From: december(21, 9, 0), To: december(21, 10, 0)}})
	if err != nil || len(fans.Items) != 1 || fans.Items[0].Usual == nil || *fans.Items[0].Usual != 2 || fans.Items[0].Ports != 1 { // six of the seven days before have no records
		t.Errorf("%+v (%v)", fans.Items, err)
	}
}

// mostReadsOfPairs is how often one statement reads Host pairs at most.
func mostReadsOfPairs(t *testing.T, p *chpool.Pool) uint64 {
	t.Helper()
	readsOfPairs(t, p) // it writes the log
	n, err := rowsBy[struct{ N uint64 }](t.Context(), querier(p, settings()), "SELECT max(countSubstrings(query, 'FROM host_pair_1h')) AS n FROM system.query_log WHERE current_database = currentDatabase() AND type = 'QueryFinish' AND query NOT LIKE '%query_log%'", &args{})
	if err != nil {
		t.Fatal(err)
	}
	return n[0].N
}

// TestPagesWithinTheRecords: while the flow records have all of the period, these pages read those alone. They are no faster by the table. So none of them waits
// for the answer how far Host pairs are counted.
func TestPagesWithinTheRecords(t *testing.T) {
	p, s := database(t), settings()
	store(t, p, counted([]talk{between(s, "198.18.1.10", "198.18.200.5", december(15, 9, 10), 1000), between(s, "198.18.1.10", "198.18.200.5", december(24, 9, 10), 1000), between(s, "198.18.1.10", "198.18.200.5", at(9, 10), 1000)}))
	pairUp(t, p, "1")
	markPairs(t, p, 1, 1, 1, now)
	healthy(t, p, december(15, 0, 0), at(15, 0), nil)
	q := querier(p, s, withPairs)
	reads := func(when model.TimeRange) uint64 {
		t.Helper()
		before := readsOfPairs(t, p) + readsOf(t, p, "counted")
		if a := pairsList(t, q, operator, apitypes.HostPairsQuery{Time: when}); a.Total != 1 || a.Items[0].Hours != 1 {
			t.Errorf("%+v", a)
		}
		if a, _, err := q.Neighbors(t.Context(), operator, NeighborsQuery{View: "counted", Limit: 5, Time: when, Hosts: []netip.Addr{ip("198.18.1.10")}}); err != nil || a[0].Sent != 1000 {
			t.Errorf("%+v (%v)", a, err)
		}
		if a := top(t, q, apitypes.TopTalkersQuery{Time: when, By: byHost}); value(a.Destinations, "198.18.1.10") != 1 || value(a.Connections, "198.18.1.10") != 1 {
			t.Errorf("%+v", a)
		}
		two := model.Query{View: "counted", Kind: "series", Step: 3600, Time: when, Selection: []model.Term{is("near.host", "198.18.1.10"), is("far.host", "198.18.200.5")}}
		if a := ask(t, q, two); number(a.Total.Out) != 1000 {
			t.Errorf("%+v", a.Total)
		}
		two.Kind, two.Step, two.Compare = "total", 0, apitypes.Compare{With: "day-before"}
		if a := ask(t, q, two); number(a.Total.Out) != 1000 || number(a.Total.BeforeOut) != 0 {
			t.Errorf("%+v", a.Total)
		}
		if a, err := q.FanOut(t.Context(), operator, apitypes.FanOutQuery{Time: when}); err != nil || len(a.Items) != 1 {
			t.Errorf("%+v (%v)", a, err)
		}
		return readsOfPairs(t, p) + readsOf(t, p, "counted") - before
	}
	if n := reads(model.TimeRange{From: at(0, 0), To: at(15, 0)}); n != 0 {
		t.Errorf("%d statements read Host pairs, or how far they are counted", n)
	}
	for _, day := range []string{"15", "24"} {
		if err := chdb.Exec(t.Context(), p, "ALTER TABLE flow DROP PARTITION 202612"+day); err != nil {
			t.Fatal(err)
		}
	}
	q = querier(p, s, withPairs) // it asks anew what is kept
	if a := pairsList(t, q, operator, apitypes.HostPairsQuery{Time: model.TimeRange{From: december(24, 0, 0), To: at(15, 0)}}); a.Total != 1 || a.Items[0].Hours != 2 {
		t.Errorf("past the records: %+v", a)
	}
}

// TestNewDestinationsBeforeANewRange: Host pairs go back further than a comparison with the flow records. A range that was added in that time makes no network new.
func TestNewDestinationsBeforeANewRange(t *testing.T) {
	for _, days := range []int{35, 20} {
		t.Run(fmt.Sprintf("added %d days ago", days), func(t *testing.T) {
			p, s := database(t), settings()
			then := at(14, 10).AddDate(0, 0, -50)
			storeBatch(t, p, counted([]talk{between(s, "198.18.1.10", "198.18.99.70", then, 1000)}), 1, 1)
			added := s.Ranges[slices.IndexFunc(s.Ranges, func(r model.Range) bool { return r.Number == rangeS99 })]
			added.Number, added.Parent, added.Prefix, added.Since = 1777, rangeS99, prefix("198.18.99.64/26"), at(0, 0).AddDate(0, 0, -days)
			s.Ranges = append(s.Ranges, added)
			storeBatch(t, p, counted([]talk{between(s, "198.18.1.10", "198.18.99.70", at(14, 20), 1000)}), 1, 2)
			pairUp(t, p, "1")
			markPairs(t, p, 1, 2, 2, now)
			healthy(t, p, then.Add(-time.Hour), at(15, 0), nil)
			a, err := querier(p, s, withPairs).NewDestinations(t.Context(), operator, apitypes.Focus{Time: model.TimeRange{From: at(14, 0), To: at(15, 0)}})
			if err != nil || len(a.Items) != 0 || !a.ComparedFrom.Equal(then) {
				t.Errorf("compared from %s: %+v (%v)", a.ComparedFrom, a.Items, err)
			}
		})
	}
}

// TestNewDestinationsWithOlderRecords: flo compares with all days of Host pairs. Flow records that are older than those add no day before the last 30.
func TestNewDestinationsWithOlderRecords(t *testing.T) {
	p, s := database(t), settings()
	ago := func(days int) time.Time { return at(9, 0).AddDate(0, 0, -days) }
	list := []talk{between(s, "198.18.1.10", "203.0.113.5", ago(25), 1000), between(s, "198.18.1.10", "203.0.113.5", at(14, 10), 1000)}
	for _, days := range []int{70, 40, 20} {
		list = append(list, between(s, "198.18.1.10", "198.18.200.5", ago(days), 1000))
	}
	store(t, p, counted(list))
	markPairs(t, p, 1, 1, 1, now)
	healthy(t, p, at(0, 0), at(15, 0), nil)
	to := now
	for _, x := range []struct{ pairs, compared time.Time }{{ago(20), at(14, 0).AddDate(0, 0, -30)}, {ago(40), ago(40)}} {
		pairUp(t, p, fmt.Sprintf("h >= %d AND h < %d", x.pairs.Unix()/3600, to.Unix()/3600))
		to = x.pairs
		a, err := querier(p, s, withPairs).NewDestinations(t.Context(), operator, apitypes.Focus{Time: model.TimeRange{From: at(14, 0), To: at(15, 0)}})
		if err != nil || len(a.Items) != 0 || !a.ComparedFrom.Equal(x.compared) {
			t.Errorf("Host pairs since %s: compared from %s, want %s: %+v (%v)", x.pairs, a.ComparedFrom, x.compared, a.Items, err)
		}
	}
}
