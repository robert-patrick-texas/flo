// Package format writes numbers as people read them: three figures, then a unit. web/src/lib/format.ts has the same
// rules, so that the same answer reads the same on the command line, in flo tui and on the pages. JSON, JSON Lines and
// CSV have the exact number and do not come here.
package format

import (
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

var units = map[apitypes.Measure][]string{
	apitypes.MeasureBitsPerSecond:    {"bps", "kbps", "Mbps", "Gbps", "Tbps", "Pbps"},
	apitypes.MeasureBytes:            {"bytes", "kB", "MB", "GB", "TB", "PB"},
	apitypes.MeasurePacketsPerSecond: {"pps", "kpps", "Mpps", "Gpps"},
	apitypes.MeasurePackets:          {"", "k", "M", "G", "T"},
	apitypes.MeasureFlows:            {"", "k", "M", "G", "T"},
	apitypes.MeasureHosts:            {""},
}

// Amount writes a value without its sign.
func Amount(v float64, m apitypes.Measure) string {
	names, v := units[m], math.Abs(v)
	if names[0] == "" && (len(names) == 1 || v < 1000) {
		return Count(v)
	}
	k := 0
	for v >= 999.5 && k < len(names)-1 {
		v /= 1000
		k++
	}
	return strings.TrimSpace(threeFigures(v, k == 0) + " " + names[k])
}

// Figure writes a number of 0 or more that has no unit of its own.
func Figure(v float64) string { return threeFigures(v, true) }

// DaysLeft writes how long a disk still lasts. It is rounded down, so nobody waits a day too long.
func DaysLeft(days float64) string {
	if days < 1 {
		return "<1 day"
	}
	return Plural(int64(days), "day")
}

// CannotJudge says how many alert rules flo cannot judge, or "". While there is one, no alert is no good news.
func CannotJudge(rules []apitypes.AlertRule) string {
	on, blind := 0, 0
	for _, r := range rules {
		if r.Enabled {
			on++
			if r.Problem != "" {
				blind++
			}
		}
	}
	if blind == 0 {
		return ""
	}
	return "flo cannot judge " + Count(float64(blind)) + " of " + Plural(on, "rule") + " now, so it does not know whether something is wrong. The reason: flo alerts rules"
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

// Count writes a whole number with a comma between thousands.
func Count(v float64) string {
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

// Plural writes "1 site" and "1,200 sites".
func Plural[N int | int64](n N, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return Count(float64(n)) + " " + one + "s"
}

// Some names the first ones of a list, and says how many more there are.
func Some(names []string, most int) string { return SomeOf(names[:min(most, len(names))], len(names)) }

// SomeOf does so for names that are cut already. all is how many there are.
func SomeOf(names []string, all int) string {
	said := strings.Join(names, ", ")
	if more := all - len(names); more > 0 {
		said += " and " + strconv.Itoa(more) + " more"
	}
	return said
}

// Changes says what an import did: "1,108 added, 3 changed, 0 removed".
func Changes[N int | int64](added, changed, removed N) string {
	return Count(float64(added)) + " added, " + Count(float64(changed)) + " changed, " + Count(float64(removed)) + " removed"
}

// Length writes a length of time in the largest unit that has two or more of it: 90 seconds, 119 minutes, 3 hours, 14 days. It is
// rounded, as on the pages. A single minute or hour is one.
func Length(d time.Duration) string {
	in := func(unit time.Duration) int64 { return int64(d.Round(unit) / unit) }
	switch s := in(time.Second); {
	case s < 120 && s != 60:
		return Plural(s, "second")
	case s < 7200 && s != 3600:
		return Plural(in(time.Minute), "minute")
	case s < 2*86400:
		return Plural(in(time.Hour), "hour")
	default:
		return Plural(in(24*time.Hour), "day")
	}
}

// Partly writes a share that is not all: it is rounded down, so 0.9999 is never 100%.
func Partly(share float64) string {
	return strconv.FormatFloat(math.Min(99.9, math.Floor(share*1000+1e-9)/10), 'f', 1, 64) + "%"
}

// Percent writes 0.304 as 30% and 0.029 as 2.9%.
func Percent(share float64) string {
	p := share * 100
	switch {
	case p > 0 && p < 0.1:
		return "under 0.1%"
	case p >= 99.5 && p < 100:
		return Partly(share)
	case p >= 9.95 || p == 0:
		return Count(p) + "%"
	}
	return fixed(p, 1) + "%"
}

// Covered says how complete an answer is. "100%" stands only where nothing is missing.
func Covered(c apitypes.Coverage) string {
	switch {
	case c.Status == apitypes.CoverageStatusNone:
		return "No data"
	case c.Share == nil:
		return "Coverage not known"
	case *c.Share < 1:
		return Partly(*c.Share) + " covered"
	case c.Status == apitypes.CoverageStatusComplete:
		return "100% covered"
	}
	return "Not complete"
}

// Unsure says that enough is missing in one of two periods to matter: less than 99% of it is covered, or nobody knows how much
// (docs/DECISIONS.md, P-20). The pages have the same rule in web/src/lib/frame/states.ts.
func Unsure(now, before apitypes.Coverage) bool {
	const enough = 0.99
	return slices.ContainsFunc([]apitypes.Coverage{now, before}, func(c apitypes.Coverage) bool {
		known := c.Status == apitypes.CoverageStatusIncomplete && c.Share != nil && *c.Share >= enough && *c.Share < 1 && c.Lost <= 1-enough
		return c.Status != apitypes.CoverageStatusComplete && !known
	})
}
