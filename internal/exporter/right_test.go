package exporter

import (
	"testing"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// Routers that are set as the guide says: a small site with 3 flows a minute, and a data center with 20,000 records a second. No minute loses
// coverage, no event comes, and each byte stands in its minute. flo knows after three reports that a Juniper router repeats the start: so its
// first three minutes can say that they are incomplete.
func TestRightRouters(t *testing.T) {
	for _, c := range []struct {
		name            string
		juniper, uptime bool
		flows           float64 // new ones a second
		older           int
		minutes         int64
	}{
		{"a small site with a Cisco router", false, false, 0.05, 2, 120},
		{"a small site with a Juniper router", true, false, 0.05, 2, 120},
		{"a Cisco router with times by its uptime", false, true, 5, 200, 30},
		{"a data center with a Cisco router", false, false, 15_000, 300_000, 3},
		{"a data center with a Juniper router", true, false, 12_000, 300_000, 5},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := newSteady(t, c.juniper)
			s.uptime = c.uptime
			s.older(c.older)
			for sec := range c.minutes * 60 {
				s.random(start+sec*1000, c.flows)
				s.second(start + sec*1000 + 1000)
			}
			t.Logf("%d records a second", s.records/int(c.minutes*60))
			s.right(c.name, c.minutes, func(m int64) (from, to float32) {
				if c.juniper && m < 3 {
					return 0, 1
				}
				return 1, 1
			})
			if got := s.events(r01); len(got) > 0 {
				t.Errorf("events %v", got)
			}
		})
	}
}

// What a right router and its way to flo go through. A minute that says that it is complete is right each time, for a Cisco router and for a
// Juniper one, where flo cannot always know the record before. The records that come after a gap begin after it.
func TestRightRoutersInTrouble(t *testing.T) {
	const minutes, at = 24, 610 // seconds, when it begins
	for _, c := range []struct {
		name     string
		away     int64 // seconds without a packet
		trouble  func(s *steady, now int64)
		from, to int64 // minutes that do not have to be complete. The query layer knows that the time before a gap lacks its last reports
	}{
		{"flod starts again", 0, func(s *steady, _ int64) { s.restartFlod() }, 0, -1},
		{"the packets of a minute are lost", 60, func(s *steady, _ int64) {}, 9, 11},
		{"nothing comes for five minutes", 300, func(s *steady, _ int64) {}, 9, 15},
		{"the router starts again", 0, func(s *steady, now int64) { s.again(now) }, 0, -1},
		{"the table of flo is full", 0, func(s *steady, _ int64) { r := s.group.routers[r01]; r.long.most = len(r.long.flows) / 2 }, 0, -1},
	} {
		for _, juniper := range []bool{false, true} {
			s := newSteady(t, juniper)
			s.older(400)
			for sec := range int64(minutes * 60) {
				now := start + sec*1000
				if sec == at {
					c.trouble(s, now)
				}
				s.lost = sec >= at && sec < at+c.away
				s.random(now, 10)
				s.second(now + 1000)
			}
			s.right(c.name+map[bool]string{false: ", Cisco", true: ", Juniper"}[juniper], minutes, func(m int64) (from, to float32) {
				if juniper && m < 3 || m >= c.from && m <= c.to {
					return 0, 1
				}
				return 1, 1
			})
			for _, e := range s.events(r01) {
				if e != model.EventRestart && e != model.EventSilent && e != model.EventBack {
					t.Errorf("%s: an event %s", c.name, e)
				}
			}
		}
	}
}
