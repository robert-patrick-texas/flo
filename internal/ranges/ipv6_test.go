package ranges_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spread"
	"github.com/robert-patrick-texas/flo/tests/rig"
)

// TestTheScopeOfIPv6ChangesNoTotal is D-75 on a made-up network with both gateways, a DMZ, tunnels and a line of its own at one site. The collector takes the
// same packets twice: once with IPv6 as the firewall translates it, and once as it passes without NAT. Each record gets the same mark, and each summary the
// same rows, but for the word that says so.
func TestTheScopeOfIPv6ChangesNoTotal(t *testing.T) {
	const old, now = model.ScopeRegistered, model.ScopeRegisteredRaw
	both := map[model.Scope][]string{}
	for _, scope := range []model.Scope{old, now} {
		r := &flogen.Run{Scenario: &flogen.Scenario{Name: "ipv6", Seed: 7, From: time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC), Minutes: 6, Clock: "traffic", Hosts: 5,
			Network: flogen.Plan{Centers: 2, Gateways: 2, SiteList: []int{1, 2, 3, 5, 10}, Extras: true}, Traffic: flogen.Traffic{RecordsPerSecond: 60, IPv6: 0.5}}}
		if err := r.Prepare(); err != nil {
			t.Fatal(err)
		}
		s := *r.Network.Settings
		s.ASFile, s.Ranges = "", slices.Clone(s.Ranges)
		changed := 0
		for i := range s.Ranges {
			if p := s.Ranges[i].Prefix; p.Addr().Is6() && (s.Ranges[i].Scope == old || s.Ranges[i].Scope == now) {
				s.Ranges[i].Scope = scope
				changed++
			}
		}
		if changed < 10 {
			t.Fatalf("only %d ranges of IPv6 are in the network", changed)
		}
		batches, _ := rig.Collect(t, r, &s, new(model.TestClock))
		var flows []model.Flow
		six, marks := 0, map[model.Mark]int{}
		for _, b := range batches {
			for _, f := range b.Flows {
				f.Settings = 0
				if flows = append(flows, f); f.Src.Is6() {
					six++
				}
				marks[f.Mark]++
			}
		}
		if six < 1000 || marks[model.Outside] == 0 || marks[model.Kept] == 0 {
			t.Fatalf("%d records of IPv6 among %d, with the marks %v", six, len(flows), marks)
		}
		both[scope] = rowsOf(t, flows, s.Providers)
	}
	if a, b := both[old], both[now]; !slices.Equal(a, b) {
		for i := range min(len(a), len(b)) {
			if a[i] != b[i] {
				t.Fatalf("%d and %d rows. The first that differs:\n%s\n%s", len(a), len(b), a[i], b[i])
			}
		}
		t.Fatalf("%d and %d rows", len(a), len(b))
	}
	if !strings.Contains(strings.Join(both[now], "\n"), "Host") {
		t.Error("no summary was compared")
	}
}

// rowsOf gives the records and each row of each summary as sorted text, with one word for both scopes.
func rowsOf(t *testing.T, flows []model.Flow, providers []model.Provider) []string {
	t.Helper()
	lists := func(n uint32) bool {
		return slices.ContainsFunc(providers, func(p model.Provider) bool { return p.Number == n })
	}
	lines := []string{}
	add := func(rows any) {
		for v, i := reflect.ValueOf(rows), 0; i < v.Len(); i++ {
			raw, err := json.Marshal(v.Index(i).Interface())
			if err != nil {
				t.Fatal(err)
			}
			lines = append(lines, v.Type().String()+string(raw))
		}
	}
	same := func(scopes ...*model.Scope) { // the one thing that may differ
		for _, x := range scopes {
			if *x == model.ScopeRegisteredRaw {
				*x = model.ScopeRegistered
			}
		}
	}
	sums := spread.Summarize(flows, lists)
	for i := range flows {
		same(&flows[i].SrcFacts.Scope, &flows[i].DstFacts.Scope)
	}
	add(flows)
	for _, rows := range [][]spread.Row[spread.RangePair]{sums.RangePair5m, sums.RangePair1h} {
		for i := range rows {
			same(&rows[i].Key.SrcScope, &rows[i].Key.DstScope)
		}
	}
	for v, i := reflect.ValueOf(*sums), 0; i < v.NumField(); i++ {
		add(v.Field(i).Interface())
	}
	slices.Sort(lines)
	return lines
}
