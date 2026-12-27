package tui

import (
	"math"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

var steps = []rune(" ▁▂▃▄▅▆▇█")

// gone stands for a point without data. It is no bar, so nobody reads it as 0.
const gone = '×'

// chart draws values as columns, w cells wide and h lines high. top is the value of the full height. A cell with a point
// that has no data shows the gap, also when its other points are known.
func chart(values []*float64, w, h int, top float64) []string {
	rows := make([]strings.Builder, h)
	for x := range w {
		v, known := cell(values, x, w)
		eighths := 0
		if known && top > 0 {
			eighths = min(8*h, max(1, int(math.Round(v/top*float64(8*h)))))
		}
		for y := range h {
			below := 8 * (h - 1 - y) // eighths under this line
			switch {
			case len(values) == 0:
				rows[y].WriteRune(' ')
			case !known && y == h-1:
				rows[y].WriteRune(gone)
			case known && y == h-1:
				rows[y].WriteRune(steps[max(1, min(8, eighths))]) // a measured 0 is the lowest bar
			default:
				rows[y].WriteRune(steps[max(0, min(8, eighths-below))])
			}
		}
	}
	out := make([]string, h)
	for y := range out {
		out[y] = rows[y].String()
	}
	return out
}

// cell is the mean of the points that share one cell. With fewer points than cells, a point fills several.
func cell(values []*float64, x, w int) (float64, bool) {
	n := len(values)
	if n == 0 {
		return 0, false
	}
	first := x * n / w
	some := values[first:max(first+1, (x+1)*n/w)]
	sum := 0.0
	for _, v := range some {
		if v == nil {
			return 0, false
		}
		sum += *v
	}
	return sum / float64(len(some)), true
}

func highest(lists ...[]*float64) float64 {
	top := 0.0
	for _, list := range lists {
		for _, v := range list {
			if v != nil {
				top = max(top, *v)
			}
		}
	}
	return top
}

func hasValue(lists ...[]*float64) bool {
	for _, list := range lists {
		if slices.ContainsFunc(list, func(v *float64) bool { return v != nil }) {
			return true
		}
	}
	return false
}

func hasGap(lists ...[]*float64) bool {
	for _, list := range lists {
		for _, v := range list {
			if v == nil {
				return true
			}
		}
	}
	return false
}

// small is a chart of one line on a scale of its own.
func small(values []*float64, w int) string { return chart(values, w, 1, highest(values))[0] }

// bar is a share of w cells.
func bar(v *float64, top float64, w int) string {
	if v == nil || top <= 0 {
		return ""
	}
	eighths := int(math.Round(*v / top * float64(8*w)))
	return strings.Repeat("█", eighths/8) + strings.TrimSpace(string([]rune(" ▏▎▍▌▋▊▉")[eighths%8]))
}

// traffic draws in and out over time on one scale, h lines in all: a line of words, and the chart.
func (m *Model) traffic(a *apitypes.Answer, w, h int) []string {
	in, outward := a.Total.PointsIn, a.Total.PointsOut
	top := highest(in, outward)
	var out []string
	ways := []struct {
		word   string
		of     apitypes.QueryDirection
		mean   *float64
		points []*float64
		look   func(string) string
	}{{"In ", apitypes.QueryDirectionIn, a.Total.In, in, blue}, {"Out", apitypes.QueryDirectionOut, a.Total.Out, outward, cyan}}
	each := h / 2
	if m.selection.direction != apitypes.QueryDirectionBoth {
		each = h
	}
	// The words of a chart of one line stand before it. They take what they need, up to three quarters, and what has no room
	// is left out whole: half a date is another date.
	most, label := w, w/2
	if each < 2 {
		most = w*3/4 - 1
	}
	words := make([]string, len(ways))
	for i, way := range ways {
		facts := []string{way.word + "  " + amount(way.mean, a.Measure)}
		if hasGap(way.points) {
			facts = append(facts, "× no data")
		}
		if a.Peak.Value > 0 && string(a.Peak.Direction) == string(way.of) {
			facts = append(facts, "peak "+amount(&a.Peak.Value, a.Measure)+" at "+m.clockOrDay(a.Peak.At))
		}
		words[i] = whole(facts, most)
		label = max(label, lipgloss.Width(words[i])+1)
	}
	for i, way := range ways {
		if m.selection.direction != apitypes.QueryDirectionBoth && m.selection.direction != way.of {
			continue
		}
		if each < 2 {
			out = append(out, left(words[i], label)+way.look(chart(way.points, w-label, 1, top)[0]))
			continue
		}
		out = append(out, left(words[i], w))
		for _, line := range chart(way.points, w, each-1, top) {
			out = append(out, way.look(line))
		}
	}
	return out
}

// clockOrDay has the day only when the period is longer than one. In a shorter one, the clock shows each time once.
func (m *Model) clockOrDay(t time.Time) string {
	if m.overADay() {
		return m.day(t) + ", " + m.clock(t)
	}
	return m.clock(t)
}

func (m *Model) overADay() bool {
	infos := m.infos()
	return len(infos) > 0 && infos[0].To.Sub(infos[0].From) > 24*time.Hour
}
