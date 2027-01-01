package api

// Tests of what a pin and an investigation may hold, and of what flo no longer has.

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/auth"
	"github.com/robert-patrick-texas/flo/internal/investigate"
	"github.com/robert-patrick-texas/flo/internal/model"
)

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
	w.sql("INSERT INTO removed_part SELECT 'flow', toYYYYMMDD(today()), toDateTime(today() + 1, 'UTC'), now(), 'limit'") // the disk was too full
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
	w.since(1)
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

// pretended has the routes of some servers that answer a pin with something that the small network does not have.
var pretended sync.Map

func init() {
	add(func(s *Server) handlers {
		h, _ := pretended.Load(s)
		routes, _ := h.(handlers)
		return routes
	})
}

func (w *world) pretend(operation string, answer func(*call) any) {
	pretended.Store(w.s, handlers{operation: func(c *call) (any, error) { return answer(c), nil }})
}

// TestAChartThatStaysTooLarge is refused, and never kept without its numbers.
func TestAChartThatStaysTooLarge(t *testing.T) {
	w := newWorld(t)
	x := w.investigation("Case")
	for name, large := range map[string]func(*call) bool{"for an operator": func(*call) bool { return true }, "for a reader": (*call).reader} {
		w.pretend("getCoverage", func(c *call) any {
			if large(c) {
				return object{"text": strings.Repeat("x", investigate.MostAnswer)}
			}
			return object{"text": "short"}
		})
		if r := w.wants(w.operator, "POST", pinPath(x), pinOf("getCoverage", object{"last": "6h"}), 422, "not_possible"); !strings.Contains(string(r.body), "a pin holds 500 KB") {
			t.Errorf("%s: %s", name, r.body)
		}
	}
	long := pinOf("query", pinAsk(nil))
	long["focus"] = object{"selection": []object{{"field": "host", "values": slices.Repeat([]string{strings.Repeat("1", 200)}, 300)}}, "time": object{"last": "1h"}}
	w.wants(w.operator, "POST", pinPath(x), long, 400, "invalid")
	if got := made[apitypes.Investigation](w.bench, w.operator, "GET", "/investigations/"+text(x.Id), nil); len(got.Pins) != 0 || got.Revision != x.Revision {
		t.Errorf("after charts that are too large: %d pins", len(got.Pins))
	}
}

// TestALongList keeps its first rows: a list of contacts takes no limit, and has the threats first.
func TestALongList(t *testing.T) {
	w := newWorld(t)
	x := w.investigation("Case")
	w.pretend("listContacts", func(*call) any {
		items := make([]object, 1000)
		for i := range items {
			items[i] = object{"n": i, "why": strings.Repeat("x", 1000)}
		}
		return object{"items": items, "ranges": 2}
	})
	x = made[apitypes.Investigation](w.bench, w.operator, "POST", pinPath(x), pinOf("listContacts", object{"time": object{"last": "72h"}}))
	p := x.Pins[0]
	items := p.Answer["items"].([]any)
	if size := len(rawOf(p.Answer)); !p.Cut || size > investigate.MostAnswer || len(items) < 450 || items[0].(map[string]any)["n"] != 0.0 || p.Answer["ranges"] != 2.0 {
		t.Errorf("cut %v, %d bytes, %d rows, %v ranges", p.Cut, size, len(items), p.Answer["ranges"])
	}
}

// TestAnAnswerWithTwoInside: both sides of the firewall come as two answers in one. Each has a period and notes of its own.
func TestAnAnswerWithTwoInside(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	x := w.investigation("Case")
	side := func(note string) object {
		return object{"rows": []any{}, "info": object{"from": w.end.Add(-2 * time.Hour), "to": w.end, "resolution": "records", "coverage": object{"notes": []string{note}}}}
	}
	w.pretend("getBothSides", func(c *call) any {
		if c.reader() {
			return object{"inside": side("of a reader"), "outside": side("of a reader")}
		}
		return object{"inside": side("of an operator"), "outside": side("of an operator")}
	})
	x = made[apitypes.Investigation](w.bench, w.operator, "POST", pinPath(x), pinOf("getBothSides", object{"time": object{"last": "2h"}}))
	w.pretend("getPath", func(*call) any { return object{"out": object{"hops": []any{}}} })
	x = made[apitypes.Investigation](w.bench, w.operator, "POST", pinPath(x), pinOf("getPath", object{"near": "site/1", "far": "site/2", "time": object{"last": "2h"}}))
	if p := x.Pins; p[0].Expired == nil || *p[0].Expired || p[1].Expired != nil || !strings.Contains(rawOf(p[0].Answer), "of an operator") {
		t.Errorf("an operator gets %s", rawOf(p))
	}
	w.sql("INSERT INTO removed_part SELECT 'flow', toYYYYMMDD(today()), toDateTime(today() + 1, 'UTC'), now(), 'limit'") // the disk was too full
	for _, path := range []string{"/investigations/" + text(x.Id), "/investigations"} {
		eventually(t, path+" says that its detail is gone", func() bool {
			body := string(w.send(w.reader, "GET", path, nil).body)
			if strings.Contains(body, "of an operator") {
				t.Fatalf("%s tells a reader: %s", path, body)
			}
			return strings.Contains(body, `"expired_pins":1`)
		})
	}
}

// TestAFullInvestigation takes no more: 100 pins, or 5 MB of them.
func TestAFullInvestigation(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	fill := func(n, size int) apitypes.Investigation {
		x, pins := w.investigation("Case"), []object{}
		for i := range n {
			pins = append(pins, object{"id": fmt.Sprintf("n%d", i+1), "title": "Chart", "page": "/explore", "visual": "bars", "source": "query", "ask": pinAsk(nil), "answer": object{"text": strings.Repeat("x", size)}, "cut": false, "at": w.end, "by": "Example operator"})
		}
		_, err := w.db.Exec(t.Context(), "UPDATE investigation SET content = $2 WHERE id = $1", x.Id, object{"open": true, "note": "", "pins": pins})
		must(t, err)
		return x
	}
	for _, x := range []struct{ n, size int }{{100, 10}, {10, 499_900}} {
		r := w.wants(w.operator, "POST", pinPath(fill(x.n, x.size)), pinOf("query", pinAsk(nil)), 422, "not_possible")
		if !strings.Contains(string(r.body), "100 pins") && !strings.Contains(string(r.body), "5 MB") {
			t.Errorf("%d pins of %d bytes: %s", x.n, x.size, r.body)
		}
	}
	made[apitypes.Investigation](w.bench, w.operator, "POST", pinPath(fill(9, 499_900)), pinOf("query", pinAsk(nil)))
}

// TestWhatTheListRemembers: which pins a read-only account gets is worked out once for each state of the settings, and the memory
// of it has an end.
func TestWhatTheListRemembers(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	x := made[apitypes.Investigation](w.bench, w.operator, "POST", pinPath(w.investigation("Case")), pinOf("query", pinAsk(object{"group_by": []string{"far.host"}, "limit": 50})))
	pins := func() int {
		return len(made[apitypes.InvestigationList](w.bench, w.reader, "GET", "/investigations", nil).Items[0].Pins)
	}
	if n := pins(); n != 1 {
		t.Errorf("a reader gets %d pins", n)
	}
	w.watch() // now the pin names a watched range
	if n := pins(); n != 0 {
		t.Errorf("a reader still gets %d pins", n)
	}

	c := &call{s: w.s, r: httptest.NewRequestWithContext(t.Context(), "GET", "/", nil), who: &auth.Identity{Viewer: model.Viewer{Role: model.ReadOnly}}}
	seen := &shownPins{of: w.store.Current(), ids: map[[2]int64][]string{{x.Id, x.Revision}: {"n1"}}}
	one := func() int {
		again := x
		again.Pins = slices.Clone(x.Pins)
		must(t, w.s.onlyShown(c, &again, seen))
		return len(again.Pins)
	}
	if one() != 1 {
		t.Error("it reads what it knows again")
	}
	for i := range maxShown {
		seen.ids[[2]int64{int64(i) + 1000, 1}] = nil
	}
	if n := one(); n != 0 || len(seen.ids) != 1 {
		t.Errorf("a full memory gives %d pins and holds %d investigations", n, len(seen.ids))
	}
}
