package investigate

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

var now = time.Date(2026, 12, 26, 15, 0, 40, 0, time.UTC)

func object(t *testing.T, text string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(text), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func codeOf(err error) string {
	p, _ := errors.AsType[apitypes.Problem](err)
	return p.Code
}

// A question that follows the clock asks for the same traffic for ever once it is pinned.
func TestFix(t *testing.T) {
	zone, err := time.LoadLocation("America/Chicago")
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		name, ask, want string
		source          apitypes.PinInputSource
		code            string
	}{
		{"an amount ends with the newest full minute", `{"time":{"last":"1h"},"limit":5}`, `{"time":{"from":"2026-12-26T13:58:00Z","to":"2026-12-26T14:58:00Z"},"limit":5}`, "query", ""},
		{"a list goes up to now", `{"time":{"last":"1h"}}`, `{"time":{"from":"2026-12-26T14:00:40Z","to":"2026-12-26T15:00:40Z"}}`, "listConversations", ""},
		{"a day begins in the zone of flo", `{"time":{"preset":"yesterday"}}`, `{"time":{"from":"2026-12-25T06:00:00Z","to":"2026-12-26T06:00:00Z"}}`, "query", ""},
		{"exact times stay", `{"time":{"from":"2026-12-20T10:00:00Z","to":"2026-12-20T11:00:00Z"}}`, `{"time":{"from":"2026-12-20T10:00:00Z","to":"2026-12-20T11:00:00Z"}}`, "query", ""},
		{"a day that is not over ends now", `{"time":{"from":"2026-12-26T06:00:00Z","to":"2026-12-27T06:00:00Z"}}`, `{"time":{"from":"2026-12-26T06:00:00Z","to":"2026-12-26T14:58:00Z"}}`, "query", ""},
		{"the other period too", `{"time":{"last":"1h"},"compare":{"with":"period","period":{"preset":"yesterday"}}}`, `{"time":{"from":"2026-12-26T13:58:00Z","to":"2026-12-26T14:58:00Z"},"compare":{"with":"period","period":{"from":"2026-12-25T06:00:00Z","to":"2026-12-26T06:00:00Z"}}}`, "query", ""},
		{"a grid has its times beside each other", `{"last":"24h"}`, `{"from":"2026-12-25T14:58:00Z","to":"2026-12-26T14:58:00Z"}`, "getCoverage", ""},
		{"a grid without a time", `{}`, `{"from":"2026-12-25T14:58:00Z","to":"2026-12-26T14:58:00Z"}`, "getLoss", ""},
		{"no time at all is for the route to refuse", `{"kind":"total"}`, `{"kind":"total"}`, "query", ""},
		{"a period of tomorrow", `{"time":{"from":"2026-12-27T06:00:00Z"}}`, ``, "query", "invalid"},
		{"a word", `{"time":{"last":"soon"}}`, ``, "query", "invalid"},
		{"a number for a time", `{"time":{"last":7}}`, ``, "query", "invalid"},
	} {
		ask := object(t, x.ask)
		err := Fix(x.source, ask, now, zone)
		if codeOf(err) != x.code || (err != nil) != (x.code != "") {
			t.Errorf("%s: %v", x.name, err)
		}
		if err == nil && !reflect.DeepEqual(ask, object(t, x.want)) {
			t.Errorf("%s: %v, want %s", x.name, ask, x.want)
		}
	}
}

func TestCheck(t *testing.T) {
	good := apitypes.PinInput{Title: " Traffic of S14 ", Page: "/explore?split=1", Ask: map[string]any{}}
	if err := Check(&good); err != nil || good.Title != "Traffic of S14" {
		t.Errorf("%v %q", err, good.Title)
	}
	for name, change := range map[string]func(*apitypes.PinInput){
		"no title":            func(p *apitypes.PinInput) { p.Title = " \n" },
		"another site":        func(p *apitypes.PinInput) { p.Page = "https://example.com/explore" },
		"another host":        func(p *apitypes.PinInput) { p.Page = "//example.com/explore" },
		"a turned slash":      func(p *apitypes.PinInput) { p.Page = `/\example.com` },
		"a script":            func(p *apitypes.PinInput) { p.Page = "javascript:alert(1)" },
		"a zero in the note":  func(p *apitypes.PinInput) { p.Note = "a\x00b" },
		"a zero in the asked": func(p *apitypes.PinInput) { p.Ask = map[string]any{"search": "a\x00b"} },
	} {
		p := good
		if change(&p); codeOf(Check(&p)) != "invalid" {
			t.Errorf("%s is taken", name)
		}
	}
}

func TestFewer(t *testing.T) {
	ask := map[string]any{"limit": 400.0}
	if !Fewer(ask, 2*MostAnswer) || ask["limit"] != 180.0 {
		t.Errorf("the limit is %v", ask["limit"])
	}
	for _, ask := range []map[string]any{{}, {"limit": 1.0}, {"limit": "many"}} {
		if Fewer(ask, 2*MostAnswer) {
			t.Errorf("%v gives fewer rows", ask)
		}
	}
}

func TestFull(t *testing.T) {
	x := &apitypes.Investigation{}
	for range 9 {
		x.Pins = append(x.Pins, apitypes.Pin{Answer: map[string]any{"text": strings.Repeat("x", MostAnswer)}})
	}
	if err := Full(x, MostAnswer/2); err != nil {
		t.Errorf("there is room: %v", err)
	}
	if err := Full(x, MostAnswer); codeOf(err) != "not_possible" {
		t.Errorf("there is no room: %v", err)
	}
}

func TestForReader(t *testing.T) {
	p := apitypes.Pin{Focus: apitypes.Focus{Search: "x"}, Answer: object(t, `{"info":{"coverage":{"notes":["A range is newer than the start of this period. Up to December 26, 14:00 its flows are found by their addresses, in the records.","Detail before December 16 has expired."]}},"rows":[]}`)}
	ForReader(&p)
	if raw, _ := json.Marshal(p.Answer); strings.Contains(string(raw), "newer") || !strings.Contains(string(raw), "has expired") || p.Focus.Search != "" {
		t.Errorf("a reader gets %s, %+v", raw, p.Focus)
	}
	ForReader(&apitypes.Pin{Answer: map[string]any{"info": 7}}) // another form stays as it is
}
