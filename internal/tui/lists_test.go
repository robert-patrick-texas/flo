package tui

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// The router that counts the traffic into a site stands in a data center, so most of it has no circuit there. flo top refuses
// such a list too.
func TestAListByCircuitNeedsARouter(t *testing.T) {
	r := newRig(t, "", 120, 40)
	r.press("2")
	r.since()
	for _, title := range []string{"Circuits", "Interfaces"} { // the last two
		r.press("left")
		if text := r.text(); !strings.Contains(text, title+", largest first") || !strings.Contains(text, "Name a router first") || strings.Contains(r.since(), "/query") {
			t.Errorf("%s of all routers:\n%s", title, text)
		}
	}
	r.press("left")
	if text := r.text(); !strings.Contains(text, "Routers, largest first") || !strings.Contains(text, "Traffic into a site is counted where it enters") {
		t.Errorf("a list by router says nothing of who counts:\n%s", text)
	}
	r = newRig(t, "", 80, 24)
	r.selection = r.selection.with(dimensions[dimensionOf("router")].chosen(apitypes.Key{Id: "301", Name: "s14-wan-r01"}))
	r.press("2")
	r.since()
	if r.press("left"); !strings.Contains(r.since(), `"circuit"`) || strings.Contains(r.text(), "Name a router first") {
		t.Errorf("circuits of a router:\n%s", r.text())
	}
}

// No alert is good news only while flo can judge each rule, and that must be known.
func TestNoAlertWhileNobodyCanJudge(t *testing.T) {
	r := newRig(t, "state=empty", 80, 24)
	answer := `{"items":[{"id":1,"name":"All traffic","enabled":true,"problem":"Flows are missing."}],"total":1}`
	r.instead = func(w http.ResponseWriter, path string) bool {
		if !strings.HasPrefix(path, "/alert-rules") {
			return false
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, answer)
		return true
	}
	r.press("6").wants("Open alerts", "No open alert to show here", "flo cannot judge 1 of 1 rule now")
	r.press("a").wants("No alert to show here").lacks("cannot judge")
	answer = `{"items":[],"total":0}`
	r.press("a").wants("No open alert to show here").lacks("cannot judge")
	answer = "no answer"
	r.press("a", "a").wants("No open alert to show here", "Whether flo can judge its rules is not known")
}
