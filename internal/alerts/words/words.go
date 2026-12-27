// Package words puts alert rules, and the numbers of an alert, into words. It asks no database.
package words

import (
	"math"
	"strconv"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

var units = map[apitypes.Measure][]string{
	apitypes.MeasureBitsPerSecond:    {" bps", " kbps", " Mbps", " Gbps", " Tbps", " Pbps"},
	apitypes.MeasurePacketsPerSecond: {" pps", " kpps", " Mpps", " Gpps"},
	apitypes.MeasureBytes:            {" bytes", " kB", " MB", " GB", " TB", " PB"},
	apitypes.MeasureFlows:            {" flows a minute"},
}

// Amount writes a number with three figures and its unit, as the pages do: web/src/lib/format.ts. A round one is short: 1 Gbps.
func Amount(v float64, m apitypes.Measure) string {
	names := units[m]
	if len(names) < 2 {
		return Count(int64(math.Round(v))) + first(names)
	}
	k := 0
	for v >= 999.5 && k < len(names)-1 {
		v /= 1000
		k++
	}
	return figures(v) + names[k]
}

func first(names []string) string {
	if len(names) == 0 {
		return ""
	}
	return names[0]
}

func figures(v float64) string {
	if v > 0 && v < 0.005 { // never a zero that was not measured
		return "less than 0.01"
	}
	if short := strconv.FormatFloat(v, 'f', -1, 64); len(short) <= 4 {
		return short
	}
	switch {
	case v >= 99.95:
		return strconv.FormatFloat(v, 'f', 0, 64)
	case v >= 9.995:
		return strconv.FormatFloat(v, 'f', 1, 64)
	}
	return strconv.FormatFloat(v, 'f', 2, 64)
}

// Count writes a whole number with commas.
func Count(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0 && s[i-1] != '-'; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// Many writes a number with its word: "1 host", "12 hosts".
func Many(n int64, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return Count(n) + " " + word + "s"
}

// Minutes writes a length of time: "7 minutes", "3 hours".
func Minutes(n int64) string {
	switch {
	case n >= 48*60:
		return Many(n/(24*60), "day")
	case n >= 120 || n == 60:
		return Many(n/60, "hour")
	}
	return Many(n, "minute")
}

// Percent writes a share of 1. Less than all is never written as 100%.
func Percent(share float64) string {
	p := share * 100
	switch {
	case p > 0 && p < 0.1:
		return "less than 0.1%"
	case p < 10:
		return strconv.FormatFloat(math.Floor(p*10+1e-9)/10, 'f', -1, 64) + "%"
	}
	return strconv.FormatFloat(math.Floor(p+1e-9), 'f', 0, 64) + "%"
}

// Lasts is how many minutes a rule waits. One that says nothing opens after the first.
func Lasts(c *apitypes.RuleContent) int64 { return max(1, c.ForMinutes) }

// LeastLosing is the shortest time, in minutes, over which flo measures the loss of a router.
const LeastLosing = 5

// Losing is how many minutes a rule about lost records looks at: one bad minute says little.
func Losing(c *apitypes.RuleContent) int64 { return max(LeastLosing, c.ForMinutes) }

// MeasureOf is what a rule measures. Without a word it is the rate in bits.
func MeasureOf(c *apitypes.RuleContent) apitypes.Measure {
	if c.Measure == "" {
		return apitypes.MeasureBitsPerSecond
	}
	return c.Measure
}

// Judges says whether a rule can have a limit in this measure: a rate, or flows. How large an amount is depends on how long flo
// counts, and hosts of two minutes do not add up.
func Judges(m apitypes.Measure) bool {
	return m == apitypes.MeasureBitsPerSecond || m == apitypes.MeasurePacketsPerSecond || m == apitypes.MeasureFlows
}

// Rule says in one sentence when a rule opens an alert.
func Rule(kind string, c *apitypes.RuleContent) string {
	lasts := " for " + Minutes(Lasts(c))
	switch kind {
	case "traffic":
		return "When " + traffic(c) + " is " + limits(c) + lasts
	case "unusual":
		s := "When " + traffic(c) + " is over " + times(c.Times) + " the usual value of this hour and weekday" + lasts
		if c.Minimum > 0 {
			s += ", and at least " + Amount(c.Minimum, MeasureOf(c))
		}
		return s
	case "circuit":
		return "When " + oneOf(len(c.Circuits), "circuit") + " is over " + number(c.Percent) + "% of its rate" + lasts
	case "router":
		return "When " + router(c)
	case "contact":
		if n := len(c.Ranges); n > 0 {
			return "When a host has contact with " + oneOf(n, "range")
		}
		return "When a host has contact with a watched or threat range"
	case "fan-out":
		s := "When a host" + where(c) + " starts conversations with " + Count(c.Contacts) + " other hosts or more in an hour"
		if c.Minimum > 0 {
			s += ", and sends at least " + Amount(c.Minimum, apitypes.MeasureBytes)
		}
		return s
	}
	return ""
}

func router(c *apitypes.RuleContent) string {
	s := oneOf(len(c.Routers), "router")
	if c.SilentMinutes > 0 {
		s += " sends nothing for " + Minutes(c.SilentMinutes)
	}
	if c.Percent > 0 {
		if c.SilentMinutes > 0 {
			s += ", or"
		}
		s += " loses over " + number(c.Percent) + "% of its records in " + Minutes(Losing(c))
	}
	return s
}

func number(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func times(v float64) string { return number(v) + " times" }

func oneOf(n int, word string) string {
	switch n {
	case 0:
		return "a " + word
	case 1:
		return "the chosen " + word
	}
	return "one of " + Count(int64(n)) + " " + word + "s"
}

func limits(c *apitypes.RuleContent) string {
	m := MeasureOf(c)
	switch {
	case c.Over > 0 && c.Under > 0:
		return "over " + Amount(c.Over, m) + " or under " + Amount(c.Under, m)
	case c.Over > 0:
		return "over " + Amount(c.Over, m)
	}
	return "under " + Amount(c.Under, m)
}

func traffic(c *apitypes.RuleContent) string {
	s := which(c)
	if s == "" {
		s = "all traffic"
	}
	if d := c.Focus.Direction; d == "in" || d == "out" {
		s += ", " + string(d) + "bound,"
	}
	return s
}

func where(c *apitypes.RuleContent) string {
	if s := which(c); s != "" {
		return " in " + s
	}
	return ""
}

// which says what traffic was chosen, or nothing. A selection holds numbers, and the pages know their names.
func which(c *apitypes.RuleContent) string {
	search := ""
	if c.Focus.Search != "" {
		search = " that matches \"" + c.Focus.Search + "\""
	}
	switch {
	case len(c.Focus.Selection) > 0:
		return "the chosen traffic" + search
	case search != "":
		return "traffic" + search
	}
	return ""
}
