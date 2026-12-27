package cli

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
)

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
	return func(v any) string { return format.Amount(number(v), m) }
}

func showSigned(m apitypes.Measure) func(any) string {
	return func(v any) string { return sign(number(v)) + format.Amount(number(v), m) }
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

func showCount(v any) string { return format.Count(number(v)) }

// showRate is for a small number whose title has the unit. A sender of 0.6 packets a second is no silent one.
func showRate(v any) string { return format.Figure(number(v)) }

func showPercent(v any) string { return format.Percent(number(v)) }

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

// bytesOf reads 1000000, 1e6 and 1MB, with the units of the search: 1 MB is 1,000,000 bytes.
func bytesOf(s string) (float64, error) {
	digits, times := strings.ToUpper(s), 1.0
	for i, unit := range []string{"KB", "MB", "GB", "TB", "PB"} {
		if before, ok := strings.CutSuffix(digits, unit); ok {
			digits, times = strings.TrimSpace(before), math.Pow(1000, float64(i+1))
		}
	}
	n, err := strconv.ParseFloat(digits, 64)
	if err != nil || !(n >= 0) || math.IsInf(n*times, 0) {
		return 0, errors.New("must be a number of 0 or more, such as 1000000 or 1MB")
	}
	return n * times, nil
}

// enough says that so little of a period is missing that a change is sure (P-20 in docs/DECISIONS.md). The pages have the same rule: slight
// in web/src/lib/frame/states.ts. A share of 1 with a gap: nobody knows how much is missing.
func enough(c apitypes.Coverage) bool {
	if c.Status != apitypes.CoverageStatusIncomplete {
		return c.Status == apitypes.CoverageStatusComplete
	}
	return c.Share != nil && *c.Share >= .99 && *c.Share < 1 && c.Lost <= .01
}
