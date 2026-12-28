package api

import (
	"encoding/json"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

type object = map[string]any

func (w *world) investigation(title string) apitypes.Investigation {
	w.t.Helper()
	return made[apitypes.Investigation](w.bench, w.operator, "POST", "/investigations", apitypes.InvestigationInput{Title: title, Ticket: "INC-1234", Open: true})
}

func pinPath(x apitypes.Investigation) string {
	return fmt.Sprintf("/investigations/%d/pins?revision=%d", x.Id, x.Revision)
}

func pinAsk(more object) object {
	q := object{"view": "counted", "kind": "ranking", "measure": "bytes", "group_by": []string{"near.site"}, "time": object{"last": "2h"}}
	for name, v := range more {
		q[name] = v
	}
	return q
}

func pinOf(source string, ask object) object {
	return object{"title": "Chart", "page": "/explore", "visual": "bars", "source": source, "ask": ask, "note": "Backup began at 10:00."}
}

func rawOf(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

// TestAPinKeepsWhatItShowed: the answer of a pin is the one of its question, it stays when time goes on, and the question that it
// keeps gives the same numbers again.
func TestAPinKeepsWhatItShowed(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	x := w.investigation("S01 slow on Friday")
	live := made[apitypes.Answer](w.bench, w.operator, "POST", "/query", pinAsk(nil))
	x = made[apitypes.Investigation](w.bench, w.operator, "POST", pinPath(x), pinOf("query", pinAsk(nil)))
	p := x.Pins[0]
	same := func(when string, got any) {
		t.Helper()
		if rawOf(got) != rawOf(live.Rows) {
			t.Errorf("%s: %s, want %s", when, rawOf(got), rawOf(live.Rows))
		}
	}
	same("the kept answer", p.Answer["rows"])
	if p.Id != "n1" || p.By != "Example operator" || p.Cut || p.Expired == nil || *p.Expired || x.Owner != "Example operator" || x.Ticket != "INC-1234" {
		t.Errorf("the pin is %+v of %s", p, x.Owner)
	}
	if at := p.Ask["time"].(object); at["last"] != nil || at["to"] != w.end.UTC().Format(time.RFC3339) {
		t.Errorf("the time is %v", at)
	}
	w.later(3 * time.Hour)
	same("asked again later", made[apitypes.Answer](w.bench, w.reader, "POST", "/query", p.Ask).Rows)
	same("read again later", made[apitypes.Investigation](w.bench, w.reader, "GET", "/investigations/"+text(x.Id), nil).Pins[0].Answer["rows"])

	// Other routes: one with its time in the query, a list, and one that a later release builds.
	x = made[apitypes.Investigation](w.bench, w.operator, "POST", pinPath(x), pinOf("getCoverage", object{"last": "6h"}))
	x = made[apitypes.Investigation](w.bench, w.operator, "POST", pinPath(x), pinOf("listConversations", object{"view": "counted", "time": object{"last": "6h"}, "limit": 1}))
	if n := len(x.Pins[1].Answer["sites"].([]any)); n != 3 {
		t.Errorf("the grid has %d sites", n)
	}
	if talks := x.Pins[2]; len(talks.Answer["items"].([]any)) != 1 || !talks.Cut || talks.Answer["next"] != nil {
		t.Errorf("the list has %v, cut %v", talks.Answer, talks.Cut)
	}
}

func TestPinsThatAreRefused(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	x := w.investigation("Case")
	path := pinPath(x)
	w.wants(w.reader, "POST", path, pinOf("query", pinAsk(nil)), 403, "refused")
	w.wants(w.reader, "POST", "/investigations", apitypes.InvestigationInput{Title: "Mine", Open: true}, 403, "refused")
	w.wants(w.operator, "DELETE", fmt.Sprintf("/investigations/%d?revision=1", x.Id), nil, 403, "refused")
	w.wants(w.operator, "POST", strings.Replace(path, "revision=1", "revision=7", 1), pinOf("query", pinAsk(nil)), 409, "wrong_revision")
	w.wants(w.operator, "POST", "/investigations/999999/pins?revision=1", pinOf("query", pinAsk(nil)), 404, "not_found")
	w.wants(w.operator, "POST", path, pinOf("query", pinAsk(object{"group_by": []string{"color"}})), 400, "invalid")
	w.wants(w.operator, "POST", path, pinOf("query", pinAsk(object{"color": "red"})), 400, "invalid")
	w.wants(w.operator, "POST", path, pinOf("getLoss", object{"last": "6h", "color": "red"}), 400, "invalid")
	w.wants(w.operator, "POST", path, pinOf("getInterfacePage", object{"time": object{"last": "6h"}}), 400, "invalid")
	w.wants(w.operator, "POST", path, pinOf("exportEverything", object{}), 400, "invalid")
	bad := pinOf("query", pinAsk(nil))
	bad["page"] = "//example.com"
	w.wants(w.operator, "POST", path, bad, 400, "invalid")
	if got := made[apitypes.Investigation](w.bench, w.operator, "GET", "/investigations/"+text(x.Id), nil); len(got.Pins) != 0 || got.Revision != 1 {
		t.Errorf("after requests that failed: %+v", got)
	}
	token := person{secret: made[apitypes.NewToken](w.bench, w.admin, "POST", "/tokens", apitypes.TokenInput{Kind: "service", Name: "Script", Role: "operator", Days: 1}).Secret}
	w.wants(token, "POST", "/investigations", apitypes.InvestigationInput{Title: "Of nobody", Open: true}, 422, "not_possible")
	made[apitypes.Investigation](w.bench, token, "POST", path, pinOf("query", pinAsk(nil))) // a token may pin: the investigation is of a person
}

const watched = "203.0.113.9"

// watch puts one address on the list of threats, which nothing else names, and lets S01 send to it.
func (w *world) watch() {
	w.t.Helper()
	w.old() // the label is no news
	_, _, err := w.store.Watched.Create(w.t.Context(), w.actor(w.operator), apitypes.WatchRangeInput{Prefix: watched + "/32", Class: "threat", Owner: "Example", Reason: "Ticket 4711", Confirm: true, Enabled: true}, false)
	must(w.t, err)
	w.carry(append([]flow{{"198.18.1.10", watched, "S01 hosts", 443, 205}, {"198.18.1.10", "203.0.113.77", "S01 hosts", 443, 5000}}, usual...)...)
}

// tellsNothing looks for the watched range in all that a read-only account gets of an investigation. Only the pin By range is his.
func (w *world) tellsNothing(id int64, number string) {
	w.t.Helper()
	for _, path := range []string{"/investigations/" + text(id), "/investigations", "/investigations?find=case", "/history/investigation/" + text(id)} {
		r := w.send(w.reader, "GET", path, nil)
		body := string(r.body)
		for _, word := range []string{watched, "threat", "4711", "hidden", "newer than", "for_readers", `"` + number + `"`} {
			if strings.Contains(body, word) {
				w.t.Errorf("%s tells a reader %q: %s", path, word, body)
			}
		}
		if strings.HasPrefix(path, "/investigations") && (strings.Contains(body, `"title":"Chart"`) || strings.Count(body, `"title":"By range"`) != 1 || !strings.Contains(body, `"expired_pins":0`)) {
			w.t.Errorf("%s: a reader gets %s", path, body)
		}
	}
}

// TestAPinAboutAWatchedRange: an operator pins charts that name a range which only the watch list knows. A read-only account
// sees none of them, and no word about it. An admin sees all (D-26, P-17).
func TestAPinAboutAWatchedRange(t *testing.T) {
	w := newWorld(t)
	w.watch()
	x := w.investigation("Case")
	number := ""
	for _, r := range w.store.Current().Ranges {
		if r.Prefix.String() == watched+"/32" {
			number = strconv.Itoa(int(r.Number))
		}
	}
	pins := []object{}
	for _, ask := range []object{
		pinAsk(object{"search": "far.class:threat"}),
		pinAsk(object{"search": watched}),
		pinAsk(object{"selection": []object{{"field": "far.range", "values": []string{number}}}}),
		pinAsk(object{"group_by": []string{"far.range"}, "limit": 50}),
		pinAsk(object{"group_by": []string{"far.class"}}),
		pinAsk(object{"group_by": []string{"far.host"}, "limit": 50}),
	} {
		pins = append(pins, pinOf("query", ask))
	}
	pins = append(pins, pinOf("listFlows", object{"view": "counted", "time": object{"last": "6h"}}))
	// Charts that say nothing of it, on a page that does.
	for _, more := range []object{
		{"page": "/hosts/" + watched},
		{"focus": object{"search": "far.class:threat", "time": object{"last": "1h"}}},
		{"focus": object{"selection": []object{{"field": "far.range", "values": []string{number}}}, "time": object{"last": "1h"}}},
	} {
		p := pinOf("query", pinAsk(nil))
		maps.Copy(p, more)
		pins = append(pins, p)
	}
	for _, p := range pins {
		x = made[apitypes.Investigation](w.bench, w.operator, "POST", pinPath(x), p)
	}
	// S02 never met the range, and the page had S02 selected, which the chart leaves out.
	harmless := pinOf("query", pinAsk(object{"group_by": []string{"far.range"}, "selection": []object{{"field": "near.site", "values": []string{text(w.site["S02"])}}}}))
	harmless["title"], harmless["focus"] = "By range", object{"selection": []object{{"field": "site", "values": []string{text(w.site["S02"])}}}, "time": object{"last": "1h"}}
	x = made[apitypes.Investigation](w.bench, w.operator, "POST", pinPath(x), harmless)
	for name, who := range map[string]person{"an operator": w.operator, "an admin": w.admin} {
		got := made[apitypes.Investigation](w.bench, who, "GET", "/investigations/"+text(x.Id), nil)
		if len(got.Pins) != len(pins)+1 || got.Pins[len(pins)-2].Focus.Search != "far.class:threat" || !strings.Contains(rawOf(got.Pins[len(pins)].Answer), "newer than") || strings.Contains(rawOf(got), "for_readers") {
			t.Errorf("%s sees %d pins, the last one is %s", name, len(got.Pins), rawOf(got.Pins[len(got.Pins)-1]))
		}
	}
	w.tellsNothing(x.Id, number)
	if got := made[apitypes.Investigation](w.bench, w.reader, "GET", "/investigations/"+text(x.Id), nil); len(got.Pins[0].Focus.Selection) != 1 {
		t.Errorf("a reader opens another view: %+v", got.Pins[0].Focus)
	}
	if r := w.send(w.nobody, "GET", "/investigations/"+text(x.Id), nil); r.status != 401 {
		t.Errorf("nobody gets %d", r.status)
	}
}

// TestAReaderGetsHisOwnAnswer: a pin shows a read-only account what the same question gives him, whether a range is watched or
// not. So no number and no missing word tells him that there is one.
func TestAReaderGetsHisOwnAnswer(t *testing.T) {
	for _, watching := range []bool{false, true} {
		t.Run(fmt.Sprintf("watching %v", watching), func(t *testing.T) {
			w := newWorld(t)
			if watching {
				w.watch()
			} else {
				w.carry(usual...)
			}
			for _, ask := range []object{
				pinAsk(object{"group_by": []string{"far.class"}, "limit": 1}),
				pinAsk(object{"group_by": []string{"far.class"}, "limit": 2}),
				pinAsk(object{"group_by": []string{"far.class"}, "limit": 1, "kind": "series"}),
				pinAsk(object{"group_by": []string{"far.class", "app"}, "limit": 1}),
				pinAsk(object{"group_by": []string{"far.range"}, "limit": 1}),
				pinAsk(object{"group_by": []string{"far.organization"}}),
			} {
				x := made[apitypes.Investigation](w.bench, w.operator, "POST", pinPath(w.investigation("Case")), pinOf("query", ask))
				got := made[apitypes.Investigation](w.bench, w.reader, "GET", "/investigations/"+text(x.Id), nil)
				if len(got.Pins) != 1 {
					t.Errorf("a reader does not get %s", rawOf(ask))
					continue
				}
				live := made[object](w.bench, w.reader, "POST", "/query", x.Pins[0].Ask)
				for _, part := range []string{"rows", "rest", "total"} {
					if rawOf(got.Pins[0].Answer[part]) != rawOf(live[part]) {
						t.Errorf("%s has the %s %s in the pin, and a reader himself gets %s", rawOf(ask), part, rawOf(got.Pins[0].Answer[part]), rawOf(live[part]))
					}
				}
				notes := func(answer object) string { return rawOf(answer["info"].(object)["coverage"].(object)["notes"]) }
				if notes(got.Pins[0].Answer) != notes(live) {
					t.Errorf("%s notes %s, and a reader himself gets %s", rawOf(ask), notes(got.Pins[0].Answer), notes(live))
				}
			}
		})
	}
}

func TestTheListOfInvestigations(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	first, second, third := w.investigation("First"), w.investigation("Second"), w.investigation("Third")
	made[apitypes.Investigation](w.bench, w.operator, "PUT", fmt.Sprintf("/investigations/%d?revision=1", third.Id), apitypes.InvestigationInput{Title: "Third", Note: "It was the ÉCLAIR backup.", Open: false})
	chart := pinOf("query", pinAsk(object{"search": "site:S01"}))
	chart["focus"] = object{"search": "site:S01", "time": object{"last": "2h"}}
	made[apitypes.Investigation](w.bench, w.operator, "POST", pinPath(first), chart)
	for path, want := range map[string]string{"": "First Second Third", "?open=true": "First Second", "?open=false": "Third", "?find=éclair": "Third", "?find=inc-1": "First Second", "?find=100%25": "", "?limit=1": "First", "?limit=1&cursor=2": "Third"} {
		got := made[apitypes.InvestigationList](w.bench, w.reader, "GET", "/investigations"+path, nil)
		names := []string{}
		for _, x := range got.Items {
			names = append(names, x.Title)
			for _, p := range x.Pins {
				if p.Answer != nil || p.Title != "Chart" || p.Note != "" || p.Focus.Search != "" || p.Ask["search"] != nil || p.Ask["selection"] != nil || p.Ask["kind"] != "ranking" || p.Expired == nil {
					t.Errorf("the list has the pin %+v", p)
				}
			}
		}
		if strings.Join(names, " ") != want || (got.Next != "") != (path == "?limit=1") {
			t.Errorf("%q: %v, next %q, want %s", path, names, got.Next, want)
		}
	}
	w.wants(w.reader, "GET", "/investigations?cursor=x", nil, 400, "invalid")
	w.wants(w.reader, "GET", "/investigations?find=a%00b", nil, 400, "invalid")
	made[any](w.bench, w.admin, "GET", "/investigations/"+text(second.Id), nil)
}
