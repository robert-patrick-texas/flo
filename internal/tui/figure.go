package tui

import (
	"strings"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
)

const noData = "no data"

// amount writes a value without its sign. nil is no data, and never 0.
func amount(v *float64, m apitypes.Measure) string {
	if v == nil {
		return noData
	}
	return format.Amount(*v, m)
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

// narrow writes a percentage in the few cells of a table.
func narrow(share float64) string { return strings.Replace(format.Percent(share), "under ", "<", 1) }

// rate writes how many records come in a second. A quiet router is not a silent one, so less than one is never 0.
func rate(n float64) string {
	if n > 0 && n < 0.5 {
		return "<1"
	}
	return format.Count(n)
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
