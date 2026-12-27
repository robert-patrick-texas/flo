package tui

import (
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// maxTerms is what the API takes (contract/openapi/query.yaml).
const maxTerms = 50

// choice is one part of the selection, with its words.
type choice struct {
	term  apitypes.Term
	label string
}

// selection is what every screen is about. It stays from screen to screen.
type selection struct {
	choices   []choice
	time      apitypes.TimeRange
	direction apitypes.QueryDirection
	measure   apitypes.Measure
}

func usual() selection {
	return selection{time: apitypes.TimeRange{Last: "1h"}, direction: apitypes.QueryDirectionBoth, measure: apitypes.MeasureBitsPerSecond}
}

// with adds choices, but none twice. The selection of the screen before keeps its own list.
func (s selection) with(more ...choice) selection {
	s.choices = slices.Clone(s.choices)
	for _, c := range more {
		if !slices.ContainsFunc(s.choices, func(had choice) bool { return reflect.DeepEqual(had.term, c.term) }) {
			s.choices = append(s.choices, c)
		}
	}
	return s
}

func (s selection) terms() []apitypes.Term {
	var out []apitypes.Term
	for _, c := range s.choices {
		out = append(out, c.term)
	}
	return out
}

func (s selection) words() string {
	if len(s.choices) == 0 {
		return "All traffic"
	}
	var out []string
	for _, c := range s.choices {
		out = append(out, c.label)
	}
	return strings.Join(out, " + ")
}

// query fills the question of a chart with the selection.
func (s selection) query(q apitypes.Query) apitypes.Query {
	q.Selection, q.Time, q.Direction, q.Measure = s.terms(), s.time, s.direction, s.measure
	q.View = model.ViewFor(apitypes.QueryViewCounted, q.Selection)
	return q
}

// focus is the selection for the page of one thing. The first choice is the thing itself, and the address of the page
// already names it.
func (s selection) focus() apitypes.Focus {
	return apitypes.Focus{Selection: s.terms()[1:], Time: s.time, Direction: apitypes.FocusDirection(s.direction)}
}

// every is how much newer the newest data must be before the same question is asked again. 0: never.
func (s selection) every() time.Duration {
	switch {
	case !s.time.To.IsZero():
		return 0
	case s.time.Preset == apitypes.TimeRangePresetYesterday:
		return time.Hour // it is another day after midnight
	case strings.HasSuffix(s.time.Last, "d"):
		return 5 * time.Minute
	}
	return time.Minute
}

var periods = []struct {
	words string
	time  apitypes.TimeRange
}{
	{"Last 15 minutes", apitypes.TimeRange{Last: "15m"}},
	{"Last hour", apitypes.TimeRange{Last: "1h"}},
	{"Last 6 hours", apitypes.TimeRange{Last: "6h"}},
	{"Last 24 hours", apitypes.TimeRange{Last: "24h"}},
	{"Last 7 days", apitypes.TimeRange{Last: "7d"}},
	{"Last 30 days", apitypes.TimeRange{Last: "30d"}},
	{"Today", apitypes.TimeRange{Preset: apitypes.TimeRangePresetToday}},
	{"Yesterday", apitypes.TimeRange{Preset: apitypes.TimeRangePresetYesterday}},
	{"Today and yesterday", apitypes.TimeRange{Preset: apitypes.TimeRangePresetTodayAndYesterday}},
}

func periodWords(t apitypes.TimeRange) string {
	for _, p := range periods {
		if p.time == t {
			return p.words
		}
	}
	if t.Last != "" {
		return "Last " + t.Last
	}
	return "From and to"
}

var errPeriod = apitypes.Invalid("The period is not clear.", "Write 90m, 6h or 7d, or a start and an end such as 2026-12-26 08:00 to 2026-12-26 10:00.")

// readPeriod reads a typed period: 90m, or "08:00 to 10:00", with a date before each time or none for today.
func readPeriod(text string, now time.Time, zone *time.Location) (apitypes.TimeRange, error) {
	text = strings.ToLower(strings.TrimSpace(text))
	from, to, found := strings.Cut(text, " to ")
	t := apitypes.TimeRange{Last: text}
	if found {
		a, okA := readMoment(from, now, zone)
		b, okB := readMoment(to, now, zone)
		if !okA || !okB {
			return t, errPeriod
		}
		t = apitypes.TimeRange{From: a, To: b}
	}
	if text == "" {
		return t, errPeriod
	}
	if _, _, err := model.Resolve(t, now, zone); err != nil {
		return t, err
	}
	return t, nil
}

func readMoment(text string, now time.Time, zone *time.Location) (time.Time, bool) {
	text = strings.TrimSpace(text)
	if t, err := time.ParseInLocation("2006-01-02 15:04", text, zone); err == nil {
		return t.UTC(), true
	}
	t, err := time.ParseInLocation("2006-01-02 15:04", now.In(zone).Format("2006-01-02 ")+text, zone)
	return t.UTC(), err == nil
}

var measures = []apitypes.Measure{apitypes.MeasureBitsPerSecond, apitypes.MeasureBytes, apitypes.MeasurePacketsPerSecond, apitypes.MeasurePackets, apitypes.MeasureFlows}

var measureWords = map[apitypes.Measure]string{apitypes.MeasureBitsPerSecond: "bits a second", apitypes.MeasureBytes: "bytes",
	apitypes.MeasurePacketsPerSecond: "packets a second", apitypes.MeasurePackets: "packets", apitypes.MeasureFlows: "flows"}

var directions = []apitypes.QueryDirection{apitypes.QueryDirectionBoth, apitypes.QueryDirectionIn, apitypes.QueryDirectionOut}

var directionWords = map[apitypes.QueryDirection]string{apitypes.QueryDirectionBoth: "in and out", apitypes.QueryDirectionIn: "in only", apitypes.QueryDirectionOut: "out only"}

// after gives the next value of a list, or the one before with step -1. After the last one comes the first.
func after[T comparable](list []T, now T, step int) T {
	return list[(slices.Index(list, now)+step+len(list))%len(list)]
}
