package words

import (
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

func TestAmount(t *testing.T) {
	for _, x := range []struct {
		v    float64
		m    apitypes.Measure
		want string
	}{
		{0, apitypes.MeasureBitsPerSecond, "0 bps"}, {1e9, apitypes.MeasureBitsPerSecond, "1 Gbps"}, {963e6, apitypes.MeasureBitsPerSecond, "963 Mbps"},
		{1.2345e9, apitypes.MeasureBitsPerSecond, "1.23 Gbps"}, {999.6e6, apitypes.MeasureBitsPerSecond, "1.00 Gbps"}, {45.678e3, apitypes.MeasurePacketsPerSecond, "45.7 kpps"},
		{7.5e6, apitypes.MeasureBytes, "7.5 MB"}, {12345, apitypes.MeasureFlows, "12,345 flows a minute"}, {0.004, apitypes.MeasureBitsPerSecond, "less than 0.01 bps"},
	} {
		if got := Amount(x.v, x.m); got != x.want {
			t.Errorf("Amount(%v, %s) = %q, want %q", x.v, x.m, got, x.want)
		}
	}
	for n, want := range map[int64]string{0: "0", 999: "999", 1000: "1,000", 1234567: "1,234,567", -1234: "-1,234", -123: "-123"} {
		if got := Count(n); got != want {
			t.Errorf("Count(%d) = %q", n, got)
		}
	}
	for share, want := range map[float64]string{0: "0%", 0.0004: "less than 0.1%", 0.029: "2.9%", 0.304: "30%", 0.9999: "99%", 1: "100%", 1.04: "104%"} {
		if got := Percent(share); got != want {
			t.Errorf("Percent(%v) = %q, want %q", share, got, want)
		}
	}
	for n, want := range map[int64]string{1: "1 minute", 60: "1 hour", 90: "90 minutes", 600: "10 hours", 4320: "3 days"} {
		if got := Minutes(n); got != want {
			t.Errorf("Minutes(%d) = %q", n, got)
		}
	}
}

func TestRule(t *testing.T) {
	site := apitypes.Focus{Search: "site:S01", Direction: "in"}
	for _, x := range []struct {
		kind string
		c    apitypes.RuleContent
		want string
	}{
		{"circuit", apitypes.RuleContent{Percent: 90, ForMinutes: 5}, "When a circuit is over 90% of its rate for 5 minutes"},
		{"circuit", apitypes.RuleContent{Percent: 87.5, Circuits: []int64{1, 2}}, "When one of 2 circuits is over 87.5% of its rate for 1 minute"},
		{"traffic", apitypes.RuleContent{Over: 5e8, ForMinutes: 10}, "When all traffic is over 500 Mbps for 10 minutes"},
		{"traffic", apitypes.RuleContent{Over: 5e8, Under: 1e6, Focus: site}, "When traffic that matches \"site:S01\", inbound, is over 500 Mbps or under 1 Mbps for 1 minute"},
		{"traffic", apitypes.RuleContent{Under: 100, Measure: apitypes.MeasureFlows}, "When all traffic is under 100 flows a minute for 1 minute"},
		{"unusual", apitypes.RuleContent{Times: 3, Minimum: 1e6, ForMinutes: 5}, "When all traffic is over 3 times the usual value of this hour and weekday for 5 minutes, and at least 1 Mbps"},
		{"router", apitypes.RuleContent{SilentMinutes: 10}, "When a router sends nothing for 10 minutes"},
		{"router", apitypes.RuleContent{SilentMinutes: 10, Percent: 2, Routers: []int64{1}}, "When the chosen router sends nothing for 10 minutes, or loses over 2% of its records in 5 minutes"},
		{"contact", apitypes.RuleContent{}, "When a host has contact with a watched or threat range"},
		{"contact", apitypes.RuleContent{Ranges: []int64{1}}, "When a host has contact with the chosen range"},
		{"contact", apitypes.RuleContent{Ranges: []int64{1, 2}}, "When a host has contact with one of 2 ranges"},
		{"fan-out", apitypes.RuleContent{Contacts: 500, Focus: apitypes.Focus{Search: "app:web", Selection: []apitypes.Term{{Field: "site", Values: []string{"101"}}}}}, "When a host in the chosen traffic that matches \"app:web\" starts conversations with 500 other hosts or more in an hour"},
		{"fan-out", apitypes.RuleContent{Contacts: 500, Minimum: 1e6}, "When a host starts conversations with 500 other hosts or more in an hour, and sends at least 1 MB"},
	} {
		if got := Rule(x.kind, &x.c); got != x.want {
			t.Errorf("%s: %q, want %q", x.kind, got, x.want)
		}
	}
}
