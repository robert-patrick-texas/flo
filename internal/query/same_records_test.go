package query

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// edges are transfers that begin, end or last where a question cuts its records: at the first and the last moment of a period, an hour
// before it, for an hour, for no time at all. Some have the address of the firewall at an end, which is no host.
func edges(s *model.Settings) (out []talk) {
	add := func(src, dst string, from time.Time, length time.Duration, bytes uint64) {
		x := between(s, src, dst, from, bytes)
		x.to = from.Add(length).UnixMilli()
		out = append(out, x)
	}
	const ms = time.Millisecond
	for i, at := range []time.Time{at(9, 0), at(10, 0), at(14, 0), december(25, 0, 0), december(26, 0, 0), december(14, 0, 0)} {
		n := uint64(1000 * (i + 1))
		for _, shift := range []time.Duration{-time.Hour, -time.Hour - ms, -time.Hour + ms, -time.Second, -ms, 0, ms, 999 * ms, time.Second} {
			for k, length := range []time.Duration{0, ms, time.Second, time.Minute, time.Hour - ms, time.Hour} {
				n += 7
				ours, theirs := []string{"198.18.1.10", "198.18.2.11", "198.51.100.1", "198.18.5.10", "198.18.99.9", "198.18.200.5"}[k], []string{"203.0.113.5", "198.18.1.11", "203.0.113.200"}[(i+k)%3]
				add(ours, theirs, at.Add(shift), length, n)
				add(theirs, ours, at.Add(shift), length, n+3)
			}
		}
	}
	return out
}

func recordKinds() []shaped {
	near := []string{"near.host"}
	return []shaped{
		{"hosts", model.Query{Kind: "ranking", GroupBy: near, Measure: "hosts", Limit: 5}}, {"hosts, by out", model.Query{Kind: "ranking", GroupBy: near, Measure: "hosts", Order: "out", Limit: 12}},
		{"hosts before", model.Query{Kind: "ranking", GroupBy: near, Measure: "hosts", Limit: 3, Compare: apitypes.Compare{With: "previous"}}}, {"hosts, by name", model.Query{Kind: "ranking", GroupBy: near, Measure: "hosts", Limit: 4, Order: "name"}},
		{"hosts of sites", model.Query{Kind: "ranking", GroupBy: []string{"near.site"}, Measure: "hosts"}}, {"hosts of far sites", model.Query{Kind: "ranking", GroupBy: []string{"far.site"}, Measure: "hosts"}},
		{"hosts by app", model.Query{Kind: "ranking", GroupBy: []string{"app"}, Measure: "hosts"}}, {"all hosts", model.Query{Kind: "total", Measure: "hosts"}}, {"points of hosts", model.Query{Kind: "series", GroupBy: near, Measure: "hosts", Limit: 2}},
		{"trend of hosts", model.Query{Kind: "ranking", GroupBy: near, Measure: "hosts", Limit: 2, Trend: true}}, {"services", model.Query{Kind: "ranking", GroupBy: []string{"service"}, Measure: "bits_per_second"}},
		{"services before", model.Query{Kind: "ranking", GroupBy: []string{"service"}, Compare: apitypes.Compare{With: "day-before"}}}, {"packets", model.Query{Kind: "ranking", GroupBy: []string{"protocol", "near.site"}, Measure: "packets"}},
		{"flows", model.Query{Kind: "ranking", GroupBy: []string{"far.host"}, Measure: "flows", Limit: 6}}, {"tags", model.Query{Kind: "ranking", GroupBy: []string{"tag"}}}, {"points of services", model.Query{Kind: "series", GroupBy: []string{"service"}, Measure: "bits_per_second", Limit: 2}},
		{"services by hour", model.Query{Kind: "ranking", GroupBy: []string{"service", "hour"}, Limit: 30}}, {"services and sites", model.Query{Kind: "cross", GroupBy: []string{"service", "near.site"}, Limit: 3}},
		{"conversations", model.Query{Kind: "ranking", GroupBy: []string{"conversation"}, Limit: 5}},
		{"data centers", model.Query{Kind: "ranking", View: "interface", GroupBy: []string{"near.site", "data_center"}, Measure: "bits_per_second", Limit: 500}},
	}
}

func recordPeriods() []stretched {
	return []stretched{
		{"two days", model.TimeRange{Preset: "today-and-yesterday"}}, {"seven days", model.TimeRange{Last: "7d"}}, {"last hour", model.TimeRange{Last: "1h"}}, {"four hours", model.TimeRange{From: at(10, 0), To: at(14, 0)}},
		{"parts of seconds", model.TimeRange{From: at(9, 0).Add(time.Millisecond), To: at(14, 0).Add(999 * time.Millisecond)}}, {"thirteen days", model.TimeRange{From: december(14, 0, 0), To: at(15, 0)}},
		{"just before a second", model.TimeRange{From: at(8, 59).Add(59*time.Second + 999*time.Millisecond), To: at(14, 0).Add(-time.Millisecond)}}, {"one moment more than three hours", model.TimeRange{From: at(9, 0), To: at(12, 0).Add(time.Second)}},
	}
}

// ofRecords are questions that only the records can answer.
func ofRecords(t *testing.T) (out []probe) {
	directions, viewers := []apitypes.QueryDirection{"", "out", "in"}, []model.Viewer{operator, reader}
	selections := append(manySelections(), selected{name: "S01 began", terms: []model.Term{is("site", "101"), is("initiator", "near")}}, selected{name: "all that began", terms: []model.Term{is("initiator", "near")}},
		selected{name: "S01 to the Internet", terms: []model.Term{is("site", "101"), is("far.site", "1")}}, selected{name: "the firewall", terms: []model.Term{is("host", "198.51.100.1")}})
	n := 0
	for i, s := range selections {
		for j, k := range recordKinds() {
			when, dir, v := recordPeriods()[(i+3*j)%len(recordPeriods())], directions[(i+j)%3], viewers[(i+j)/3%2]
			in := k.in
			in.Selection, in.Time, in.Direction = s.terms, when.time, dir
			if in.View == "" {
				in.View = model.ViewFor("counted", s.terms)
			}
			if s.view != "" && k.in.View == "" {
				in.View = s.view
			}
			out = append(out, probe{fmt.Sprintf("%s, %s, %s, %q, %s", s.name, when.name, k.name, dir, v.Key), func(q *Querier) (any, *model.Info, error) {
				a, err := q.Query(t.Context(), v, in)
				if err != nil {
					return nil, nil, err
				}
				a.Info.TookMs, a.Before.TookMs = 0, 0
				return a, &a.Info, nil
			}})
			n++
		}
		out = append(out, talkProbes(t, i, s)...)
	}
	out = append(out, securityProbes(t)...)
	for _, a := range []string{"198.18.1.10", "198.18.2.10", "198.18.99.9", "203.0.113.200", "198.51.100.1", "192.0.2.77"} {
		out = append(out, probe{"what is " + a, func(q *Querier) (any, *model.Info, error) {
			x, err := q.ExplainAddress(t.Context(), operator, ip(a))
			return x, nil, err
		}})
	}
	return out
}

// talkProbes ask for conversations, and for who used which server.
func talkProbes(t *testing.T, i int, s selected) (out []probe) {
	view := model.ViewFor("counted", s.terms)
	if s.view != "" {
		view = s.view
	}
	for j, order := range []apitypes.ConversationQueryOrder{"largest", "longest", "newest"} {
		when := recordPeriods()[(i+j)%len(recordPeriods())]
		in := model.ConversationQuery{View: apitypes.ConversationQueryView(view), Selection: s.terms, Time: when.time, Order: order, Limit: 7, OneWay: (i+j)%4 == 3, Direction: []apitypes.ConversationQueryDirection{"", "in", "out"}[(i+2*j)%3]}
		out = append(out, probe{fmt.Sprintf("%s, %s, %s conversations", s.name, when.name, order), func(q *Querier) (any, *model.Info, error) {
			a, err := q.Conversations(t.Context(), operator, in)
			if err != nil {
				return nil, nil, err
			}
			next := &model.ConversationPage{}
			if a.Next != "" {
				again := in
				again.Cursor = a.Next
				if next, err = q.Conversations(t.Context(), operator, again); err != nil {
					return nil, nil, err
				}
			}
			a.Info.TookMs, next.Info.TookMs = 0, 0
			return []any{a, next}, &a.Info, nil
		}})
	}
	if s.view != "" {
		return out
	}
	for j, by := range [][]ServedBy{{ByServer, ByService, ByApp}, {ByService, ByApp}, {ByClientSite}, nil} {
		when := recordPeriods()[(i+j+4)%len(recordPeriods())]
		in := Serving{Focus: model.Focus{Selection: s.terms, Time: when.time}, By: by, Limit: 6}
		if slices.Contains(by, ByServer) && i%2 == 1 {
			in.ClientSite = s01
		}
		out = append(out, probe{fmt.Sprintf("%s, %s, servers by %v", s.name, when.name, by), func(q *Querier) (any, *model.Info, error) {
			a, err := q.Serving(t.Context(), operator, in)
			if err != nil {
				return nil, nil, err
			}
			a.Info.TookMs = 0
			return a, &a.Info, nil
		}})
	}
	return out
}

// securityProbes ask what the pages about security ask.
func securityProbes(t *testing.T) (out []probe) {
	for _, s := range []selected{{name: "all"}, {name: "S01", terms: []model.Term{is("site", "101")}}, {name: "a host", terms: []model.Term{is("host", "198.18.2.10")}}, {name: "West", terms: []model.Term{is("region", "101")}}, {name: "a router", terms: []model.Term{is("router", "305")}}} {
		for _, when := range []stretched{recordPeriods()[0], recordPeriods()[3], recordPeriods()[4]} {
			f := apitypes.Focus{Selection: s.terms, Time: when.time}
			for _, order := range []apitypes.FanOutQueryOrder{"hosts", "bytes"} {
				out = append(out, probe{fmt.Sprintf("%s, %s, fan-out by %s", s.name, when.name, order), func(q *Querier) (any, *model.Info, error) {
					a, err := q.FanOut(t.Context(), operator, apitypes.FanOutQuery{Selection: f.Selection, Time: f.Time, Order: order})
					if err != nil {
						return nil, nil, err
					}
					a.Info.TookMs = 0
					return a, &a.Info, nil
				}})
			}
			out = append(out, probe{s.name + ", " + when.name + ", new", func(q *Querier) (any, *model.Info, error) {
				a, err := q.NewDestinations(t.Context(), operator, f)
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

func fullOfEdges(t *testing.T) (*chpool.Pool, *model.Settings) {
	t.Helper()
	p, s, _ := troubled(t)
	store(t, p, counted(edges(s)))
	return p, s
}

const keptRecords = "testdata/records.txt"

// TestTheSameRecords is TestTheSameAnswers for the questions that only the records can answer: hosts, services, conversations and servers.
func TestTheSameRecords(t *testing.T) {
	p, s := fullOfEdges(t)
	got := answers(t, querier(p, s), ofRecords(t))
	if os.Getenv("FLO_TEST_WRITE") == "1" {
		if err := os.WriteFile(keptRecords, []byte(strings.Join(got, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(keptRecords)
	if err != nil {
		t.Fatal(err)
	}
	differences(t, keptRecords, got, strings.Split(strings.TrimSuffix(string(want), "\n"), "\n"))
}

// TestManyServersOfASite: the clients of all servers of one site are counted in one read. When they need more memory than a question may use,
// flo looks for the largest servers first, and the answer is the same.
func TestManyServersOfASite(t *testing.T) {
	p, s := database(t), settings()
	store(t, p, []model.Flow{between(s, "198.18.1.10", "198.18.2.10", at(13, 0), 5000).flows()[0]})
	const many = "INSERT INTO flow SELECT * EXCEPT (number) REPLACE (toIPv6(concat('::ffff:10.', toString(intDiv(number, 65536)), '.', toString(intDiv(number, 256) % 256), '.', toString(number % 256))) AS dst_addr, bytes + number AS bytes) FROM flow CROSS JOIN numbers(400000) AS n"
	if err := chdb.Exec(t.Context(), p, many); err != nil {
		t.Fatal(err)
	}
	in := Serving{Focus: model.Focus{Time: model.TimeRange{From: at(9, 0), To: at(15, 0)}}, ClientSite: s01, By: []ServedBy{ByServer}, Limit: 3}
	var pages []string
	for memory := int64(256 << 20); ; memory = memory * 7 / 8 { // in small steps: it stops where two reads still have room
		q := querier(p, s, func(o *Options) {
			limits := o.Limits()
			limits.Memory = memory
			o.Limits = func() Limits { return limits }
		})
		qu, err := q.question(t.Context(), operator, model.Question{View: "counted"}, nil, "")
		if err == nil {
			err = qu.prepare()
		}
		if err != nil {
			t.Fatal(err)
		}
		period := &period{from: at(9, 0).UnixMilli(), to: at(15, 0).UnixMilli()}
		rows, err := q.served(t.Context(), qu, period, in)
		if err != nil {
			t.Fatalf("with %d bytes: %v", memory, err)
		}
		pages = append(pages, fmt.Sprint(rows))
		if len(rows) != 4 || rows[0].Bytes != 5000+399999 || pages[0] != pages[len(pages)-1] {
			t.Fatalf("with %d bytes: %+v\n%s", memory, rows, pages[0])
		}
		if _, err := q.servedBy(t.Context(), qu, period, in, false); err != nil {
			t.Logf("one read needs more than %d bytes: %v", memory, err)
			return
		}
	}
}
