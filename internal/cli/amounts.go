package cli

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// Numbers as people read them: three figures, then a unit. web/src/lib/format.ts writes them in the same way, so a
// number in a table is the one on the page. JSON, JSON Lines and CSV have the exact number.

var units = map[apitypes.Measure][]string{
	apitypes.MeasureBitsPerSecond:    {"bps", "kbps", "Mbps", "Gbps", "Tbps", "Pbps"},
	apitypes.MeasureBytes:            {"bytes", "kB", "MB", "GB", "TB", "PB"},
	apitypes.MeasurePacketsPerSecond: {"pps", "kpps", "Mpps", "Gpps"},
	apitypes.MeasurePackets:          {"", "k", "M", "G", "T"},
	apitypes.MeasureFlows:            {"", "k", "M", "G", "T"},
	apitypes.MeasureHosts:            {""},
}

func amount(v float64, m apitypes.Measure) string {
	names, v := units[m], math.Abs(v)
	if names[0] == "" && (len(names) == 1 || v < 1000) {
		return count(v)
	}
	k := 0
	for v >= 999.5 && k < len(names)-1 {
		v /= 1000
		k++
	}
	return strings.TrimSpace(threeFigures(v, k == 0) + " " + names[k])
}

func threeFigures(v float64, whole bool) string {
	places := 2
	switch {
	case v == 0 || whole && v == math.Trunc(v), v >= 99.95:
		places = 0
	case v < 0.005:
		return "<0.01"
	case v >= 9.995:
		places = 1
	}
	return fixed(v, places)
}

// fixed is toFixed of the web pages for a number of 0 or more: half way goes up. strconv goes to the even digit there.
func fixed(v float64, places int) string {
	exact := new(big.Rat).SetFloat64(v)
	if exact == nil { // no number, and it shows
		return strconv.FormatFloat(v, 'f', places, 64)
	}
	return exact.FloatString(places)
}

// count writes a whole number with a comma between thousands.
func count(v float64) string {
	s := strconv.FormatFloat(math.Round(v), 'f', 0, 64)
	digits := strings.TrimPrefix(s, "-")
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "," + digits[i:]
	}
	if strings.HasPrefix(s, "-") {
		return "-" + digits
	}
	return digits
}

func plural(n int64, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return count(float64(n)) + " " + one + "s"
}

// partly never writes 100% for a share that is less.
func partly(share float64) string {
	return strconv.FormatFloat(math.Min(99.9, math.Floor(share*1000+1e-9)/10), 'f', 1, 64) + "%"
}

func percent(share float64) string {
	p := share * 100
	switch {
	case p > 0 && p < 0.1:
		return "under 0.1%"
	case p >= 99.5 && p < 100:
		return partly(share)
	case p >= 9.95 || p == 0:
		return count(p) + "%"
	}
	return fixed(p, 1) + "%"
}

// covered says how complete an answer is. "100%" stands only where nothing is missing.
func covered(c apitypes.Coverage) string {
	switch {
	case c.Status == apitypes.CoverageStatusNone:
		return "No data"
	case c.Share == nil:
		return "Coverage not known"
	case *c.Share < 1:
		return partly(*c.Share) + " covered"
	case c.Status == apitypes.CoverageStatusComplete:
		return "100% covered"
	}
	return "Not complete"
}

// The forms of a cell, for Column.Show.

func number(v any) float64 {
	switch v := v.(type) {
	case float64:
		return v
	case int64:
		return float64(v)
	case int:
		return float64(v)
	}
	return math.NaN() // a mistake of this program, and it shows
}

func showAs(m apitypes.Measure) func(any) string {
	return func(v any) string { return amount(number(v), m) }
}

func showSigned(m apitypes.Measure) func(any) string {
	return func(v any) string { return sign(number(v)) + amount(number(v), m) }
}

func sign(v float64) string {
	switch {
	case v > 0:
		return "+"
	case v < 0:
		return "-"
	}
	return ""
}

func showCount(v any) string { return count(number(v)) }

func showPercent(v any) string { return percent(number(v)) }

func showYesNo(v any) string {
	if v == true {
		return "yes"
	}
	return "no"
}

// showTime writes a time as the clock on the wall shows it in the time zone of flo.
func showTime(zone *time.Location) func(any) string {
	return func(v any) string {
		if t, ok := v.(time.Time); ok {
			return t.In(zone).Format("2006-01-02 15:04:05")
		}
		return fmt.Sprint(v)
	}
}

// span writes a length of time without its empty ends: 1h and not 1h0m0s.
func span(d time.Duration) string {
	s := d.String()
	for _, empty := range []string{"m0s", "h0m"} {
		if strings.HasSuffix(s, empty) {
			s = s[:len(s)-2]
		}
	}
	return s
}

// known gives the value of a number that can be missing. nil is "not known", and never 0.
func known[T any](v *T) any {
	if v == nil {
		return nil
	}
	return *v
}

// moment gives a time that can be missing.
func moment(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}
