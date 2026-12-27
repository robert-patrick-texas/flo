package api

import (
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// TestAPageInFrontIsNoUse: a page asks its questions again by itself, and the session ends all the same. Something new, or a step to
// another page, begins the time again.
func TestAPageInFrontIsNoUse(t *testing.T) {
	b := newBench(t)
	older := func() {
		_, err := b.db.Exec(t.Context(), "UPDATE session SET seen_at = seen_at - interval '20 minutes'")
		must(t, err)
	}
	page := func(who person) {
		b.wants(who, "GET", "/status", nil, 200, "")
		b.wants(who, "POST", "/search/parse", apitypes.SearchText{Text: "port:443"}, 200, "")
		b.wants(who, "GET", "/sites", nil, 200, "")
	}
	alone := b.signIn("example-read-only")
	page(alone)
	older()
	page(alone)
	older()
	b.wants(alone, "GET", "/session", nil, 401, "not_signed_in")
	for name, act := range map[string]func(person){
		"a new question": func(who person) {
			b.wants(who, "POST", "/search/parse", apitypes.SearchText{Text: "port:445"}, 200, "")
		},
		"another page": func(who person) { b.wants(who, "POST", "/page-views", apitypes.PageView{Page: "/explore"}, 204, "") },
	} {
		who := b.signIn("example-read-only")
		b.wants(who, "POST", "/page-views", apitypes.PageView{Page: "/explore"}, 204, "")
		page(who)
		older()
		page(who)
		act(who)
		older()
		if r := b.send(who, "GET", "/session", nil); r.status != 200 {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
	}
}
