package query

import (
	"context"
	"fmt"
	"math"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
)

// TestTheSketch says how far the numbers may be off when flo does not count one by one: 1.5% here, for 30,000 different connections.
func TestTheSketch(t *testing.T) {
	p, s := database(t), settings()
	var list []talk
	for i := range 30_000 {
		x := between(s, "198.18.1.10", fmt.Sprintf("198.18.%d.%d", 200, i%250), at(12, i%60), 100)
		x.sport, x.dport, x.dst.addr = uint16(1024+i), 443, netip.AddrFrom4([4]byte{198, 18, 200, byte(i % 250)})
		list = append(list, x)
	}
	store(t, p, counted(list))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	in := apitypes.TopTalkersQuery{By: byHost, Time: model.TimeRange{From: at(12, 0), To: at(13, 0)}}
	for limit, about := range map[float64]bool{30_000: false, 29_999: true} {
		got, err := querier(p, s).topTalkers(t.Context(), operator, in, limit)
		if err != nil {
			t.Fatal(err)
		}
		far := 0.015
		if !about {
			far = 0
		}
		c, d := got.Connections, got.Destinations
		if c.About != about || d.About != about || got.Volume.About || c.Rows[0].Key.Id != "198.18.1.10" || math.Abs(c.Rows[0].Value/30_000-1) > far || math.Abs(d.Rows[0].Value/250-1) > far {
			t.Errorf("up to %.0f one by one: connections %s about %v, destinations %s", limit, listOf(c), c.About, listOf(d))
		}
	}
}

// TestTooLittleMemory: a million and a half connections, one by one, need more memory than the question may use here. The sketch does not.
func TestTooLittleMemory(t *testing.T) {
	p, s := database(t), settings()
	store(t, p, counted([]talk{between(s, "198.18.1.10", "198.18.200.5", at(12, 30), 1000)}))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	const many = 1_500_000
	if err := chdb.Exec(t.Context(), p, "INSERT INTO flow SELECT f.* REPLACE (toUInt16(number % 50000) AS src_port, toUInt16(1 + intDiv(number, 50000)) AS dst_port) FROM flow AS f CROSS JOIN numbers("+itoa(many)+") AS n WHERE mark = 1"); err != nil {
		t.Fatal(err)
	}
	q := querier(p, s, func(o *Options) {
		l := o.Limits()
		l.Memory = 100 << 20
		o.Limits = func() Limits { return l }
	})
	got := top(t, q, apitypes.TopTalkersQuery{By: byHost, Time: model.TimeRange{From: at(12, 0), To: at(13, 0)}})
	if c := got.Connections; !c.About || c.Note != "" || len(c.Rows) != 2 || math.Abs(c.Rows[0].Value/(many+1)-1) > 0.015 || !got.Clients.About || got.Volume.About {
		t.Errorf("connections %s, about %v, %q", listOf(c), c.About, c.Note)
	}
}

// TestTooManyRecords: the three lists say what to choose, and the other five come.
func TestTooManyRecords(t *testing.T) {
	p, s := database(t), settings()
	var list []talk
	for m := range 60 {
		for i := range uint16(100) {
			x := between(s, "198.18.1.10", "198.18.200.5", at(12, m), 1000)
			x.sport = 1024 + i
			list = append(list, x)
		}
	}
	store(t, p, counted(list))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s, func(o *Options) {
		l := o.Limits()
		l.ReadRecords = 8000
		o.Limits = func() Limits { return l }
	})
	got := top(t, q, apitypes.TopTalkersQuery{By: bySite, Time: model.TimeRange{From: at(12, 0), To: at(13, 0)}})
	for _, l := range []apitypes.TalkerList{got.Connections, got.Clients, got.Destinations} {
		if len(l.Rows) != 0 || !strings.Contains(l.Note, "Choose a shorter period") {
			t.Errorf("%q, %s", l.Note, listOf(l))
		}
	}
	if len(got.Volume.Rows) == 0 || len(got.Packets.Rows) == 0 || got.Volume.Note != "" {
		t.Errorf("the other lists: %s, %s", listOf(got.Volume), listOf(got.Packets))
	}
}

// TestTooManyRecordsBefore: what grew reads two periods, so it can be the only list that is too large. The other seven come.
func TestTooManyRecordsBefore(t *testing.T) {
	p, s := database(t), settings()
	var list []talk
	for m := range 120 {
		for i := range uint16(100) {
			x := between(s, "198.18.1.10", "198.18.200.5", at(12, m), 1000)
			x.sport = 1024 + i
			list = append(list, x)
		}
	}
	store(t, p, counted(list))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s, func(o *Options) {
		l := o.Limits()
		l.ReadRecords = 25_000
		o.Limits = func() Limits { return l }
	})
	got := top(t, q, apitypes.TopTalkersQuery{By: byHost, Search: "port:443", Time: model.TimeRange{From: at(13, 0), To: at(14, 0)}})
	if l := got.Grew; len(l.Rows) != 0 || !strings.Contains(l.Note, "Choose a shorter period") {
		t.Errorf("grew %s, %q", listOf(l), l.Note)
	}
	if b := got.Before; b.Coverage.Status != apitypes.CoverageStatusIncomplete || b.Coverage.Share != nil || !b.From.Equal(at(12, 0)) || !b.To.Equal(at(13, 0)) {
		t.Errorf("the period before: %+v", b)
	}
	for name, l := range map[string]apitypes.TalkerList{"volume": got.Volume, "received": got.Received, "sent": got.Sent, "packets": got.Packets, "connections": got.Connections, "clients": got.Clients, "destinations": got.Destinations} {
		if len(l.Rows) == 0 && name != "received" || l.Note != "" {
			t.Errorf("%s: %s, %q", name, listOf(l), l.Note)
		}
	}
}

// TestWhatTheListsLack: a gap shows in the coverage, and only what is more than before grew.
func TestWhatTheListsLack(t *testing.T) {
	p, s := database(t), settings()
	list := talks(s, 900, 7*time.Hour, 9)
	store(t, p, counted(list))
	healthy(t, p, at(8, 0), at(15, 0), func(site uint32, _ model.Direction, when time.Time) float64 {
		return map[bool]float64{true: 0, false: 1}[site == s01 && when.Hour() == 13]
	})
	q := querier(p, s)
	got := top(t, q, apitypes.TopTalkersQuery{By: byHost, Time: model.TimeRange{From: at(12, 0), To: at(15, 0)}})
	if c := got.Info.Coverage; c.Status != apitypes.CoverageStatusIncomplete || len(c.Silent) == 0 || len(got.Grew.Rows) == 0 || got.Grew.Rows[0].Before == nil || got.Before.To != got.Info.From {
		t.Errorf("%+v, grew %+v, before %+v", c, got.Grew, got.Before)
	}
	for _, r := range got.Grew.Rows {
		if r.Value <= *r.Before {
			t.Errorf("%s grew from %v to %v", r.Key.Id, *r.Before, r.Value)
		}
	}
}

// TestHowSureTheGrowthIs: a gap in the period before looks like growth. So the list says how much is known, and a host of which nothing, or one
// direction alone, is known before is not in it.
func TestHowSureTheGrowthIs(t *testing.T) {
	const doubt, lacks = "Not sure what grew. This period: 100% covered. The period before: ", "Not enough is known of the period before."
	steady := func(s *model.Settings, from, to int, back bool) (list []talk) {
		for m := from * 60; m < to*60; m++ {
			there := between(s, "198.18.1.10", "198.18.200.5", at(0, m), 1000)
			if list = append(list, there); back {
				there.src, there.dst, there.sport, there.dport = there.dst, there.src, there.dport, there.sport
				there.bytes, there.started = 9000, model.ByDestination
				list = append(list, there)
			}
		}
		return list
	}
	for name, c := range map[string]struct {
		flows     func(s *model.Settings) []talk
		selection []model.Term
		begins    int // the hour of the first coverage
		from      int // to 15:00
		broken    func(site uint32, d model.Direction, at time.Time) float64
		grew      bool
		note      string
	}{
		"all is known": {func(s *model.Settings) []talk { return steady(s, 12, 15, true) }, nil, 8, 14, nil, false, ""},
		"it was silent": {func(s *model.Settings) []talk { return steady(s, 14, 15, true) }, nil, 8, 14,
			func(site uint32, _ model.Direction, when time.Time) float64 {
				return map[bool]float64{true: 0, false: 1}[site == s01 && when.Hour() == 13]
			}, true, doubt + "75.0% covered."},
		"flo is new":     {func(s *model.Settings) []talk { return steady(s, 12, 15, true) }, nil, 12, 13, nil, true, doubt + "50.0% covered."},
		"nothing before": {func(s *model.Settings) []talk { return steady(s, 12, 15, true) }, nil, 12, 12, nil, false, lacks},
		"one direction, before": {func(s *model.Settings) []talk { return append(steady(s, 13, 14, false), steady(s, 14, 15, true)...) }, []model.Term{is("site", "101")}, 8, 14,
			func(site uint32, d model.Direction, when time.Time) float64 {
				return map[bool]float64{true: 0, false: 1}[site == s01 && d == model.In && when.Hour() == 13]
			}, false, lacks},
	} {
		t.Run(name, func(t *testing.T) {
			p, s := database(t), settings()
			store(t, p, counted(c.flows(s)))
			healthy(t, p, at(c.begins, 0), at(15, 0), c.broken)
			got := top(t, querier(p, s), apitypes.TopTalkersQuery{By: byHost, Selection: c.selection, Time: model.TimeRange{From: at(c.from, 0), To: at(15, 0)}})
			if l := got.Grew; value(l, "198.18.1.10") > 0 != c.grew || l.Rows == nil || !strings.HasPrefix(l.Note, c.note) || (l.Note == "") != (c.note == "") {
				t.Errorf("grew %s, %q. Before %+v", listOf(l), l.Note, got.Before.Coverage)
			}
		})
	}
}

// TestGrowthOfWholeHours: of the period before only the hours are left, so this list alone is about the whole hours of both.
func TestGrowthOfWholeHours(t *testing.T) {
	p, s := database(t), settings()
	d := func(days, h, m int) time.Time { return at(h, m).AddDate(0, 0, -days) }
	steady(t, p, s, d(2, 12, 0), d(1, 8, 0), time.Minute)
	for _, table := range []string{"flow", "site_pair_1m", "range_pair_5m", "outside_5m", "interface_1m", "host_5m"} {
		if err := chdb.Exec(t.Context(), p, "ALTER TABLE "+table+" DELETE WHERE time < toDateTime("+itoa(d(1, 0, 0).Unix())+") SETTINGS mutations_sync = 2"); err != nil {
			t.Fatal(err)
		}
	}
	got := top(t, querier(p, s), apitypes.TopTalkersQuery{By: bySite, Time: model.TimeRange{From: d(1, 0, 10), To: d(1, 6, 50)}})
	if l := got.Grew; !strings.HasPrefix(l.Note, "This list is about December 25, 01:00 to December 25, 06:00: ") || strings.Contains(l.Note, "Not sure") || !got.Info.From.Equal(d(1, 0, 10)) || !got.Before.To.Equal(d(1, 1, 0)) {
		t.Errorf("grew %s, %q. Before from %v to %v", listOf(l), l.Note, got.Before.From, got.Before.To)
	}
}

// TestTopTalkersPastTheRecords: the summaries reach back further than the flow records. Only the three lists of the records begin later.
func TestTopTalkersPastTheRecords(t *testing.T) {
	p, s := database(t), settings()
	list := talks(s, 900, 4*24*time.Hour, 13)
	store(t, p, counted(list))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	for _, day := range []string{"20261222", "20261223", "20261224"} {
		if err := chdb.Exec(t.Context(), p, "ALTER TABLE flow DROP PARTITION "+day); err != nil {
			t.Fatal(err)
		}
	}
	got := top(t, querier(p, s), apitypes.TopTalkersQuery{By: bySite, Time: model.TimeRange{From: at(0, 0).AddDate(0, 0, -3), To: at(15, 0)}})
	want := begunTruth(list, choice{}, bySite, at(1, 0).AddDate(0, 0, -1).UnixMilli(), at(15, 0).UnixMilli())
	if c := got.Connections; !strings.Contains(c.Note, "only since December 25, 01:00") || listOf(c).String() != largest(want, func(r *begunBy) map[string]bool { return r.connections }, 10, bySite) || got.Volume.Note != "" || !got.Info.From.Equal(at(0, 0).AddDate(0, 0, -3)) {
		t.Errorf("connections %s, %q. Volume from %v, %q", listOf(c), c.Note, got.Info.From, got.Volume.Note)
	}
}

// TestOneKnownDirection: the router of a site measures only what the site sends, or only what it receives. "In and out together" is then one of
// the two, so each list that lacks something says so.
func TestOneKnownDirection(t *testing.T) {
	const sent, received = "Only what was sent is known.", "Only what was received is known."
	for _, c := range []struct {
		name                         string
		silent                       model.Direction
		asked                        apitypes.TopTalkersQueryDirection
		volume, received, sent, grew string
	}{
		{"both", 0, "", "", "", "", ""},
		{"sent", model.In, "both", sent, sent, "", sent},
		{"received", model.Out, "", received, "", received, received},
		{"sent alone is asked", model.In, "out", "", "This is only about the other direction.", "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, s := database(t), settings()
			var list []talk
			for m := range 120 {
				there := between(s, "198.18.1.10", "198.18.200.5", at(12, m), uint64(1000+m))
				back := there
				back.src, back.dst, back.sport, back.dport, back.started = there.dst, there.src, there.dport, there.sport, model.ByDestination
				if c.silent != model.Out {
					list = append(list, there)
				}
				if c.silent != model.In {
					list = append(list, back)
				}
			}
			store(t, p, counted(list))
			healthy(t, p, at(8, 0), at(15, 0), func(site uint32, d model.Direction, _ time.Time) float64 {
				return map[bool]float64{true: 0, false: 1}[site == s01 && d == c.silent]
			})
			got := top(t, querier(p, s), apitypes.TopTalkersQuery{By: byHost, Direction: c.asked, Selection: []model.Term{is("site", "101")}, Time: model.TimeRange{From: at(13, 0), To: at(14, 0)}})
			for name, l := range map[string]struct {
				apitypes.TalkerList
				want string
			}{"volume": {got.Volume, c.volume}, "packets": {got.Packets, c.volume}, "received": {got.Received, c.received}, "sent": {got.Sent, c.sent}, "grew": {got.Grew, c.grew}} {
				if !strings.HasPrefix(l.Note, l.want) || l.want == "" && strings.Contains(l.Note, "Only") {
					t.Errorf("%s: %s, %q, want %q", name, listOf(l.TalkerList), l.Note, l.want)
				}
			}
			if len(got.Volume.Rows) != 1 || len(got.Packets.Rows) != 1 || len(got.Grew.Rows) != 1 {
				t.Errorf("volume %s, packets %s, grew %s", listOf(got.Volume), listOf(got.Packets), listOf(got.Grew))
			}
		})
	}
}

// TestTopTalkersReadATextOnce: the lists are eight questions about the same typed text. A host name in it is looked up once.
func TestTopTalkersReadATextOnce(t *testing.T) {
	n := 0
	q := querier(database(t), settings(), func(o *Options) { o.Directory = asked{o.Directory.(fake.Directory), &n} })
	top(t, q, apitypes.TopTalkersQuery{By: byHost, Search: "s01-ws-010.example.com", Time: model.TimeRange{Last: "1h"}})
	if n != 1 {
		t.Errorf("%d lookups of the name", n)
	}
}

// TestTopTalkersRefuses: what no question answers, and who may not ask it.
func TestTopTalkersRefuses(t *testing.T) {
	q := querier(database(t), settings())
	hour := model.TimeRange{Last: "1h"}
	for name, c := range map[string]struct {
		who model.Viewer
		in  apitypes.TopTalkersQuery
	}{
		"no such row":         {operator, apitypes.TopTalkersQuery{By: "port", Time: hour}},
		"too many rows":       {operator, apitypes.TopTalkersQuery{By: byHost, Limit: 51, Time: hour}},
		"no period":           {operator, apitypes.TopTalkersQuery{By: byHost}},
		"a mistake":           {operator, apitypes.TopTalkersQuery{By: byHost, Time: hour, Search: "site:nowhere"}},
		"a size":              {operator, apitypes.TopTalkersQuery{By: byHost, Time: hour, Search: ">1GB"}},
		"threats by a reader": {reader, apitypes.TopTalkersQuery{By: byHost, Time: hour, Selection: []model.Term{is("class", "threat")}}},
	} {
		if got, err := q.TopTalkers(t.Context(), c.who, c.in); err == nil {
			t.Errorf("%s: %+v", name, got)
		}
	}
	got, err := q.TopTalkers(t.Context(), reader, apitypes.TopTalkersQuery{By: byHost, Time: hour, Search: "site:S01"})
	if err != nil || got.Volume.Rows == nil || got.Connections.Rows == nil || got.Clients.Unstarted != nil {
		t.Errorf("an empty flo, for a reader: %+v, %v", got, err)
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if _, err := q.TopTalkers(ctx, reader, apitypes.TopTalkersQuery{By: byHost, Time: hour}); err == nil {
		t.Error("somebody who left got an answer")
	}
}
