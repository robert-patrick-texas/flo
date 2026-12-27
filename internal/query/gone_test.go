package query

import (
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/migrate"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestAMonthThatIsGone: the hourly summaries are kept for a shorter time than coverage, and November went with its month. It is not known,
// and no 0.
func TestAMonthThatIsGone(t *testing.T) {
	p, s := database(t), settings()
	from, december := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	steady(t, p, s, from, december.AddDate(0, 0, 12), time.Hour)
	drop := func(partition string, tables ...string) {
		for _, table := range tables {
			if err := chdb.Exec(t.Context(), p, "ALTER TABLE "+table+" DROP PARTITION "+partition); err != nil {
				t.Fatal(err)
			}
		}
	}
	drop("202611", "site_pair_1h", "range_pair_1h", "outside_1h", "interface_1h")
	for d := from; d.Before(december); d = d.AddDate(0, 0, 1) {
		drop(d.Format("20060102"), "site_pair_1m", "range_pair_5m", "outside_5m", "interface_1m", "host_5m", "flow")
	}
	q := querier(p, s)
	for name, more := range map[string]model.Term{"from the summary": is("site", "101"), "from the records": is("protocol", "6"), "from a summary without any traffic": is("provider", itoa(microsoft))} {
		in := model.Query{View: "counted", Kind: "total", Direction: "out", Selection: []model.Term{is("site", "101"), more}, Time: model.TimeRange{From: from, To: from.AddDate(0, 0, 5)}}
		if a := ask(t, q, in); a.Total.Out != nil || a.Info.Coverage.Status != "none" {
			t.Errorf("%s, November: %v, %+v", name, *a.Total.Out, a.Info.Coverage)
		}
		in.Time.To = december.AddDate(0, 0, 4)
		if a := ask(t, q, in); a.Info.From.Before(december) || !hasNote(a, "is kept only since December 1") {
			t.Errorf("%s, up to December: from %v, %+v", name, a.Info.From, a.Info.Coverage)
		}
		in.Time, in.Compare = model.TimeRange{From: december, To: december.AddDate(0, 0, 10)}, apitypes.Compare{With: "previous"}
		if a := ask(t, q, in); a.Total.BeforeOut != nil || a.Before.Coverage.Status != "none" {
			t.Errorf("%s, the ten days before: %v, %+v", name, *a.Total.BeforeOut, a.Before.Coverage)
		}
	}
}

// TestNewTables: the flow database is lost, and the new one gets as many rows. No answer comes from the old one.
func TestNewTables(t *testing.T) {
	p, s := database(t), settings()
	q := querier(p, s)
	for _, bytes := range []uint64{1000, 5000} {
		for table := range tables {
			if err := chdb.Exec(t.Context(), p, "DROP TABLE "+table+" SYNC"); err != nil {
				t.Fatal(err)
			}
		}
		if err := chdb.Exec(t.Context(), p, "DROP TABLE IF EXISTS migration SYNC"); err != nil {
			t.Fatal(err)
		}
		if _, err := migrate.ClickHouse(t.Context(), p, contract.ClickHouse); err != nil {
			t.Fatal(err)
		}
		store(t, p, counted([]talk{between(s, "198.18.1.10", "203.0.113.70", at(13, 0), bytes)}))
		healthy(t, p, at(12, 0), at(15, 0), nil)
		if a := ask(t, q, model.Query{View: "counted", Kind: "total", Time: model.TimeRange{From: at(12, 0), To: at(15, 0)}}); both(a.Total) != [2]uint64{0, bytes} {
			t.Errorf("%v, want %d", both(a.Total), bytes)
		}
	}
}

// TestFlowsFromTheFuture: the clock was a day ahead for a moment, and a flow of that time is stored. It is not the newest data.
func TestFlowsFromTheFuture(t *testing.T) {
	p, s := database(t), settings()
	for _, from := range []time.Time{now.Add(24 * time.Hour), now.Add(10 * time.Minute), at(9, 3), at(9, 1)} {
		store(t, p, counted([]talk{between(s, "198.18.1.10", "203.0.113.70", from, 1000)}))
	}
	if newest, err := querier(p, s).Newest(t.Context()); err != nil || !newest.Equal(at(9, 3)) {
		t.Errorf("newest %v, %v", newest, err)
	}
}

// TestDaysInAZoneWithHalfAnHour: midnight stands inside an hour of UTC. Each point has the flows of its own day, also when only the hours are left.
func TestDaysInAZoneWithHalfAnHour(t *testing.T) {
	p, s := database(t), settings()
	kolkata := inZone(t, "Asia/Kolkata", now)
	zone, _ := time.LoadLocation("Asia/Kolkata")
	midnight := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, zone) }
	var list []talk
	for d := 18; d < 25; d++ {
		list = append(list, between(s, "198.18.1.10", "198.18.200.5", midnight(d).Add(10*time.Minute), uint64(d)*1000))
	}
	store(t, p, counted(list))
	healthy(t, p, midnight(18), midnight(25).Add(2*time.Minute), nil) // it goes on, so nothing is missing before the end
	in := model.Query{View: "counted", Kind: "series", Direction: "out", Step: 86400, Selection: []model.Term{is("site", "101")}, Time: model.TimeRange{From: midnight(18), To: midnight(25)}}
	a := ask(t, querier(p, s, kolkata), in)
	for i, x := range a.Total.PointsOut {
		if number(x) != uint64(18+i)*1000 || *a.Covered[i] != 1 {
			t.Errorf("the point of December %d has %d, covered %v", 18+i, number(x), *a.Covered[i])
		}
	}
	if len(a.Total.PointsOut) != 7 || !a.Start.Equal(midnight(18)) {
		t.Errorf("%d points from %v", len(a.Total.PointsOut), a.Start)
	}
	for d := 17; d < 25; d++ {
		for _, table := range []string{"site_pair_1m", "flow"} {
			if err := chdb.Exec(t.Context(), p, "ALTER TABLE "+table+" DROP PARTITION 202612"+itoa(d)); err != nil {
				t.Fatal(err)
			}
		}
	}
	a = ask(t, querier(p, s, kolkata), in)
	for i, x := range a.Total.PointsOut {
		want := uint64(0)
		start := a.Start.Add(time.Duration(i) * 24 * time.Hour)
		for _, x := range list {
			if hour := time.UnixMilli(x.from).Truncate(time.Hour); !hour.Before(start) && hour.Before(start.Add(24*time.Hour)) {
				want += x.bytes
			}
		}
		if number(x) != want {
			t.Errorf("from the hours: the point from %v has %d, want %d", start.In(zone), number(x), want)
		}
	}
}

// TestTheCenterBehindATunnel: S02 sends through a tunnel over the WAN. The hub sees each packet twice, and only what is inside says whose it is.
func TestTheCenterBehindATunnel(t *testing.T) {
	p, s := database(t), settings()
	s.Interfaces = append(s.Interfaces, line(3114, hub, "Tunnel1", model.RoleTunnel))
	inner := between(s, "198.18.2.10", "198.18.200.5", at(13, 0), 5000)
	back := between(s, "198.18.200.5", "198.18.2.10", at(13, 0), 700)
	flows := counted([]talk{inner, back, between(s, "198.18.1.10", "198.18.200.5", at(13, 0), 90)})
	for i := range flows {
		f := &flows[i]
		switch {
		case f.Router != hub:
		case f.SrcFacts.Site == s02:
			outer := *f
			outer.Src, outer.Dst, outer.SrcFacts, outer.DstFacts = ip("198.18.250.2"), ip("198.18.250.1"), hostOf(s, ip("198.18.250.2")).Facts, hostOf(s, ip("198.18.250.1")).Facts
			outer.Protocol, outer.SrcPort, outer.DstPort, outer.Bytes, outer.OutIf = 50, 0, 0, 5600, 0
			flows = append(flows, outer)
			f = &flows[i]
			f.InIf, f.InRole = 4, model.RoleTunnel
		case f.DstFacts.Site == s02:
			f.OutIf = 4
		}
	}
	store(t, p, flows)
	healthy(t, p, at(12, 0), at(15, 0), nil)
	a := ask(t, querier(p, s), model.Query{View: "interface", Kind: "cross", GroupBy: []string{"near.site", "data_center"}, Time: model.TimeRange{From: at(12, 0), To: at(15, 0)}})
	got := map[string][2]uint64{}
	for _, r := range a.Rows {
		got[r.Key[0].Name+" "+r.Key[1].Name] = both(r)
	}
	if len(got) != 2 || got["S02 DC1"] != [2]uint64{700, 5000} || got["S01 DC1"] != [2]uint64{0, 90} {
		t.Errorf("%v", got)
	}
}
