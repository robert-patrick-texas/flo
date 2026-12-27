package api

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/investigate"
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
	token := person{token: made[apitypes.NewToken](w.bench, w.admin, "POST", "/tokens", apitypes.TokenInput{Kind: "service", Name: "Script", Role: "operator", Days: 1}).Secret}
	w.wants(token, "POST", "/investigations", apitypes.InvestigationInput{Title: "Of nobody", Open: true}, 422, "not_possible")
	made[apitypes.Investigation](w.bench, token, "POST", path, pinOf("query", pinAsk(nil))) // a token may pin: the investigation is of a person
}

// TestAPinAboutAWatchedRange: an operator pins charts that name a range which only the watch list knows. A read-only account
// sees none of them, no number that counts them, and no word about it. An admin sees all (D-26, P-17).
func TestAPinAboutAWatchedRange(t *testing.T) {
	w := newWorld(t)
	_, _, err := w.store.Watched.Create(t.Context(), w.actor(w.operator), apitypes.WatchRangeInput{Prefix: "203.0.113.9/32", Class: "threat", Owner: "Example", Reason: "Ticket 4711", Confirm: true, Enabled: true}, false)
	must(t, err)
	w.carry(append([]flow{{"198.18.1.10", "203.0.113.9", "S01 hosts", 443, 5}}, usual...)...)
	x := w.investigation("Case")
	number := ""
	for _, r := range w.store.Current().Ranges {
		if r.Prefix.String() == "203.0.113.9/32" {
			number = strconv.Itoa(int(r.Number))
		}
	}
	for _, ask := range []object{
		pinAsk(object{"search": "far.class:threat"}),
		pinAsk(object{"search": "203.0.113.9"}),
		pinAsk(object{"selection": []object{{"field": "far.range", "values": []string{number}}}}),
		pinAsk(object{"group_by": []string{"far.range"}, "limit": 50}),
		pinAsk(object{"group_by": []string{"far.class"}}),
		pinAsk(object{"group_by": []string{"far.host"}, "limit": 50}),
		pinAsk(object{"group_by": []string{"far.range"}, "limit": 1}), // the largest is another one, and the rest counts it
	} {
		r := w.send(w.operator, "POST", pinPath(x), pinOf("query", ask))
		if r.status != 201 {
			t.Fatalf("%v: %d %s", ask, r.status, r.body)
		}
		x = into[apitypes.Investigation](t, r)
	}
	// S02 never met the range. Only a note of the question layer says that there is a new one.
	harmless := pinOf("query", pinAsk(object{"group_by": []string{"far.range"}, "selection": []object{{"field": "near.site", "values": []string{text(w.site["S02"])}}}}))
	harmless["title"], harmless["focus"] = "By range", object{"search": "far.class:threat", "time": object{"last": "1h"}}
	x = made[apitypes.Investigation](w.bench, w.operator, "POST", pinPath(x), harmless)
	for name, who := range map[string]person{"an operator": w.operator, "an admin": w.admin} {
		got := made[apitypes.Investigation](w.bench, who, "GET", "/investigations/"+text(x.Id), nil)
		if len(got.Pins) != 8 || got.Pins[7].Focus.Search != "far.class:threat" || !strings.Contains(rawOf(got.Pins[7].Answer), "newer than") {
			t.Errorf("%s sees %d pins, the last one is %s", name, len(got.Pins), rawOf(got.Pins[len(got.Pins)-1]))
		}
	}
	for _, path := range []string{"/investigations/" + text(x.Id), "/investigations", "/investigations?find=case"} {
		r := w.send(w.reader, "GET", path, nil)
		body := string(r.body)
		for _, word := range []string{"203.0.113.9", "threat", "4711", "hidden", "newer than"} {
			if strings.Contains(body, word) {
				t.Errorf("%s tells a reader %q: %s", path, word, body)
			}
		}
		if strings.Count(body, `"title":"Chart"`) != 0 || strings.Count(body, `"title":"By range"`) != 1 || !strings.Contains(body, `"expired_pins":0`) {
			t.Errorf("%s: a reader gets %s", path, body)
		}
	}
	// The wall is a read-only viewer with one dashboard.
	if r := w.send(w.nobody, "GET", "/investigations/"+text(x.Id), nil); r.status != 401 {
		t.Errorf("nobody gets %d", r.status)
	}
}

func TestTheListOfInvestigations(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	first, second, third := w.investigation("First"), w.investigation("Second"), w.investigation("Third")
	made[apitypes.Investigation](w.bench, w.operator, "PUT", fmt.Sprintf("/investigations/%d?revision=1", third.Id), apitypes.InvestigationInput{Title: "Third", Note: "It was the ÉCLAIR backup.", Open: false})
	first = made[apitypes.Investigation](w.bench, w.operator, "POST", pinPath(first), pinOf("query", pinAsk(nil)))
	for path, want := range map[string]string{"": "First Second Third", "?open=true": "First Second", "?open=false": "Third", "?find=éclair": "Third", "?find=inc-1": "First Second", "?find=100%25": "", "?limit=1": "First", "?limit=1&cursor=2": "Third"} {
		got := made[apitypes.InvestigationList](w.bench, w.reader, "GET", "/investigations"+path, nil)
		names := []string{}
		for _, x := range got.Items {
			names = append(names, x.Title)
			for _, p := range x.Pins {
				if p.Answer != nil || p.Title != "Chart" {
					t.Errorf("the list has the pin %+v", p)
				}
			}
		}
		if strings.Join(names, " ") != want || (got.Next != "") != (path == "?limit=1") {
			t.Errorf("%q: %v, next %q, want %s", path, names, got.Next, want)
		}
	}
	w.wants(w.reader, "GET", "/investigations?cursor=x", nil, 400, "invalid")
	made[any](w.bench, w.admin, "GET", "/investigations/"+text(second.Id), nil)
}

// TestDetailThatIsGone: the records of a pin are removed. The kept answer stays, and the pin says that its detail is gone. While
// the flow database is away, nobody knows.
func TestDetailThatIsGone(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	x := w.investigation("Case")
	x = made[apitypes.Investigation](w.bench, w.operator, "POST", pinPath(x), pinOf("query", pinAsk(object{"group_by": []string{"far.host"}})))
	x = made[apitypes.Investigation](w.bench, w.operator, "POST", pinPath(x), pinOf("getCoverage", object{"last": "2h"}))
	path := "/investigations/" + text(x.Id)
	if *x.ExpiredPins != 0 {
		t.Errorf("%d pins have expired at once", *x.ExpiredPins)
	}
	w.sql("INSERT INTO removed_day (day) SELECT today() + 1") // the disk was too full
	eventually(t, "the pin says that its detail is gone", func() bool {
		got := made[apitypes.Investigation](w.bench, w.reader, "GET", path, nil)
		return *got.ExpiredPins == 1 && *got.Pins[0].Expired && !*got.Pins[1].Expired && len(got.Pins[0].Answer["rows"].([]any)) > 0
	})
	w.later(401 * 24 * time.Hour)
	if got := made[apitypes.InvestigationList](w.bench, w.signIn("example-read-only"), "GET", "/investigations", nil); *got.Items[0].ExpiredPins != 2 {
		t.Errorf("after 401 days %d pins have expired", *got.Items[0].ExpiredPins)
	}
}

// TestALargeChart is asked again for fewer rows, and its rest stays true.
func TestALargeChart(t *testing.T) {
	w := newWorld(t)
	flows := []flow{}
	for i := range 500 {
		site := i%2 + 1
		flows = append(flows, flow{fmt.Sprintf("198.18.%d.%d", site, i/2+1), "203.0.113.5", fmt.Sprintf("S0%d hosts", site), 443, 1000})
	}
	w.carry(flows...)
	x := w.investigation("Case")
	ask := pinAsk(object{"kind": "series", "group_by": []string{"near.host", "far.host", "app"}, "limit": 500, "time": object{"last": "10h"}, "step": 60})
	x = made[apitypes.Investigation](w.bench, w.operator, "POST", pinPath(x), pinOf("query", ask))
	p := x.Pins[0]
	var a apitypes.Answer
	must(t, json.Unmarshal([]byte(rawOf(p.Answer)), &a))
	sum := *a.Rest.Row.Out
	for _, r := range a.Rows {
		sum += *r.Out
	}
	if size := len(rawOf(p.Answer)); !p.Cut || size > investigate.MostAnswer || len(a.Rows) < 10 || int64(len(a.Rows))+a.Rest.Count != 500 || sum != 500_000 || *a.Total.Out != sum {
		t.Errorf("cut %v, %d bytes, %d rows, %d in the rest, %g of %g", p.Cut, size, len(a.Rows), a.Rest.Count, sum, *a.Total.Out)
	}
}
