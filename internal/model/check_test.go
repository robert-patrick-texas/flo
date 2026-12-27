package model

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

func TestCheck(t *testing.T) {
	is := func(field string, values ...string) []Term { return []Term{{Field: field, Values: values}} }
	over := []Term{{Field: "bytes", Op: apitypes.TermOpOver, Values: []string{"1000"}}}
	for _, c := range []struct {
		name string
		role AccountRole
		q    Question
		code string // "": the question is good
	}{
		{"a site by application", ReadOnly, Question{View: apitypes.QueryViewCounted, Terms: is("site", "101"), GroupBy: []string{"app"}}, ""},
		{"group to group", ReadOnly, Question{View: apitypes.QueryViewCounted, GroupBy: []string{"near.group", "far.group"}}, ""},
		{"a field that is none", ReadOnly, Question{GroupBy: []string{"nonsense"}}, "invalid"},
		{"a term that is none", ReadOnly, Question{Terms: is("rubbish", "1")}, "invalid"},
		{"a term without a value", ReadOnly, Question{Terms: is("site")}, "invalid"},
		{"an address cannot be a column", ReadOnly, Question{GroupBy: []string{"far.address"}}, "invalid"},
		{"over a site", ReadOnly, Question{Terms: []Term{{Field: "site", Op: apitypes.TermOpOver, Values: []string{"101"}}}}, "invalid"},
		{"is 1000 bytes", ReadOnly, Question{Whole: true, Terms: is("bytes", "1000")}, "invalid"},
		{"interfaces, but which?", ReadOnly, Question{View: apitypes.QueryViewInterface, Terms: is("site", "101")}, "not_possible"},
		{"one router", ReadOnly, Question{View: apitypes.QueryViewInterface, Terms: is("router", "301")}, ""},
		{"a size of a conversation", ReadOnly, Question{Whole: true, Terms: over}, ""},
		{"a size of nothing", ReadOnly, Question{Terms: over}, "not_possible"},
		{"the data center on the way", ReadOnly, Question{View: apitypes.QueryViewInterface, GroupBy: []string{"near.site", "data_center"}}, ""},
		{"the data center on the way, of counted traffic", ReadOnly, Question{View: apitypes.QueryViewCounted, GroupBy: []string{"near.site", "data_center"}}, "not_possible"},
		{"a data center alone", ReadOnly, Question{View: apitypes.QueryViewInterface, GroupBy: []string{"data_center"}}, "not_possible"},
		{"threat, as a reader", ReadOnly, Question{Terms: is("far.class", "extranet", "threat")}, "refused"},
		{"threat, as an operator", Operator, Question{Terms: is("far.class", "threat")}, ""},
		{"extranet, as a reader", ReadOnly, Question{Terms: is("far.class", "extranet")}, ""},
	} {
		var p apitypes.Problem
		if err := (Viewer{Role: c.role}).Check(c.q); err != nil && !errors.As(err, &p) {
			t.Errorf("%s: %v is no Problem", c.name, err)
		}
		if p.Code != c.code {
			t.Errorf("%s: %q, want %q", c.name, p.Code, c.code)
		}
	}
}

func TestViewFor(t *testing.T) {
	router := []Term{{Field: "site", Values: []string{"101"}}, {Field: "router", Values: []string{"301"}}}
	without := []Term{{Field: "router", Op: apitypes.TermOpNot, Values: []string{"301"}}}
	for _, c := range []struct {
		view  apitypes.QueryView
		terms []Term
		want  apitypes.QueryView
	}{
		{apitypes.QueryViewCounted, router, apitypes.QueryViewInterface},
		{apitypes.QueryViewCounted, router[:1], apitypes.QueryViewCounted},
		{apitypes.QueryViewCounted, without, apitypes.QueryViewCounted},
		{apitypes.QueryViewOutside, router, apitypes.QueryViewOutside},
		{apitypes.QueryViewCounted, []Term{{Field: "carrier", Values: []string{"Example Carrier"}}}, apitypes.QueryViewInterface},
	} {
		if got := ViewFor(c.view, c.terms); got != c.want {
			t.Errorf("%s with %v: %s, want %s", c.view, c.terms, got, c.want)
		}
	}
}

func TestSettled(t *testing.T) {
	now := time.Date(2026, 12, 26, 0, 1, 40, 0, time.UTC)
	got := Settled(now)
	if want := time.Date(2026, 12, 25, 23, 59, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("at %v the newest full minute ends at %v, want %v", now, got, want)
	}
	from, to, err := Resolve(TimeRange{Preset: apitypes.TimeRangePresetToday}, got, time.UTC)
	if err != nil || to.Sub(from) != 24*time.Hour-time.Minute {
		t.Errorf("just after midnight, today is %v to %v (%v)", from, to, err)
	}
}

// What a person reads names no file and no word of the code.
func TestWordsForWhatIsNotKnown(t *testing.T) {
	if got := Role(0).String() + " " + Scope(9).String(); got != "unknown(0) unknown(9)" {
		t.Errorf("unknown values are %q", got)
	}
	for _, q := range []Question{{Terms: []Term{{Field: "nosuch", Values: []string{"1"}}}}, {GroupBy: []string{"nosuch"}}} {
		var p apitypes.Problem
		if err := (Viewer{Role: Admin}).Check(q); !errors.As(err, &p) || p.Next == "" || strings.Contains(p.Next, "contract") {
			t.Errorf("%+v: %+v", q, err)
		}
	}
}
