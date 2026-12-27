package tui

import (
	"math"
	"strconv"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// Numbers as people read them: three figures, then a unit. web/src/lib/format.ts has the same rules, so that the same
// answer reads the same in both.

var units = map[apitypes.Measure][]string{
	apitypes.MeasureBitsPerSecond:    {"bps", "kbps", "Mbps", "Gbps", "Tbps", "Pbps"},
	apitypes.MeasureBytes:            {"bytes", "kB", "MB", "GB", "TB", "PB"},
	apitypes.MeasurePacketsPerSecond: {"pps", "kpps", "Mpps", "Gpps"},
	apitypes.MeasurePackets:          {"", "k", "M", "G", "T"},
	apitypes.MeasureFlows:            {"", "k", "M", "G", "T"},
}

const noData = "no data"

// amount writes a value without its sign. nil is no data, and never 0.
func amount(v *float64, m apitypes.Measure) string {
	if v == nil {
		return noData
	}
	of, n, k := units[m], math.Abs(*v), 0
	if of[0] == "" && n < 1000 {
		return count(n)
	}
	for n >= 999.5 && k < len(of)-1 {
		n /= 1000
		k++
	}
	return strings.TrimSpace(three(n, k == 0) + " " + of[k])
}

func three(n float64, whole bool) string {
	digits := 2
	switch {
	case n == 0:
		return "0"
	case n < 0.005:
		return "<0.01"
	case whole && n == math.Trunc(n):
		digits = 0
	case n >= 99.95:
		digits = 0
	case n >= 9.995:
		digits = 1
	}
	return strconv.FormatFloat(n, 'f', digits, 64)
}

// signed writes a change, such as +339 Mbps.
func signed(v *float64, m apitypes.Measure) string {
	switch {
	case v == nil:
		return "-"
	case *v < 0:
		return "-" + amount(v, m)
	}
	return "+" + amount(v, m)
}

// count writes 12,345.
func count(n float64) string {
	s := strconv.FormatFloat(math.Round(n), 'f', 0, 64)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func plural(n int64, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return count(float64(n)) + " " + one + "s"
}

// partly writes a share that is not all: it is rounded down, so 0.9999 is never 100%.
func partly(share float64) string {
	return strconv.FormatFloat(min(99.9, math.Floor(share*1000+1e-9)/10), 'f', 1, 64) + "%"
}

// percent writes 0.304 as 30% and 0.029 as 2.9%.
func percent(share float64) string {
	p := share * 100
	switch {
	case p > 0 && p < 0.1:
		return "under 0.1%"
	case p >= 99.5 && p < 100:
		return partly(share)
	case p == 0, p >= 9.95:
		return count(p) + "%"
	}
	return strconv.FormatFloat(p, 'f', 1, 64) + "%"
}

// narrow writes a percentage in the few cells of a table.
func narrow(share float64) string { return strings.Replace(percent(share), "under ", "<", 1) }

// rate writes how many records come in a second. A quiet router is not a silent one, so less than one is never 0.
func rate(n float64) string {
	if n > 0 && n < 0.5 {
		return "<1"
	}
	return count(n)
}

// both adds in and out. known is false when one of them has no data: the sum is then only the least that it can be.
func both(in, out *float64, d apitypes.QueryDirection) (sum *float64, known bool) {
	switch {
	case d == apitypes.QueryDirectionIn:
		return in, in != nil
	case d == apitypes.QueryDirectionOut:
		return out, out != nil
	case in == nil && out == nil:
		return nil, false
	case in == nil:
		return out, false
	case out == nil:
		return in, false
	}
	v := *in + *out
	return &v, true
}

// figure is the number of a row. With one direction missing it says that the true one is this or more.
func figure(in, out *float64, d apitypes.QueryDirection, m apitypes.Measure) string {
	v, known := both(in, out, d)
	if v != nil && !known {
		return "≥" + amount(v, m)
	}
	return amount(v, m)
}

// part is the share of a row in the total, or "-" when one of them is not known.
func part(row, total apitypes.Row, d apitypes.QueryDirection) string {
	v, known := both(row.In, row.Out, d)
	of, all := both(total.In, total.Out, d)
	if !known || !all || *of <= 0 {
		return "-"
	}
	return narrow(*v / *of)
}
