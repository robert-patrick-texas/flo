package tui

import (
	"fmt"

	"charm.land/lipgloss/v2"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
)

// overview is the first screen: the state of flo, the traffic over time, and the largest of each kind.
type overview struct{ lists }

func newOverview() *overview {
	return &overview{lists{all: []ranked{newRanked("apps", "app", ""), newRanked("sites", "near.site", ""), newRanked("hosts", "near.host", "")}}}
}

func (o overview) clone() screen {
	o.lists = o.lists.clone()
	return &o
}

func (o *overview) asks(s selection) []question {
	return append([]question{
		s.chart("time", apitypes.Query{Kind: apitypes.QueryKindSeries}),
		get("status", "/status", new(apitypes.Status), statusEvery),
	}, o.lists.asks(s)...)
}

func (*overview) keys() string { return "↑↓ move  Tab next list  Enter narrow" }

func (o *overview) draw(m *Model, w, h int) []string {
	out := append(m.state(w, 2), "")
	high := max(4, (h-len(out))*2/5)
	if a, words := got[apitypes.Answer](m, "time"); a != nil {
		out = append(out, m.traffic(a, w, high)...)
	} else {
		out = append(out, wrap(words, w)...)
	}
	out = append(out, "")
	return append(out, o.lists.draw(m, w, h-len(out))...)
}

// whole joins the facts that fit in a line. The most important ones come first.
func whole(facts []string, w int) string {
	out := cut(facts[0], w)
	for _, f := range facts[1:] {
		if lipgloss.Width(out+gap+f) <= w {
			out += gap + f
		}
	}
	return out
}

// state says in a line how flo is, and then what is wrong now, in most lines at most. The key i has all of it.
func (m *Model) state(w, most int) []string {
	s, words := got[apitypes.Status](m, "status")
	if s == nil {
		return wrap(words, w)[:1]
	}
	facts := []string{fmt.Sprintf("%s of %s routers report", format.Count(float64(s.RoutersReporting)), format.Count(float64(s.RoutersExpected))), rate(s.RecordsPerSecond) + " records/s"}
	if s.AlertsOpen > 0 { // "0 open alerts" could be false: see D-33
		facts = append(facts, format.Plural(s.AlertsOpen, "open alert"))
	}
	if s.SpoolRecords > 0 {
		facts = append(facts, format.Count(float64(s.SpoolRecords))+" records wait for the database")
	}
	if s.SendersWaiting > 0 {
		facts = append(facts, format.Plural(s.SendersWaiting, "new sender")+" to accept")
	}
	if left := s.DiskDaysLeft; left != nil && *left > 0 {
		facts = append(facts, "space for "+format.DaysLeft(*left))
	} else if left != nil {
		facts = append(facts, "disk limit reached")
	}
	out := []string{whole(facts, w)}
	for i, fault := range s.Faults {
		if i == most-1 && len(s.Faults) > most {
			words := fmt.Sprintf("! %d things are wrong. Key i shows them.", len(s.Faults))
			if i > 0 {
				words = fmt.Sprintf("! %d more are wrong. Key i shows them.", len(s.Faults)-i)
			}
			return append(out, alarm(left(words, w)))
		}
		out = append(out, alarm(left("! "+fault, w)))
	}
	return out
}
