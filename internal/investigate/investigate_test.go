package investigate

import (
	"encoding/json"
	"errors"
	"net/netip"
	"reflect"
	"slices"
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
		{"records too", `{"time":{"last":"1h"}}`, `{"time":{"from":"2026-12-26T14:00:40Z","to":"2026-12-26T15:00:40Z"}}`, "listFlows", ""},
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
		"a long selection":    func(p *apitypes.PinInput) { p.Focus.Search = strings.Repeat("x", MostQuestion) },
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
	pin := func(size int) *apitypes.Pin {
		return &apitypes.Pin{Focus: apitypes.Focus{Search: strings.Repeat("x", size)}} // each part of a pin counts
	}
	if err := Full(x, pin(MostAnswer/2)); err != nil || len(x.Pins) != 9 {
		t.Errorf("there is room: %v", err)
	}
	if err := Full(x, pin(MostAnswer)); codeOf(err) != "not_possible" {
		t.Errorf("there is no room: %v", err)
	}
	if err := Full(&apitypes.Investigation{Pins: make([]apitypes.Pin, mostPins)}, pin(1)); codeOf(err) != "not_possible" {
		t.Errorf("there are too many: %v", err)
	}
}

// TestTwoAnswers: a pin has a second answer only where a read-only account gets another one, and each viewer sees one of them.
func TestTwoAnswers(t *testing.T) {
	const one = `{"next":"c1","rows":[1,2],"info":{"from":"2026-12-26T14:00:00Z","took_ms":5,"age_seconds":4},"inside":{"info":{"took_ms":1}}}`
	for name, x := range map[string]struct {
		reader, operator, shown string // "": he does not get the pin
	}{
		"the same, a little later": {`{"next":"c2","rows":[1,2],"info":{"from":"2026-12-26T14:00:00Z","took_ms":9,"age_seconds":5},"inside":{"info":{"took_ms":7}}}`, "[1,2]", "[1,2]"},
		"another one":              {`{"rows":[3],"info":{"from":"2026-12-26T14:00:00Z","took_ms":5}}`, "[1,2]", "[3]"},
		"refused":                  {"", "[1,2]", ""},
	} {
		show := func(reader bool) string {
			var p apitypes.Pin
			var theirs []byte
			if x.reader != "" {
				theirs = []byte(x.reader)
			}
			if err := Keep(&p, []byte(one), theirs); err != nil || !p.Cut {
				t.Fatalf("%v, cut %v", err, p.Cut)
			}
			if _, two := p.Answer[ForReaders]; two != (name != "the same, a little later") {
				t.Errorf("%s: a second answer is %v", name, two)
			}
			if !Show(&p, reader) {
				return ""
			}
			if p.Answer["next"] != nil || p.Answer[ForReaders] != nil {
				t.Errorf("%s: %v", name, p.Answer)
			}
			raw, _ := json.Marshal(p.Answer["rows"])
			return string(raw)
		}
		if got := show(false); got != x.operator {
			t.Errorf("%s: an operator sees %s", name, got)
		}
		if got := show(true); got != x.shown {
			t.Errorf("%s: a reader sees %s", name, got)
		}
	}
}

func TestPeriods(t *testing.T) {
	for text, want := range map[string]string{
		`{"info":{"from":"2026-12-26T14:00:00Z","resolution":"hour"},"before":{"from":"2026-12-25T14:00:00Z"},"rows":[]}`:                                 "26 25",
		`{"inside":{"info":{"from":"2026-12-24T14:00:00Z"}},"outside":{"info":{"from":"2026-12-23T14:00:00Z"},"before":{"from":"2026-12-22T14:00:00Z"}}}`: "24 23o 22o",
		`{"info":7,"in":{"hops":[]}}`: "",
		`{}`:                          "",
	} {
		got := []string{}
		for _, p := range Periods(&apitypes.Pin{Answer: object(t, text)}) {
			day := p.From.Format("02")
			if p.Outside {
				day += "o"
			}
			got = append(got, day)
		}
		wanted := strings.Fields(want)
		slices.Sort(got)
		slices.Sort(wanted)
		if !slices.Equal(got, wanted) {
			t.Errorf("%s: %v, want %s", text, got, want)
		}
	}
}

func TestNames(t *testing.T) {
	secret := []netip.Prefix{netip.MustParsePrefix("203.0.113.9/32"), netip.MustParsePrefix("2001:db8:9::/48")}
	host := func(text string) apitypes.Focus {
		return apitypes.Focus{Selection: []apitypes.Term{{Field: "host", Values: []string{text}}}}
	}
	for _, x := range []struct {
		pin  apitypes.Pin
		want bool
	}{
		{apitypes.Pin{Page: "/explore?split=1", Focus: host("203.0.113.8")}, false},
		{apitypes.Pin{Page: "/hosts/203.0.113.9"}, true},
		{apitypes.Pin{Page: "/explore?open=2001%3ADB8%3A9%3A%3A%2F48"}, true},
		{apitypes.Pin{Page: "/explore", Focus: host("203.0.113.9")}, true},
		{apitypes.Pin{Page: "/explore", Focus: apitypes.Focus{Search: "port 445 203.0.113.9/32"}}, true},
		{apitypes.Pin{Page: "/explore", Focus: apitypes.Focus{Search: "src:203.0.113.9 dst.address:2001:db8:9::/48"}}, true},
		{apitypes.Pin{Page: "/explore?a=%zz"}, true}, // nobody can read it
		// Other addresses that begin with the same text, and other ways to write the same one.
		{apitypes.Pin{Page: "/hosts/203.0.113.90"}, false},
		{apitypes.Pin{Page: "/explore", Focus: host("1203.0.113.9")}, false},
		{apitypes.Pin{Page: "/explore", Focus: apitypes.Focus{Search: "address:2001:db8:9::/480"}}, false},
		{apitypes.Pin{Page: "/hosts/::ffff:203.0.113.9"}, true},
		{apitypes.Pin{Page: "/explore", Focus: apitypes.Focus{Search: "address:2001:0db8:0009::0/48"}}, true},
	} {
		if got := Names(&x.pin, secret); got != x.want {
			t.Errorf("%s %+v: %v", x.pin.Page, x.pin.Focus, got)
		}
		if Names(&x.pin, nil) {
			t.Errorf("%s names a range, and there is none", x.pin.Page)
		}
	}
}
