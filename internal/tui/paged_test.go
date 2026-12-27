package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/mockapi"
)

// A cursor holds the period and the order of its own question. With another one it would give rows of the old one, or none.
func TestAnotherQuestionBeginsAtTheFirstPage(t *testing.T) {
	for _, screen := range []string{"3", "4"} {
		for name, keys := range map[string][]string{"period": {"t", "home", "down", "down", "down", "enter"}, "direction": {"d"}, "order": {"s"},
			"period of a host, and back": {"o", "t", "home", "enter", "esc"}} {
			r := newRig(t, "", 80, 24)
			r.press(screen, "n").wants(", page 2")
			r.since()
			r.press(keys...).lacks("page 2")
			if got := r.since(); strings.Contains(got, "cursor") {
				t.Errorf("screen %s, another %s, asked\n%s", screen, name, got)
			}
		}
		r := newRig(t, "", 80, 24)
		r.press(screen, "n", "o", "esc").wants(", page 2") // the same question, so the same page
	}
}

func TestATimeOverManyDaysHasItsDay(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.press("t", "home", "down", "down", "down", "down", "enter", "3").wants("Last 7 days")
	talks, _ := got[apitypes.ConversationPage](r.Model, "rows")
	talks.Items[0].Start, talks.Items[0].End = mockapi.Now.AddDate(0, 0, -6), mockapi.Now
	r.wants("Dec 20, 10:00 to Dec 26, 10:00 EST, lasted 6 days")
	r.press("4")
	records, _ := got[apitypes.FlowPage](r.Model, "rows")
	records.Items[0].End = mockapi.Now.AddDate(0, 0, -5)
	records.Items[1].End = mockapi.Now.AddDate(0, 0, -4)
	r.wants("> Dec 21, 10:00 s01-ws-0", "  Dec 22, 10:00 s02-ws-0", " s10-ws-019:49161  203.0.113.10:443 Microsoft …", "Ended Dec 21, 10:00:00, lasted")
	r.press("t", "home", "enter").wants("> 09:59:59 ", "Ended Dec 26, 09:59:59, lasted")
}

// New rows come every few seconds. A row that a person has marked stays, with all that is known of it.
func TestAMarkedRecordStays(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.press("4")
	r.hear(mockapi.Now)
	r.press("down", "down").wants("> 09:59:57 s03", "held. Home: go on")
	r.since()
	if got := r.hear(mockapi.Now.Add(time.Minute)); got != "" {
		t.Errorf("it asked\n%s", got)
	}
	r.press("home").wants("> 09:59:59 s01").lacks("held")
	if got := r.hear(mockapi.Now.Add(2 * time.Minute)); strings.Count(got, "POST /flows") != 1 {
		t.Errorf("at the top again it asked\n%s", got)
	}
}

// The rows of a ranking change their order each minute, and the mark goes with its row.
func TestTheMarkGoesWithItsRow(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.press("2", "down").wants("> Microsoft 365")
	r.hear(mockapi.Now)
	a, _ := got[apitypes.Answer](r.Model, "rows")
	other := *a
	other.Rows = slices.Clone(a.Rows)
	slices.Reverse(other.Rows)
	r.instead = one(other)
	r.hear(mockapi.Now.Add(time.Minute))
	r.press("enter").wants("Microsoft 365\n", "Sites, largest first")
	r.press("esc").wants("> Microsoft 365")
	other.Rows = other.Rows[:2] // it is gone
	r.instead = one(other)
	r.press("r").wants("> ")

	twice := []string{"a", "b", "b", "c"} // two rows that nobody can tell apart don't catch the mark
	list := table{}
	for range twice {
		list.move("down", twice)
	}
	if list.at(twice) != 3 {
		t.Errorf("it stands at %d", list.at(twice))
	}
}

// The records behind a conversation are asked with the view of the conversation, and are of no other one.
func TestTheRecordsOfOneConversation(t *testing.T) {
	r := newRig(t, "", 120, 40)
	r.press("5", "enter", "3")
	page, _ := got[apitypes.ConversationPage](r.Model, "rows")
	x := page.Items[0]
	r.since()
	r.press("enter").wants(">4 Flows", "+ other end 203.0.113.1 + TCP + port 49152 + port 443 there", "as routers saw it")
	got := r.since()
	for _, want := range []string{"POST /flows", `"view":"interface"`, `"field":"router"`, `{"field":"near.host","values":["` + x.Near.Address + `"]}`, `{"field":"far.host","values":["203.0.113.1"]}`,
		fmt.Sprintf(`{"field":"near.port","values":["%d"]}`, x.Near.Port), `{"field":"far.port","values":["443"]}`, `{"field":"protocol","values":["6"]}`} {
		if !strings.Contains(got, want) {
			t.Errorf("without %s it asked\n%s", want, got)
		}
	}
	r.press("esc")
	page, _ = gotPage(r)
	page.Items[0].Near.Port, page.Items[0].Far.Port = 0, 0
	// A size is that of the whole conversation, and no record of it has to be as large.
	r.selection = r.selection.with(choice{apitypes.Term{Field: "bytes", Op: apitypes.TermOpOver, Values: []string{"1000"}}, ">1kB"})
	r.since()
	if got := r.press("enter").since(); !strings.Contains(got, `"field":"router"`) || strings.Contains(got, "port\"") || strings.Contains(got, `"field":"bytes"`) {
		t.Errorf("ICMP has no ports, and it asked\n%s", got)
	}
}

func gotPage(r *rig) (*apitypes.ConversationPage, string) {
	return got[apitypes.ConversationPage](r.Model, "rows")
}

// Records over a long period are read from the store of all of them, so not every 5 seconds.
func TestOldRecordsAreAskedLessOften(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.press("4", "t", "home", "down", "down", "down", "down", "down", "enter").wants("Last 30 days")
	r.hear(mockapi.Now)
	asked := 0
	for i := range 60 {
		asked += strings.Count(r.hear(mockapi.Now.Add(time.Duration(i+1)*5*time.Second)), "POST /flows")
	}
	if asked != 1 {
		t.Errorf("in 5 minutes it asked %d times", asked)
	}
}
