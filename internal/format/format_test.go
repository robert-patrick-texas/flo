package format

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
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
		{100500, bytes, "101 kB"}, {1125, bytes, "1.13 kB"}, {12250, bytes, "12.3 kB"}, {1625000, bytes, "1.63 MB"}, // half way goes up, as on the page
	} {
		if got := Amount(c.v, c.m); got != c.want {
			t.Errorf("%v %s is %q, want %q", c.v, c.m, got, c.want)
		}
	}
	for share, want := range map[float64]string{0.304: "30%", 0.029: "2.9%", 0.0004: "under 0.1%", 3.26: "326%", 1: "100%", 0.994: "99%", 0.0225: "2.3%", 0.0325: "3.3%", 0.9951: "99.5%", 0.99949: "99.9%", 0.9996: "99.9%", 0: "0%"} {
		if got := Percent(share); got != want {
			t.Errorf("%v is %q, want %q", share, got, want)
		}
	}
	for n, want := range map[float64]string{0: "0", 999: "999", 1000: "1,000", 1234567: "1,234,567", -1234: "-1,234", -123: "-123"} {
		if got := Count(n); got != want {
			t.Errorf("%v is %q, want %q", n, got, want)
		}
	}
	if got := Plural(1, "site") + ", " + Plural(int64(1200), "site"); got != "1 site, 1,200 sites" {
		t.Error(got)
	}
}

// The page itself writes the same numbers: its own code runs here, where node is there. A value half way between two is where
// strconv and toFixed differ.
func TestTheNumbersOfThePage(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not here, and it runs the code of the page")
	}
	values := []float64{0, 0.004, 1, 12.5, 100.5, 999.4, 999.5, 1125, 12250, 100500, 1625000, 598.5e9, 1234567, 9.995e6, 99.95e6}
	for i := range 2000 {
		values = append(values, float64(i)*0.125, float64(i)*5e4, math.Pow(1.013, float64(i)))
	}
	shares := []float64{0, 0.0225, 0.0325, 0.0995, 0.995, 0.9995, 1, 3.265}
	for i := range 2000 {
		shares = append(shares, float64(i)/1600)
	}
	ask, err := json.Marshal(map[string][]float64{"values": values, "shares": shares})
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Getenv("FLO_TEST_NOW") // never from Go's cache: see the Makefile
	c := exec.CommandContext(t.Context(), node, "--input-type=module", "-e", `import { percent, words } from './format.ts';
		let text = ''; for await (const part of process.stdin) text += part;
		const { values, shares } = JSON.parse(text);
		console.log(JSON.stringify([...['bytes', 'bits_per_second', 'packets', 'hosts'].flatMap((m) => values.map((v) => words(v, m))), ...shares.map(percent)]));`)
	c.Dir, c.Stdin = filepath.Join("..", "..", "web", "src", "lib"), bytes.NewReader(ask)
	said, err := c.Output()
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	var page, own []string
	if err := json.Unmarshal(said, &page); err != nil {
		t.Fatal(err)
	}
	for _, m := range []apitypes.Measure{apitypes.MeasureBytes, apitypes.MeasureBitsPerSecond, apitypes.MeasurePackets, apitypes.MeasureHosts} {
		for _, v := range values {
			own = append(own, Amount(v, m))
		}
	}
	for _, v := range shares {
		own = append(own, Percent(v))
	}
	if len(own) != len(page) {
		t.Fatalf("%d numbers here and %d on the page", len(own), len(page))
	}
	for i := range own {
		if own[i] != page[i] {
			t.Errorf("number %d is %q here and %q on the page", i, own[i], page[i])
		}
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
		if got := Covered(apitypes.Coverage{Share: c.share, Status: c.status}); got != c.want {
			t.Errorf("%v %s is %q, want %q", c.share, c.status, got, c.want)
		}
	}
}

func TestSome(t *testing.T) {
	names := []string{"S01", "S02", "S03", "S04"}
	for got, want := range map[string]string{Some(nil, 3): "", Some(names[:3], 3): "S01, S02, S03", Some(names, 3): "S01, S02, S03 and 1 more", SomeOf(names[:2], 9): "S01, S02 and 7 more"} {
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

func TestLength(t *testing.T) {
	for d, want := range map[time.Duration]string{0: "0 seconds", time.Second: "1 second", time.Minute: "1 minute", 90 * time.Second: "90 seconds", 2 * time.Minute: "2 minutes", time.Hour: "1 hour", 61 * time.Minute: "61 minutes",
		119 * time.Minute: "119 minutes", 2 * time.Hour: "2 hours", 24 * time.Hour: "24 hours", 47 * time.Hour: "47 hours", 14 * 24 * time.Hour: "14 days",
		173 * time.Second: "3 minutes", 13*time.Hour + 50*time.Minute: "14 hours", 90 * time.Hour: "4 days", 738214 * time.Second: "9 days"} {
		if got := Length(d); got != want {
			t.Errorf("Length(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestDaysLeft(t *testing.T) {
	for days, want := range map[float64]string{0: "<1 day", 0.4: "<1 day", 1: "1 day", 1.5: "1 day", 6.6: "6 days", 1200: "1,200 days"} {
		if got := DaysLeft(days); got != want {
			t.Errorf("%v gives %q, want %q", days, got, want)
		}
	}
}

func TestALittleMissingLeavesAChangeSure(t *testing.T) {
	is := func(status apitypes.CoverageStatus, share, lost float64) apitypes.Coverage {
		return apitypes.Coverage{Status: status, Share: &share, Lost: lost}
	}
	whole, some := is(apitypes.CoverageStatusComplete, 1, 0), apitypes.CoverageStatusIncomplete
	for _, c := range []struct {
		name        string
		now, before apitypes.Coverage
		want        bool
	}{
		{"both complete", whole, whole, false},
		{"99.9% covered", is(some, 0.999, 0), is(some, 0.99, 0.001), false},
		{"98.9% covered", is(some, 0.989, 0), whole, true},
		{"98.9% of the other one", whole, is(some, 0.989, 0), true},
		{"2% lost", is(some, 0.999, 0.02), whole, true},
		{"another site was silent, and nobody knows how much is missing", is(some, 1, 0), whole, true},
		{"not known", whole, apitypes.Coverage{Status: some}, true},
		{"none", is(apitypes.CoverageStatusNone, 0, 0), whole, true},
	} {
		if got := Unsure(c.now, c.before); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}
