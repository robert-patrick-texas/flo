package query

import (
	"fmt"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// strangers are transfers with networks that nobody knew before. Each one begins near the start of a period: up to an hour before it, at
// its first moment, or in it. Some hosts are new too, and some networks answer, or nobody knows who began.
func strangers(s *model.Settings) (out []talk) {
	const ms = time.Millisecond
	n := 0
	for _, at := range []time.Time{at(10, 0), at(9, 0), december(25, 0, 0), at(14, 0)} {
		for _, shift := range []time.Duration{-26 * time.Hour, -time.Hour - ms, -time.Hour, -time.Minute, -time.Second, -ms, 0, ms, 500 * ms, 999 * ms, time.Second, time.Minute, time.Hour, 100 * time.Minute, 3 * time.Hour} {
			for k, length := range []time.Duration{0, time.Minute, time.Hour} {
				n++
				x := between(s, []string{"198.18.1.10", "198.18.2.10", "198.18.5.10", "198.18.200.5"}[n%4], "203.0.113.200", at.Add(shift), uint64(1000+n*13))
				if n%5 == 0 { // a host of its own for each
					x.src = hostOf(s, netip.AddrFrom4([4]byte{198, 18, 1, byte(20 + n%100)}))
				}
				x.dst = host{netip.AddrFrom4([4]byte{192, 0, 2, byte(n)}), model.Facts{Range: model.RangeInternet, Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassInternet, AS: uint32(64600 + n/2)}}
				if n%7 == 0 { // no AS: its prefix names it
					x.dst.addr, x.dst.AS = netip.AddrFrom4([4]byte{198, 51, 100, byte(16 + n)}), 0
				}
				x.to, x.started = x.from+length.Milliseconds(), []model.Initiator{model.BySource, model.BySource, model.ByDestination, 0}[(n+k)%4]
				out = append(out, x)
			}
		}
	}
	return out
}

const keptNew = "testdata/new.txt"

// TestTheSameNews is TestTheSameAnswers for what is new, and for the hosts that contact the most.
func TestTheSameNews(t *testing.T) {
	p, s, _ := troubled(t)
	store(t, p, counted(strangers(s)))
	var list []probe
	for i, x := range []selected{{name: "all"}, {name: "S01", terms: []model.Term{is("site", "101")}}, {name: "near S02", terms: []model.Term{is("near.site", "102")}}, {name: "to the Internet", terms: []model.Term{is("far.site", "1")}},
		{name: "a host", terms: []model.Term{is("host", "198.18.5.10")}}, {name: "West", terms: []model.Term{is("region", "101")}}, {name: "sent by DC1", terms: []model.Term{is("src.site", "201")}}, {name: "a router", terms: []model.Term{is("router", "305")}}} {
		for j, when := range []model.TimeRange{{From: at(10, 0), To: at(14, 0)}, {From: at(10, 0).Add(500 * time.Millisecond), To: at(14, 0)}, {From: at(9, 0), To: at(10, 0).Add(time.Millisecond)}, {Last: "1h"}, {Preset: "today-and-yesterday"}, {From: december(25, 0, 0), To: at(9, 0)}} {
			f := apitypes.Focus{Selection: x.terms, Time: when, Direction: []apitypes.FocusDirection{"", "out", "in"}[(i+j)%3]}
			list = append(list, probe{fmt.Sprintf("%s, %d, %q, new", x.name, j, f.Direction), func(q *Querier) (any, *model.Info, error) {
				a, err := q.NewDestinations(t.Context(), operator, f)
				if err != nil {
					return nil, nil, err
				}
				a.Info.TookMs = 0
				return []any{a, fmt.Sprint(len(a.Items), " new")}, &a.Info, nil
			}})
			for _, order := range []apitypes.FanOutQueryOrder{"hosts", "bytes"} {
				list = append(list, probe{fmt.Sprintf("%s, %d, %q, fan-out by %s", x.name, j, f.Direction, order), func(q *Querier) (any, *model.Info, error) {
					a, err := q.FanOut(t.Context(), operator, apitypes.FanOutQuery{Selection: f.Selection, Time: f.Time, Order: order, Direction: apitypes.FanOutQueryDirection(f.Direction)})
					if err != nil {
						return nil, nil, err
					}
					a.Info.TookMs = 0
					return a, &a.Info, nil
				}})
			}
		}
	}
	got := answers(t, querier(p, s), list)
	if os.Getenv("FLO_TEST_WRITE") == "1" {
		if err := os.WriteFile(keptNew, []byte(strings.Join(got, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(keptNew)
	if err != nil {
		t.Fatal(err)
	}
	differences(t, keptNew, got, strings.Split(strings.TrimSuffix(string(want), "\n"), "\n"))
}
