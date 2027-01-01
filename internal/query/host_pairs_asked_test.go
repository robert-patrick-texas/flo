package query

import (
	"fmt"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// The questions that are asked with Host pairs and without them: host_pairs_test.go.

func pairSelections() []selected {
	return []selected{
		{name: "all"}, {name: "S01", terms: []model.Term{is("site", "101")}}, {name: "West", terms: []model.Term{is("region", "101")}}, {name: "S01 to S02", terms: []model.Term{is("near.site", "101"), is("far.site", "102")}},
		{name: "contractors", terms: []model.Term{is("label", "101")}}, {name: "operations", terms: []model.Term{is("organization", "101")}}, {name: "not operations", terms: []model.Term{isNot("organization", "101")}},
		{name: "a host", terms: []model.Term{is("host", "198.18.2.10")}}, {name: "a near host", terms: []model.Term{is("near.host", "198.18.200.5")}}, {name: "two hosts", terms: []model.Term{is("near.host", "198.18.1.10"), is("far.host", "198.18.200.5")}},
		{name: "a prefix", terms: []model.Term{is("address", "198.18.1.0/28")}}, {name: "a range", terms: []model.Term{is("range", itoa(rangeS01))}}, {name: "web", terms: []model.Term{is("app", "101")}}, {name: "web of S05", terms: []model.Term{is("app", "101"), is("site", "105")}},
		{name: "business", terms: []model.Term{is("group", "101")}}, {name: "the provider", terms: []model.Term{is("provider", itoa(microsoft))}}, {name: "an AS", terms: []model.Term{is("as", "64500")}}, {name: "outside", terms: []model.Term{is("far.scope", "internet")}},
		{name: "S01 began", terms: []model.Term{is("site", "101"), is("initiator", "near")}}, {name: "nobody knows", terms: []model.Term{is("initiator", "unknown")}}, {name: "the firewall", terms: []model.Term{is("host", "198.51.100.1")}},
		{name: "a service", terms: []model.Term{is("service", "tcp/443")}}, {name: "a router", terms: []model.Term{is("router", "305")}},
	}
}

func pairPeriods() []stretched {
	return []stretched{
		{"three days", model.TimeRange{From: december(23, 7, 13).Add(1500 * time.Millisecond), To: at(14, 41).Add(7 * time.Second)}}, {"whole hours", model.TimeRange{From: december(25, 3, 0), To: at(13, 0)}},
		{"in one hour", model.TimeRange{From: at(13, 10), To: at(13, 40)}}, {"last hour", model.TimeRange{Last: "1h"}}, {"over a border", model.TimeRange{From: at(10, 30), To: at(11, 0)}}, {"all of it", model.TimeRange{From: december(15, 0, 0), To: at(15, 0)}},
	}
}

// metQuestions ask for the number of hosts that met, in each form that a page has.
func metQuestions(t *testing.T) (out []probe) {
	kinds := []shaped{
		{"hosts", model.Query{Kind: "ranking", GroupBy: []string{"near.host"}, Limit: 50}}, {"hosts by out", model.Query{Kind: "ranking", GroupBy: []string{"near.host"}, Order: "out", Limit: 5, BothEnds: true}},
		{"hosts before", model.Query{Kind: "ranking", GroupBy: []string{"near.host"}, Limit: 20, Compare: apitypes.Compare{With: "previous"}}}, {"sites", model.Query{Kind: "ranking", GroupBy: []string{"near.site"}, BothEnds: true}},
		{"far sites", model.Query{Kind: "ranking", GroupBy: []string{"far.site"}}}, {"apps", model.Query{Kind: "ranking", GroupBy: []string{"app"}}}, {"groups", model.Query{Kind: "ranking", GroupBy: []string{"group"}}},
		{"labels", model.Query{Kind: "ranking", GroupBy: []string{"near.label", "near.site"}, Limit: 50}}, {"far hosts", model.Query{Kind: "ranking", GroupBy: []string{"far.host"}, Limit: 50, Minimum: 5000}}, {"all", model.Query{Kind: "total"}},
		{"providers and networks", model.Query{Kind: "ranking", GroupBy: []string{"far.provider", "far.as"}}},
	}
	for i, sel := range pairSelections() {
		for j, k := range kinds {
			when, v := pairPeriods()[(i+j)%len(pairPeriods())], []model.Viewer{operator, reader}[(i+j)/2%2]
			in := k.in
			in.View, in.Measure, in.Selection, in.Time, in.Direction = "counted", "hosts", sel.terms, when.time, []apitypes.QueryDirection{"", "in", "out"}[(i+2*j)%3]
			out = append(out, probe{fmt.Sprintf("%s, %s, %s, %q, %s", sel.name, when.name, k.name, in.Direction, v.Key), func(q *Querier) (any, *model.Info, error) {
				a, err := q.Query(t.Context(), v, in)
				if err != nil {
					return nil, nil, err
				}
				a.Info.TookMs, a.Before.TookMs, a.Before.Resolution = 0, 0, ""
				return a, &a.Info, nil
			}})
		}
	}
	return out
}

// neighborProbes ask for the graph of hosts.
func neighborProbes(t *testing.T) (out []probe) {
	for i, sel := range pairSelections() {
		for j, hosts := range [][]string{{"198.18.1.10"}, {"198.18.200.5", "198.18.2.10", "203.0.113.5"}} {
			when, v := pairPeriods()[(i+j)%len(pairPeriods())], []model.Viewer{operator, reader}[(i+j)%2]
			in := NeighborsQuery{View: "counted", Limit: 5, Selection: sel.terms, Time: when.time}
			for _, a := range hosts {
				in.Hosts = append(in.Hosts, ip(a))
			}
			out = append(out, probe{fmt.Sprintf("the graph of %v, %s, %s", hosts, sel.name, when.name), func(q *Querier) (any, *model.Info, error) {
				a, info, err := q.Neighbors(t.Context(), v, in)
				info.TookMs = 0
				return []any{a, &info}, &info, err
			}})
		}
	}
	return out
}

// fanProbes ask for the hosts that contact many others, and newProbes for new destinations.
func fanProbes(t *testing.T) (out []probe) {
	for i, sel := range pairSelections() {
		for j, order := range []apitypes.FanOutQueryOrder{"hosts", "bytes"} {
			when, v := pairPeriods()[(i+2*j)%len(pairPeriods())], []model.Viewer{operator, reader}[(i+j)%2]
			in := apitypes.FanOutQuery{Selection: sel.terms, Time: when.time, Order: order, Direction: []apitypes.FanOutQueryDirection{"", "out", "in"}[(i+j)%3]}
			out = append(out, probe{fmt.Sprintf("fan-out by %s, %s, %s, %q", order, sel.name, when.name, in.Direction), func(q *Querier) (any, *model.Info, error) {
				a, err := q.FanOut(t.Context(), v, in)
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

func newProbes(t *testing.T) (out []probe) {
	for i, sel := range pairSelections() {
		for j := range 2 {
			when, v := pairPeriods()[(i+3*j)%len(pairPeriods())], []model.Viewer{operator, reader}[(i+j)%2]
			in := apitypes.Focus{Selection: sel.terms, Time: when.time}
			out = append(out, probe{fmt.Sprintf("new, %s, %s, %s", sel.name, when.name, v.Key), func(q *Querier) (any, *model.Info, error) {
				a, err := q.NewDestinations(t.Context(), v, in)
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

func talkerProbes(t *testing.T) (out []probe) {
	for i, sel := range pairSelections() {
		for j, by := range []apitypes.TopTalkersQueryBy{byHost, bySite, byApp} {
			when, v := pairPeriods()[(i+j)%len(pairPeriods())], []model.Viewer{operator, reader}[(i+j)%2]
			in := apitypes.TopTalkersQuery{Selection: sel.terms, Time: when.time, By: by, Limit: 5, Direction: []apitypes.TopTalkersQueryDirection{"", "out", "in"}[(i+j)%3]}
			out = append(out, probe{fmt.Sprintf("top talkers by %s, %s, %s, %q", by, sel.name, when.name, in.Direction), func(q *Querier) (any, *model.Info, error) {
				a, err := q.TopTalkers(t.Context(), v, in)
				if err != nil {
					return nil, nil, err
				}
				a.Info.TookMs, a.Before.TookMs, a.Before.Resolution = 0, 0, ""
				return a, &a.Info, nil
			}})
		}
	}
	return out
}

// twoHosts ask for what two hosts sent each other, by the hour and in all.
func twoHosts(t *testing.T) (out []probe) {
	for i, more := range [][]model.Term{nil, {is("app", "101")}, {is("initiator", "far")}, {is("site", "101")}, {is("near.label", "0")}, {is("as", "0")}} {
		for j, in := range []model.Query{{Kind: "series", Step: 3600}, {Kind: "series", Step: 7200, GroupBy: []string{"app"}, Measure: "bits_per_second"}, {Kind: "total"}, {Kind: "ranking", GroupBy: []string{"app"}, Compare: apitypes.Compare{With: "previous"}}} {
			when := pairPeriods()[(i+j)%len(pairPeriods())]
			in.View, in.Time, in.Selection = "counted", when.time, append([]model.Term{is("near.host", "198.18.1.10"), is("far.host", "198.18.200.5")}, more...)
			out = append(out, probe{fmt.Sprintf("two hosts, %v, %s, %s", more, when.name, in.Kind), func(q *Querier) (any, *model.Info, error) {
				a, err := q.Query(t.Context(), operator, in)
				if err != nil {
					return nil, nil, err
				}
				a.Info.TookMs, a.Before.TookMs, a.Before.Resolution = 0, 0, ""
				return a, &a.Info, nil
			}})
		}
	}
	return out
}
