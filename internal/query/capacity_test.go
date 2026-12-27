package query

import (
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestALineHasTheTimeOfItsBytes: the router of S01 carries 6,000 bytes in each minute, and says nothing in the first two. What it
// carried then came later, in a long flow. No step of the line is above the 800 bps of every minute, as in TestARateHasTheTimeOfItsBytes.
func TestALineHasTheTimeOfItsBytes(t *testing.T) {
	p, s := database(t), settings()
	minutes(t, p, s, "198.18.1.10", "198.18.200.5", at(12, 0), at(13, 0), 6000, nil)
	early := during(at(12, 0), at(12, 2))
	healthy(t, p, at(8, 0), at(15, 0), func(_ uint32, _ model.Direction, when time.Time) float64 {
		if early(when) {
			return 0
		}
		return 1
	})
	var lines []uint32
	for _, x := range s.Interfaces {
		if x.Router == 301 {
			lines = append(lines, x.ID)
		}
	}
	for _, step := range []time.Duration{CapacityMinutes, time.Hour} {
		steps, busy := 0, 0
		_, _, err := querier(p, s).CapacityFlows(t.Context(), model.Viewer{Role: model.ReadOnly}, lines, at(12, 0), at(13, 0), step, func(c CapacityStep) {
			steps++
			if c.Bytes == 0 {
				return
			}
			if busy++; c.Bytes*8/c.Seconds != 800 {
				t.Errorf("a step of %v at %v: %v bytes in %v s, want 800 bps", step, time.Unix(c.From, 0).UTC(), c.Bytes, c.Seconds)
			}
		})
		if err != nil || busy != 2*int(time.Hour/step) || steps != 2*len(lines)*int(time.Hour/step) {
			t.Errorf("steps of %v: %d with traffic of %d, %v", step, busy, steps, err)
		}
	}
}

// TestAPeriodThatBeganAMomentAgo has no full step yet. The step before it is no answer.
func TestAPeriodThatBeganAMomentAgo(t *testing.T) {
	clock := new(model.TestClock)
	clock.Set(at(15, 5)) // the newest full minute ends at 15:03
	q := querier(nil, settings(), func(o *Options) { o.Clock = clock })
	for _, c := range []struct{ from, begin, end time.Time }{{at(15, 0), at(15, 0), at(15, 0)}, {at(14, 57), at(14, 55), at(15, 0)}, {at(16, 0), at(16, 0), at(16, 0)}} {
		from, to, err := q.CapacityPeriod(model.TimeRange{From: c.from, To: at(17, 0)}, CapacityMinutes)
		if err != nil || !from.Equal(c.begin) || !to.Equal(c.end) {
			t.Errorf("from %s: %s to %s, %v", c.from, from, to, err)
		}
	}
}
