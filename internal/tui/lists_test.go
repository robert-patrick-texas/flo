package tui

import (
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
