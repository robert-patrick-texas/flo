package query

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func working(t *testing.T, seed uint64) (*Querier, []talk) {
	t.Helper()
	p, s := database(t), settings()
	list := talks(s, 700, 30*time.Hour, seed)
	store(t, p, counted(list))
	healthy(t, p, now.Add(-32*time.Hour).Truncate(time.Hour), now.Truncate(time.Hour), nil)
	return querier(p, s), list
}

// TestSeries holds each point against the transfers, and the rows and the rest against the total, point by point.
func TestSeries(t *testing.T) {
	q, list := working(t, 11)
	for name, when := range map[string]struct {
		time   model.TimeRange
		step   int64
		points int64
	}{"six hours": {lastHours(6), 60, 360}, "a day": {lastHours(24), 300, 288}, "asked for": {model.TimeRange{From: at(9, 0), To: at(12, 0)}, 900, 12}} {
		t.Run(name, func(t *testing.T) {
			in := model.Query{View: "counted", Kind: "series", GroupBy: []string{"app"}, Limit: 2, Time: when.time}
			if name == "asked for" {
				in.Step = when.step
			}
			a := ask(t, q, in)
			if a.Info.Step != when.step || a.Points != when.points || len(a.Rows) != 2 || a.Rest.Count != 1 {
				t.Fatalf("%d points of %d s, %d rows", a.Points, a.Info.Step, len(a.Rows))
			}
			var sum float64
			for i := range a.Points {
				from := a.Start.Add(time.Duration(i*a.Info.Step) * time.Second)
				want := choice{}.truth(list, from.UnixMilli(), from.UnixMilli()+a.Info.Step*1000)
				in, out := *a.Total.PointsIn[i], *a.Total.PointsOut[i]
				if uint64(in) != want.In.Bytes || uint64(out) != want.Out.Bytes {
					t.Fatalf("%v: in %v out %v, want %+v", from, in, out, want)
				}
				parts := *a.Rest.Row.PointsIn[i]
				for _, r := range a.Rows {
					parts += *r.PointsIn[i]
				}
				if parts != in {
					t.Fatalf("%v: the parts are %v of %v", from, parts, in)
				}
				sum += in + out
			}
			if sum != *a.Total.In+*a.Total.Out || sum == 0 {
				t.Errorf("the points add up to %v of %v", sum, *a.Total.In+*a.Total.Out)
			}
		})
	}
}

// TestCompare asks what changed against the day before, by each order.
func TestCompare(t *testing.T) {
	q, list := working(t, 12)
	when := lastHours(4)
	before := model.TimeRange{From: when.From.AddDate(0, 0, -1), To: when.To.AddDate(0, 0, -1)}
	type pair struct{ now, was float64 }
	want := map[string]pair{}
	for _, x := range list {
		out, _ := choice{}.direction(x)
		id := itoa(farOf(x, out).Site) + "/" + itoa(x.app)
		v := want[id]
		v.now += float64(x.within(when.From.UnixMilli(), when.To.UnixMilli()).Bytes)
		v.was += float64(x.within(before.From.UnixMilli(), before.To.UnixMilli()).Bytes)
		if v != (pair{}) {
			want[id] = v
		}
	}
	for order, score := range map[apitypes.QueryOrder]func(pair) float64{
		"both":   func(p pair) float64 { return p.now },
		"change": func(p pair) float64 { return math.Abs(p.now - p.was) },
		"grew":   func(p pair) float64 { return p.now - p.was },
		"change_percent": func(p pair) float64 {
			return math.Abs(math.Log(p.now / p.was)) // a fall to a tenth is as much as a growth to ten times
		},
	} {
		t.Run(string(order), func(t *testing.T) {
			a := ask(t, q, model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"far.site", "app"}, Order: order, Limit: 5, Time: when, Compare: apitypes.Compare{With: "day-before"}})
			if !a.Before.From.Equal(before.From) || a.Before.Coverage.Status != "complete" {
				t.Errorf("before is %+v", a.Before)
			}
			last, sum := math.Inf(1), *a.Rest.Row.In+*a.Rest.Row.Out
			for _, r := range a.Rows {
				got := pair{*r.In + *r.Out, *r.BeforeIn + *r.BeforeOut}
				id := r.Key[0].Id + "/" + r.Key[1].Id
				if got != want[id] || score(got) > last || (order == "grew" && got.now <= got.was) {
					t.Errorf("%s: %+v, want %+v, after %v", id, got, want[id], last)
				}
				last = score(got)
				sum += got.now
			}
			for id, p := range want {
				if score(p) > last && !slices.ContainsFunc(a.Rows, func(r model.Row) bool { return r.Key[0].Id+"/"+r.Key[1].Id == id }) {
					t.Errorf("%s is left out: %+v", id, p)
				}
			}
			if sum != *a.Total.In+*a.Total.Out || int(a.Rest.Count)+len(a.Rows) != len(want) {
				t.Errorf("%v of %v, %d rows of %d", sum, *a.Total.In+*a.Total.Out, int(a.Rest.Count)+len(a.Rows), len(want))
			}
		})
	}
	t.Run("below the minimum", func(t *testing.T) {
		a := ask(t, q, model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"near.site"}, Minimum: 1e18, Time: when, Compare: apitypes.Compare{With: "previous"}})
		if len(a.Rows) != 0 || *a.Rest.Row.In != *a.Total.In || *a.Total.In == 0 {
			t.Errorf("%d rows, the rest is %v of %v", len(a.Rows), *a.Rest.Row.In, *a.Total.In)
		}
	})
}

// TestByName sorts by the names, which the database does not know. A period up to now ends with the newest full minute.
func TestByName(t *testing.T) {
	q, _ := working(t, 16)
	a := ask(t, q, model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"app"}, Order: "name", Limit: 2, Time: model.TimeRange{From: at(9, 0), To: now}})
	if len(a.Rows) != 2 || a.Rows[0].Key[0].Name != "Backup" || a.Rows[1].Key[0].Name != "Unclassified" || a.Rest.Count != 1 {
		t.Errorf("%+v", a.Rows)
	}
	if !a.Info.To.Equal(at(15, 0)) || a.Info.Coverage.Status != "complete" {
		t.Errorf("it ends at %v, %+v", a.Info.To, a.Info.Coverage)
	}
}

// TestCross asks for a matrix. What each column cuts off joins in one value, so the cells add up to the total.
func TestCross(t *testing.T) {
	q, list := working(t, 13)
	a := ask(t, q, model.Query{View: "counted", Kind: "cross", GroupBy: []string{"near.site", "far.site", "app"}, Limit: 2, Time: lastHours(6)})
	want := choice{}.truth(list, lastHours(6).From.UnixMilli(), lastHours(6).To.UnixMilli())
	sum, cut := uint64(0), 0
	for _, r := range a.Rows {
		sum += number(r.In) + number(r.Out)
		if slices.ContainsFunc(r.Key, func(k apitypes.Key) bool { return k.Rest }) {
			cut++
		}
	}
	if sum != want.In.Bytes+want.Out.Bytes || cut == 0 || cut == len(a.Rows) || *a.Rest.Row.In != 0 {
		t.Errorf("%d of %d, %d of %d cells are cut", sum, want.In.Bytes+want.Out.Bytes, cut, len(a.Rows))
	}
	hours := ask(t, q, model.Query{View: "counted", Kind: "cross", GroupBy: []string{"weekday", "hour"}, Limit: 3, Time: lastHours(24)})
	if len(hours.Rows) != 24 {
		t.Errorf("a day has %d hours", len(hours.Rows))
	}
}

// TestHosts counts the different hosts at the far end, and the active ones.
func TestHosts(t *testing.T) {
	q, list := working(t, 14)
	when := lastHours(6)
	met, active := map[string]map[string]bool{}, map[string]bool{}
	for _, x := range list {
		if x.from >= when.To.UnixMilli() || x.to <= when.From.UnixMilli() && x.from < when.From.UnixMilli() {
			continue
		}
		if x.dst.Site != model.SiteOutside {
			active[x.dst.addr.String()] = true
		}
		if from := x.src.addr.String(); x.src.Site != model.SiteOutside {
			active[from] = true
			if met[from] == nil {
				met[from] = map[string]bool{}
			}
			met[from][x.dst.addr.String()] = true
		}
	}
	a := ask(t, q, model.Query{View: "counted", Kind: "ranking", Measure: "hosts", GroupBy: []string{"near.host"}, Order: "out", Limit: 3, Time: when})
	for _, r := range a.Rows {
		if int(*r.Out) != len(met[r.Key[0].Id]) {
			t.Errorf("%s met %v, want %d", r.Key[0].Id, *r.Out, len(met[r.Key[0].Id]))
		}
	}
	if a.Rest.Row.In != nil || int(a.Rest.Count)+len(a.Rows) != len(active) {
		t.Errorf("rest %+v, %d hosts are active", a.Rest, len(active))
	}
	one := ask(t, q, model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"near.host"}, Limit: 1, Trend: true, Time: when})
	if int(one.Rest.Count)+1 > len(active) || one.Info.Resolution != "5-minutes" || len(one.Rows[0].Trend) == 0 || len(one.Rows[0].Trend) > 60 {
		t.Errorf("%d of %d hosts from %s, %d points", one.Rest.Count+1, len(active), one.Info.Resolution, len(one.Rows[0].Trend))
	}
}

// TestAServerThatSendsToAllSites: nothing is selected, and a server of a data center sends to 30 hosts of three field sites. It comes
// before a PC that sends to 12, and its site has them all.
func TestAServerThatSendsToAllSites(t *testing.T) {
	p, s := database(t), settings()
	var list []talk
	for i := range 30 {
		list = append(list, between(s, "198.18.200.5", "198.18."+[]string{"1", "2", "5"}[i%3]+"."+itoa(20+i), at(13, i), 100))
	}
	for i := range 12 {
		list = append(list, between(s, "198.18.2.10", "198.18.1."+itoa(100+i), at(13, i), 100))
	}
	store(t, p, counted(list))
	healthy(t, p, at(12, 0), at(15, 0), nil)
	q := querier(p, s)
	for _, c := range []struct {
		by, first, second string
		terms             []model.Term
	}{
		{"near.host", "198.18.200.5", "198.18.2.10", nil},
		{"near.site", "201", "102", nil},
		{"near.host", "198.18.200.5", "198.18.2.10", []model.Term{is("app", itoa(web)), {Field: "far.site", Op: "not", Values: []string{"1"}}}},
	} {
		a := ask(t, q, model.Query{View: "counted", Kind: "ranking", Measure: "hosts", Direction: "out", GroupBy: []string{c.by}, Selection: c.terms, Limit: 5, Time: lastHours(3)})
		if len(a.Rows) != 2 || a.Rows[0].Key[0].Id != c.first || number(a.Rows[0].Out) != 30 || a.Rows[1].Key[0].Id != c.second || number(a.Rows[1].Out) != 12 {
			t.Errorf("by %s: %+v", c.by, a.Rows)
		}
		if number(a.Total.Out) != 42 {
			t.Errorf("by %s: %v different hosts got something, want 42", c.by, number(a.Total.Out))
		}
	}
}

// TestHostsThroughARouter: both lines of the edge router are outside, so each record comes in and goes out. A host has those that it sent
// to as out, and those that sent to it as in. What came in by the line of a site has one other end for each record.
func TestHostsThroughARouter(t *testing.T) {
	p, s := database(t), settings()
	var list []talk
	for i := range 7 {
		if i < 2 {
			list = append(list, between(s, "198.18.2.10", "203.0.113."+itoa(100+i), at(13, i), 100))
		}
		list = append(list, between(s, "203.0.113."+itoa(110+i), "198.18.2.10", at(13, i), 100))
	}
	for i := range 30 {
		list = append(list, between(s, "198.18.200.5", "198.18.1."+itoa(20+i), at(13, i), 100))
	}
	store(t, p, counted(list))
	healthy(t, p, at(12, 0), at(15, 0), nil)
	q := querier(p, s)
	hosts := func(terms []model.Term, by ...string) *model.Answer {
		kind := apitypes.QueryKindTotal
		if by != nil {
			kind = apitypes.QueryKindRanking
		}
		return ask(t, q, model.Query{View: "interface", Kind: kind, Measure: "hosts", GroupBy: by, Selection: terms, Limit: 50, Time: lastHours(3)})
	}
	for _, terms := range [][]model.Term{{is("router", itoa(edge))}, {is("router", itoa(edge)), is("site", itoa(dc1))}} {
		a := hosts(terms, "near.host")
		if len(a.Rows) != 1 || number(a.Rows[0].Out) != 2 || number(a.Rows[0].In) != 7 {
			t.Errorf("%+v: %+v", terms, a.Rows)
		}
	}
	for _, by := range [][]string{nil, {"app"}} {
		a := hosts([]model.Term{is("circuit", "801")}, by...)
		if number(a.Total.In) != 1 || number(a.Total.Out) != 0 {
			t.Errorf("one host sent by the line of S01, and flo says %v in and %v out", number(a.Total.In), number(a.Total.Out))
		}
	}
	far := hosts([]model.Term{is("circuit", "801")}, "near.host") // the PCs only received
	for _, r := range far.Rows {
		if pc := r.Key[0].Id != "198.18.200.5"; pc && (number(r.In) != 1 || number(r.Out) != 0) || !pc && number(r.Out) != 30 {
			t.Errorf("%s: %v in, %v out", r.Key[0].Id, number(r.In), number(r.Out))
		}
	}
}

// TestTheFirewallIsNoHost: a server is published at an address of the firewall. It is active once.
func TestTheFirewallIsNoHost(t *testing.T) {
	p, s := database(t), settings()
	store(t, p, counted([]talk{between(s, "198.18.1.10", "198.51.100.8", at(13, 0), 100), between(s, "198.18.1.10", "198.18.200.5", at(13, 0), 100)}))
	healthy(t, p, at(12, 0), at(15, 0), nil)
	q := querier(p, s)
	for want, terms := range map[int][]model.Term{2: nil, 1: {is("site", itoa(dc1))}} {
		a := ask(t, q, model.Query{View: "counted", Kind: "ranking", Measure: "hosts", GroupBy: []string{"near.host"}, Selection: terms, Limit: 1, Time: lastHours(3)})
		if int(a.Rest.Count)+len(a.Rows) != want {
			t.Errorf("%+v: %d active hosts, want %d", terms, int(a.Rest.Count)+len(a.Rows), want)
		}
	}
	if a := ask(t, q, model.Query{View: "counted", Kind: "ranking", Measure: "hosts", GroupBy: []string{"near.host"}, Selection: []model.Term{is("host", "198.51.100.8")}, Limit: 1, Time: lastHours(3)}); len(a.Rows) != 1 {
		t.Error("the address itself was asked for")
	}
}

// TestEveryFieldAnswers groups by each field and selects by each value that it gave, in every view that has it. A field
// whose SQL is wrong fails here, and so does one whose values cannot be selected again.
func TestEveryFieldAnswers(t *testing.T) {
	q, list := working(t, 15)
	when := lastHours(3)
	x := farm(t)
	summarize(t, q.o.Pool, counted(list), byServers(x), 1, 1)
	markCounted(t, q.o.Pool, 1, 1, 1, now, now, x.Mark())
	withFarm(x, december(1, 0, 0))(&q.o)
	for _, view := range []apitypes.QueryView{"counted", "interface", "outside"} {
		var held []model.Term
		if view == "interface" {
			held = []model.Term{is("router", "311", "312")} // of one site: no traffic is taken away as seen twice
		}
		for _, f := range model.Fields {
			names := []string{f.Name}
			if f.Ends {
				names = append(names, "near."+f.Name, "far."+f.Name, "src."+f.Name, "dst."+f.Name)
			}
			for _, name := range names {
				if !f.Group || f.Name == "data_center" || (f.Name == "server" || f.Name == "gateway") && view != "counted" {
					continue
				}
				by := ask(t, q, model.Query{View: view, Kind: "ranking", GroupBy: []string{name}, Limit: 100, Time: when, Selection: held})
				if len(by.Rows) == 0 {
					t.Errorf("%s by %s has no rows", view, name)
				}
				for _, r := range by.Rows[:min(1, len(by.Rows))] {
					if f.Select && r.Key[0].Id != "" && !((f.Name == "tag" || f.Name == "server") && r.Key[0].Id == "0") {
						again := ask(t, q, model.Query{View: view, Kind: "total", Time: when, Selection: append(slices.Clone(held), is(name, r.Key[0].Id))})
						// Named without an end, a value can be at either one. So there may be more, and never less.
						if both(again.Total)[0]+both(again.Total)[1] < both(r)[0]+both(r)[1] {
							t.Errorf("%s: %s=%s gives %v, and its row %v", view, name, r.Key[0].Id, both(again.Total), both(r))
						}
					}
				}
			}
		}
	}
}

// TestOutsideIsAllItsProviders: the chart of networks takes the row Outside away, and puts the providers of a second question in its
// place. Both must be the same bytes.
func TestOutsideIsAllItsProviders(t *testing.T) {
	q, _ := working(t, 17)
	places := ask(t, q, model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"far.site"}, Limit: 500, Time: lastHours(24)})
	providers := ask(t, q, model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"far.provider"}, Limit: 500, Selection: []model.Term{is("far.site", "1")}, Time: lastHours(24)})
	var in, out, provIn, provOut float64
	for _, r := range places.Rows {
		if r.Key[0].Id == "1" {
			in, out = *r.In, *r.Out
		}
	}
	for _, r := range providers.Rows {
		provIn, provOut = provIn+*r.In, provOut+*r.Out
	}
	if in+out == 0 || in != provIn || out != provOut || *providers.Total.In != in || *providers.Total.Out != out {
		t.Errorf("outside has %v in and %v out, its providers %v and %v, and their total is %v and %v", in, out, provIn, provOut, *providers.Total.In, *providers.Total.Out)
	}
}
