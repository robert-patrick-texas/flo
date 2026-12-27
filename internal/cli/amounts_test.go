package cli

import (
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// The same cases as in web/src/lib/format.test.ts: a number in a table is the one on the page.
func TestAmountsAsOnThePages(t *testing.T) {
	const bps, bytes = apitypes.MeasureBitsPerSecond, apitypes.MeasureBytes
	for _, c := range []struct {
		v    float64
		m    apitypes.Measure
		want string
	}{
		{6.56e9, bps, "6.56 Gbps"}, {957e6, bps, "957 Mbps"}, {52.24e6, bps, "52.2 Mbps"}, {999.6e6, bps, "1.00 Gbps"}, {914e3, bps, "914 kbps"}, {1.2e12, bps, "1.20 Tbps"}, {12, bps, "12 bps"}, {0, bps, "0 bps"},
		{0.004, bps, "<0.01 bps"}, {0.006, bps, "0.01 bps"}, {5e9, bytes, "5.00 GB"}, {834, apitypes.MeasureHosts, "834"}, {12_345, apitypes.MeasureHosts, "12,345"}, {12_345, apitypes.MeasureFlows, "12.3 k"},
		{999.6, apitypes.MeasureFlows, "1,000"}, {1500, apitypes.MeasurePacketsPerSecond, "1.50 kpps"}, {9e18, bytes, "9000 PB"},
	} {
		if got := amount(c.v, c.m); got != c.want {
			t.Errorf("%v %s is %q, want %q", c.v, c.m, got, c.want)
		}
	}
	for share, want := range map[float64]string{0.304: "30%", 0.029: "2.9%", 0.0004: "under 0.1%", 3.26: "326%", 1: "100%", 0.994: "99%", 0.9951: "99.5%", 0.99949: "99.9%", 0.9996: "99.9%", 0: "0%"} {
		if got := percent(share); got != want {
			t.Errorf("%v is %q, want %q", share, got, want)
		}
	}
	if got := showSigned(bps)(-36.5e6); got != "-36.5 Mbps" {
		t.Errorf("a decrease is %q", got)
	}
	if got := count(-1234567); got != "-1,234,567" {
		t.Errorf("a count is %q", got)
	}
}

func TestOnlyACompleteAnswerIsFullyCovered(t *testing.T) {
	for _, c := range []struct {
		share  *float64
		status apitypes.CoverageStatus
		want   string
	}{
		{new(1.0), "complete", "100% covered"}, {new(0.9996), "incomplete", "99.9% covered"}, {new(0.9999999999999999), "incomplete", "99.9% covered"},
		{new(1.0), "incomplete", "Not complete"}, {nil, "incomplete", "Coverage not known"}, {new(0.0), "none", "No data"},
	} {
		if got := covered(apitypes.Coverage{Share: c.share, Status: c.status}); got != c.want {
			t.Errorf("%v %s is %q, want %q", c.share, c.status, got, c.want)
		}
	}
}

func TestSpan(t *testing.T) {
	for d, want := range map[time.Duration]string{time.Hour: "1h", 10 * time.Second: "10s", 90 * time.Minute: "1h30m", 10 * time.Minute: "10m", time.Hour + 5*time.Second: "1h0m5s", 0: "0s", 20 * time.Hour: "20h"} {
		if got := span(d); got != want {
			t.Errorf("%v is %q, want %q", d, got, want)
		}
	}
}
