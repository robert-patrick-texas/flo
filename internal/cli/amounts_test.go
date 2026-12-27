package cli

import (
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

func TestAChangeHasItsSign(t *testing.T) {
	show := showSigned(apitypes.MeasureBitsPerSecond)
	for v, want := range map[float64]string{-36.5e6: "-36.5 Mbps", 2e9: "+2.00 Gbps", 0: "0 bps"} {
		if got := show(v); got != want {
			t.Errorf("%v is %q, want %q", v, got, want)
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
