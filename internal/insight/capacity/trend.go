package capacity

import (
	"math"
	"slices"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

const (
	window   = 60             // days that a line looks back over
	fewest   = 10             // working days that a line needs
	fullDay  = 20             // hours of a day that must be known
	farthest = 2 * 365        // days ahead that flo dares to name
	month    = 30             // days
	day      = 24 * time.Hour // of the calendar, counted in UTC
	dateOnly = time.DateOnly  // how a day goes to the page
)

// calendar has the working days of a window: which one each hour belongs to, and how many days after the first one it is.
type calendar struct {
	of    []int // by hour: place in days, or -1
	days  []string
	after []float64
	last  time.Time // the day on which the window ends, at midnight UTC
}

func newCalendar(from, to time.Time, zone *time.Location) *calendar {
	date := func(t time.Time) time.Time {
		y, m, d := t.In(zone).Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	c := &calendar{of: make([]int, int(to.Sub(from)/time.Hour)), last: date(to.Add(-1))}
	first := date(from)
	for i := range c.of {
		at := date(from.Add(time.Duration(i) * time.Hour))
		c.of[i] = -1
		if !working(at) {
			continue
		}
		if name := at.Format(dateOnly); len(c.days) == 0 || c.days[len(c.days)-1] != name {
			c.days, c.after = append(c.days, name), append(c.after, float64(at.Sub(first)/day))
		}
		c.of[i] = len(c.days) - 1
	}
	return c
}

// busy gives the busy hour of each day: the 95th percentile of its hours. nil: too few hours of the day are known.
func (c *calendar) busy(w *way) []*float64 {
	hours := make([][]float64, len(c.days))
	for i, d := range c.of {
		if d < 0 {
			continue
		}
		if m := w.mean(i); m != nil {
			hours[d] = append(hours[d], *m)
		}
	}
	out := make([]*float64, len(c.days))
	for i, list := range hours {
		if len(list) >= fullDay {
			out[i] = rank95(list)
		}
	}
	return out
}

// line is a straight line through the busy hours of the working days.
type line struct {
	days  int     // that it goes through
	slope float64 // bit/s for each day
	at0   float64 // on the first day of the window
	clear bool    // it goes up or down by more than the usual ups and downs
}

// fit draws the line. Its slope is the middle one of the slopes between any two days (Theil and Sen), so a few odd days, such as
// holidays, do not bend it. It is clear when the days that are higher than an earlier one are more, or fewer, than chance gives:
// the test of Mann and Kendall, at 95%.
func fit(after []float64, busy []*float64) *line {
	var x, y, slopes []float64
	for i, v := range busy {
		if v != nil {
			x, y = append(x, after[i]), append(y, *v)
		}
	}
	n := len(x)
	if n < fewest {
		return nil
	}
	up := 0
	for i := range x {
		for j := range i {
			slopes = append(slopes, (y[i]-y[j])/(x[i]-x[j]))
			switch {
			case y[i] > y[j]:
				up++
			case y[i] < y[j]:
				up--
			}
		}
	}
	l := &line{days: n, slope: median(slopes)}
	rest := make([]float64, n)
	for i := range x {
		rest[i] = y[i] - l.slope*x[i]
	}
	l.at0 = median(rest)
	l.clear = math.Abs(float64(up)) > 1.96*math.Sqrt(float64(n*(n-1)*(2*n+5))/18)
	return l
}

func median(list []float64) float64 {
	slices.Sort(list)
	n := len(list)
	return (list[(n-1)/2] + list[n/2]) / 2
}

func (l *line) on(after float64) float64 { return max(0, l.at0+l.slope*after) }

// reaches gives how many days after today the line comes to a level. 0: it is there already. False: never, or too far away.
func (l *line) reaches(level, today float64) (float64, bool) {
	now := l.on(today)
	switch {
	case now >= level:
		return 0, true
	case !l.clear || l.slope <= 0:
		return 0, false
	}
	days := max(1, math.Round((level-now)/l.slope))
	return days, days <= farthest
}

// today is how many days the window has before its last one.
func (c *calendar) today(from time.Time, zone *time.Location) float64 {
	y, m, d := from.In(zone).Date()
	return float64(c.last.Sub(time.Date(y, m, d, 0, 0, 0, 0, time.UTC)) / day)
}

// days turns the line into what the page draws.
func (c *calendar) answer(w *way, today float64) (apitypes.BusyDays, *line) {
	out := apitypes.BusyDays{Busy: c.busy(w)}
	l := fit(c.after, out.Busy)
	if l == nil {
		return out, nil
	}
	out.First, out.Last, out.Clear = new(l.on(c.after[0])), new(l.on(c.after[len(c.after)-1])), l.clear
	if w.rate > 0 {
		out.Over80On, out.FullOn = c.date(l, 0.8*w.rate, today), c.date(l, w.rate, today)
	}
	return out, l
}

// date is the day on which a line comes to a level. A line that is there already gives the last working day, also on a weekend.
func (c *calendar) date(l *line, level, today float64) *string {
	days, ok := l.reaches(level, today)
	switch {
	case !ok:
		return nil
	case days == 0:
		return new(c.days[len(c.days)-1])
	}
	return new(c.last.Add(time.Duration(days) * day).Format(dateOnly))
}
