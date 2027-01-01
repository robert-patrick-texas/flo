package model

import (
	"maps"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// The numbers of docs/DECISIONS.md, D-84, each within its own bounds, and each range the right way round.
func TestTheLimitsThatFloComesWith(t *testing.T) {
	want := map[LimitKey]int64{"router-days": 7, "bytes-low": 90, "bytes-high": 102, "esp-low": 54, "esp-high": 77, "esp-udp-low": 62, "esp-udp-high": 85, "udp-low": 50, "udp-high": 94,
		"tls-low": 60, "tls-high": 110, "tunnel-under": 10, "tunnel-over": 25}
	got := map[LimitKey]int64{}
	for _, x := range (Limits{}).List() {
		if got[LimitKey(x.Key)] = x.Value; x.Value != x.Shipped || x.Value < x.Low || x.Value > x.High || x.Name == "" || !x.Unit.Valid() {
			t.Errorf("%+v", x)
		}
	}
	if !maps.Equal(got, want) {
		t.Errorf("the limits are %v, want %v", got, want)
	}
	if list := (Limits{}).List(LimitBytesHigh, LimitRouterDays); len(list) != 2 || list[0].Key != "router-days" {
		t.Errorf("two of them: %+v", list)
	}
}

func TestAChangeOfLimits(t *testing.T) {
	first, err := (Limits{}).Change(map[LimitKey]*int64{LimitUDPLow: new(int64(120)), LimitUDPHigh: new(int64(200)), LimitBytesLow: new(int64(80))})
	if err != nil || first.Of(LimitUDPLow) != 120 || first.Of(LimitBytesLow) != 80 || (Limits{}).Of(LimitBytesLow) != 90 {
		t.Fatalf("%+v, %v", first, err)
	}
	for name, change := range map[string]map[LimitKey]*int64{
		"a lowest above its highest":      {LimitUDPLow: new(int64(201))},
		"the highest back below its pair": {LimitUDPHigh: nil},
		"more than can be chosen":         {LimitBytesLow: new(int64(101))},
		"a name that is none":             {"nonsense": new(int64(1))},
	} {
		next, err := first.Change(change)
		if p, ok := err.(apitypes.Problem); !ok || p.Next == "" || next.Of(LimitUDPHigh) != 200 {
			t.Errorf("%s: %v", name, err)
		}
	}
	back, err := first.Change(map[LimitKey]*int64{LimitUDPLow: nil, LimitUDPHigh: nil, LimitBytesLow: new(int64(90))})
	if err != nil || len(back.Changed()) != 0 {
		t.Errorf("all are back, and %v is stored (%v)", back.Changed(), err)
	}
	if again := LimitsOf(first.Changed()); !maps.Equal(again.Changed(), first.Changed()) {
		t.Errorf("stored and read: %v, want %v", again.Changed(), first.Changed())
	}
	// What another version stored: an unknown one, one out of its bounds, and a range that ends before it begins.
	if odd := LimitsOf(map[LimitKey]int64{"gone": 3, LimitRouterDays: 1000, LimitESPLow: 200, LimitTunnelOver: 40}); !maps.Equal(odd.Changed(), map[LimitKey]int64{LimitTunnelOver: 40}) {
		t.Errorf("odd ones: %v", odd.Changed())
	}
}
