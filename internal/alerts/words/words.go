// Package words puts alert rules, and the numbers of an alert, into words. It asks no database.
package words

import (
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
)

// Amount writes a number with its unit, as the pages do. A limit that a person typed is short where it is round: 1 Gbps.
func Amount(v float64, m apitypes.Measure) string {
	if m == apitypes.MeasureFlows {
		return format.Count(v) + " flows a minute"
	}
	return format.Amount(v, m)
}

// Limit writes a number that a person typed, such as the limit of a rule: 1 Gbps, and not 1.00 Gbps.
func Limit(v float64, m apitypes.Measure) string {
	number, unit, _ := strings.Cut(Amount(v, m), " ")
	if strings.Contains(number, ".") {
		number = strings.TrimRight(strings.TrimRight(number, "0"), ".")
	}
	return number + " " + unit
}

// Minutes writes a length of time: "7 minutes", "3 hours".
func Minutes(n int64) string { return format.Length(time.Duration(n) * time.Minute) }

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
			s += ", and at least " + Limit(c.Minimum, MeasureOf(c))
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
		s := "When a host" + where(c) + " starts conversations with " + format.Count(float64(c.Contacts)) + " other hosts or more in an hour"
		if c.Minimum > 0 {
			s += ", and sends at least " + Limit(c.Minimum, apitypes.MeasureBytes)
		}
		return s
	case "reached":
		return "When the Internet reaches a server that is not marked as public"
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
	return "one of " + format.Count(float64(n)) + " " + word + "s"
}

func limits(c *apitypes.RuleContent) string {
	m := MeasureOf(c)
	switch {
	case c.Over > 0 && c.Under > 0:
		return "over " + Limit(c.Over, m) + " or under " + Limit(c.Under, m)
	case c.Over > 0:
		return "over " + Limit(c.Over, m)
	}
	return "under " + Limit(c.Under, m)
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
