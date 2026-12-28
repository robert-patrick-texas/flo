package exporter

import (
	"fmt"
	"slices"
	"strings"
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

// NTP corrects the clock of a router while flows run, forward and back. Nobody knows the times of a flow that began by the old clock: so some
// minutes around it say nothing, one event names the jump, and nobody is told to change a timeout. A router that counts its times from its own
// start has them right all the time, and so has one whose clock moves by a second.
func TestAClockThatJumps(t *testing.T) {
	const minutes, at = 30, 1200
	for _, c := range []struct {
		name            string
		juniper, uptime bool
		step            int64 // seconds
		events          []model.EventKind
	}{
		{"a small site, Cisco", false, false, 600, []model.EventKind{model.EventClock, model.EventClock}},
		{"a small site, Juniper", true, false, 32, []model.EventKind{model.EventClock, model.EventClock}},
		{"a small site, Cisco", false, false, -50, []model.EventKind{model.EventClock, model.EventClock}},
		{"Cisco", false, false, 6, []model.EventKind{model.EventClock, model.EventClock}},
		{"Cisco", false, false, 32, []model.EventKind{model.EventClock, model.EventClock}},
		{"Cisco", false, false, 600, []model.EventKind{model.EventClock, model.EventClock}},
		{"Cisco", false, false, -50, []model.EventKind{model.EventClock, model.EventClock}},
		{"Cisco", false, false, -600, []model.EventKind{model.EventClock, model.EventClock}},
		{"Juniper", true, false, 600, []model.EventKind{model.EventClock, model.EventClock}},
		{"Juniper", true, false, -50, []model.EventKind{model.EventClock, model.EventClock}},
		{"times by uptime", false, true, 600, []model.EventKind{model.EventClock}},
		{"Cisco", false, false, 1, nil},
		{"Juniper", true, false, -1, nil},
	} {
		s := newSteady(t, c.juniper)
		if s.uptime, s.skew = c.uptime, -c.step*1000; c.events == nil {
			s.slack = 2 // flo lets a clock pass that is wrong by some seconds
		}
		flows, older := 3.0, 100
		if strings.HasPrefix(c.name, "a small site") {
			flows, older = 0.05, 2
		}
		s.older(older)
		for sec := range int64(minutes * 60) {
			if sec == at {
				s.skew = 0
			}
			s.random(start+sec*1000, flows)
			s.second(start + sec*1000 + 1000)
		}
		s.right(fmt.Sprintf("%s, %d seconds", c.name, c.step), minutes, func(m int64) (from, to float32) {
			switch {
			case len(c.events) == 2 && (m == 19 || m == 20):
				return 0, 0
			case len(c.events) == 2 && (m >= 17 && m <= 21 || c.step == -600 && m >= 8 && m <= 10), c.juniper && m < 3:
				return 0, 1
			}
			return 1, 1
		})
		if got := s.events(r01); !slices.Equal(got, c.events) {
			t.Errorf("%s, %d seconds: events %v, want %v", c.name, c.step, got, c.events)
		}
	}
}
