package tunnels

import (
	"math"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/tunnels"
)

// TestJudge: a range for each way of wrapping, by its share of the packets, and the margins. Then the same with other limits.
func TestJudge(t *testing.T) {
	of := func(bytes, packets float64) amount { return amount{bytes, packets} }
	only := func(w tunnels.Wrap, bytes, packets float64) map[tunnels.Wrap]amount {
		return map[tunnels.Wrap]amount{w: of(bytes, packets)}
	}
	inside := of(1_000_000, 1000) // so ESP in UDP is 1,062,000 to 1,085,000, and with the margins 955,800 to 1,356,250
	for name, x := range map[string]struct {
		inside    amount
		wraps     map[tunnels.Wrap]amount
		fit       string
		low, high float64
	}{
		"as expected":               {inside, only(tunnels.ESPInUDP, 1_070_000, 1000), "fits", 955_800, 1_356_250},
		"just enough":               {inside, only(tunnels.ESPInUDP, 955_800, 1000), "fits", 955_800, 1_356_250},
		"one byte less":             {inside, only(tunnels.ESPInUDP, 955_799, 1000), "less", 955_800, 1_356_250},
		"just not too much":         {inside, only(tunnels.ESPInUDP, 1_356_250, 1000), "fits", 955_800, 1_356_250},
		"one byte more":             {inside, only(tunnels.ESPInUDP, 1_356_251, 1000), "more", 955_800, 1_356_250},
		"nothing outside":           {inside, nil, "less", 945_000, 1_387_500}, // any of the four: 50 to 110
		"IKE alone":                 {inside, only(tunnels.Control, 5000, 50), "less", 945_000, 1_387_500},
		"two ways, half and half":   {inside, map[tunnels.Wrap]amount{tunnels.ESP: of(500_000, 500), tunnels.TLS: of(560_000, 500)}, "fits", 951_300, 1_366_875},
		"small packets, as a call":  {of(200_000, 1000), only(tunnels.ESP, 256_000, 1000), "fits", 228_600, 346_250},
		"small packets, a part":     {of(200_000, 1000), only(tunnels.ESP, 210_000, 800), "less", 228_600, 346_250},
		"over IPv6":                 {inside, only(tunnels.ESP, 1_076_000, 1000), "fits", 948_600, 1_346_250},
		"no traffic at all":         {amount{}, nil, "fits", 0, 0},
		"nothing inside, much more": {amount{}, only(tunnels.ESP, 900_000, 900), "more", 0, 0},
	} {
		v := judge(model.Limits{}, x.inside, x.wraps, 0, 0)
		if v.fit != x.fit || math.Abs(v.low-x.low) > .01 || math.Abs(v.high-x.high) > .01 {
			t.Errorf("%s: %+v, and not %+v", name, v, x)
		}
	}
	// A tunnel at rest says that it is there. That is no traffic that comes from elsewhere.
	if v := judge(model.Limits{}, amount{}, only(tunnels.ESPInUDP, 250_000, 2000), 2, 300); v.fit != "fits" {
		t.Errorf("two tunnels at rest for 5 minutes: %+v", v)
	}
	narrow := model.LimitsOf(map[model.LimitKey]int64{model.LimitESPUDPLow: 70, model.LimitESPUDPHigh: 72, model.LimitTunnelUnder: 0, model.LimitTunnelOver: 1})
	for bytes, want := range map[float64]string{1_069_999: "less", 1_070_000: "fits", 1_082_720: "fits", 1_082_721: "more"} {
		if v := judge(narrow, inside, only(tunnels.ESPInUDP, bytes, 1000), 0, 0); v.fit != want {
			t.Errorf("%v bytes with other limits: %+v, want %s", bytes, v, want)
		}
	}
}

// TestWhatFits: the amount by which flo judged stands beside the good range, in the same unit. What a tunnel adds is an average.
func TestWhatFits(t *testing.T) {
	out := func(kinds map[tunnels.Wrap]amount) *traffic {
		all := &traffic{wraps: kinds}
		for _, a := range kinds {
			all.ways[model.In] = all.ways[model.In].plus(a)
		}
		return all
	}
	two := map[tunnels.Wrap]amount{tunnels.UDP: {840_000, 800}, tunnels.TLS: {230_000, 200}}
	for want, x := range map[string]struct {
		lines int
		wraps map[tunnels.Wrap]amount
	}{
		"Outside 1.07 MB. Good: 956 kB to 1.36 MB. The tunnel adds 70 bytes to a packet on average: ESP in UDP.":              {1, map[tunnels.Wrap]amount{tunnels.ESPInUDP: {1_070_000, 1000}}},
		"Outside 1.07 MB. Good: 947 kB to 1.37 MB. The tunnels add 70 bytes to a packet on average: UDP tunnel 79%, TLS 21%.": {2, two},
		"Outside 960 kB. Good: 956 kB to 1.36 MB. Encrypted as ESP in UDP.":                                                   {1, map[tunnels.Wrap]amount{tunnels.ESPInUDP: {960_000, 900}}},
		"Outside 1.00 MB. Good: 945 kB to 1.39 MB. The tunnel adds 1 byte to a packet on average.":                            {1, map[tunnels.Wrap]amount{tunnels.Control: {1_001_000, 900}}},
		"47% is missing outside: flo saw 563 kB. Good: 956 kB to 1.36 MB.":                                                    {1, map[tunnels.Wrap]amount{tunnels.ESPInUDP: {563_000, 500}}},
		"More goes through the gateway than comes out inside: flo saw 2.00 MB. Good: 956 kB to 1.36 MB.":                      {1, map[tunnels.Wrap]amount{tunnels.ESPInUDP: {2_000_000, 2000}}},
	} {
		s := said{r: &report{now: new(model.Settings)}, c: &model.Connection{Tunnels: make([]model.Tunnel, x.lines)}, x: new(apitypes.ConnectionCompared), out: out(x.wraps)}
		s.in.ways[model.Out] = amount{1_000_000, 1000}
		v := judge(model.Limits{}, s.in.both(), s.out.wraps, 0, 0)
		if s.judged(v); s.x.Text != want || v.outside != s.out.both().bytes || strings.HasPrefix(want, "Outside") != (s.x.Fit == "fits") {
			t.Errorf("%s: %q, want %q", s.x.Fit, s.x.Text, want)
		}
	}
}
