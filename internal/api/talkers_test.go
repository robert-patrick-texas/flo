package api

import (
	"net/http"
	"slices"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// TestTheTopTalkers asks over HTTP, with each role: everybody who is signed in sees the same lists. The contract holds each answer.
func TestTheTopTalkers(t *testing.T) {
	w := newWorld(t)
	w.old()
	w.carry(usual...)
	ask := apitypes.TopTalkersQuery{By: "host", Search: "site:S01", Time: apitypes.TimeRange{Last: "2h"}}
	w.wants(w.nobody, "POST", "/top-talkers", ask, http.StatusUnauthorized, "not_signed_in")
	for _, who := range []person{w.reader, w.operator, w.admin} {
		got := made[apitypes.TopTalkers](w.bench, who, "POST", "/top-talkers", ask)
		if len(got.Volume.Rows) == 0 || got.Volume.Rows[0].Key.Id != "198.18.1.10" || len(got.Connections.Rows) == 0 || got.Connections.Rows[0].Value < 1 || got.BothEnds || got.Info.To.IsZero() || got.Before.To.IsZero() {
			t.Errorf("%+v", got)
		}
	}
	for _, body := range []any{object{"by": "port", "time": object{"last": "2h"}}, object{"by": "host", "limit": 51, "time": object{"last": "2h"}}, object{"time": object{"last": "2h"}}} {
		if r := w.send(w.reader, "POST", "/top-talkers", body); r.status != http.StatusBadRequest {
			t.Errorf("%v: %d %s", body, r.status, r.body)
		}
	}
	if n := w.count("SELECT count(*) FROM search_log WHERE text = 'site:S01'"); n != 3 {
		t.Errorf("%d searches are in the log, want one for each person", n)
	}
}

// TestTopTalkersOfAWatchedRange: a host of a watched range in a list is a look at that range. A reader gets the row, and no word about it.
func TestTopTalkersOfAWatchedRange(t *testing.T) {
	w := newWorld(t)
	w.watch()
	const inside = "198.18.1.10"
	made[apitypes.WatchRange](w.bench, w.operator, "POST", "/watch-ranges", apitypes.WatchRangeInput{Prefix: inside + "/32", Class: "watched", Owner: "Example", Reason: "Ticket 1234", Confirm: true, Enabled: true})
	w.old()
	ask := apitypes.TopTalkersQuery{By: "host", Time: apitypes.TimeRange{Last: "24h"}}
	w.audited(sighting{"top talkers", "POST", "/top-talkers", ask, []string{inside + "/32"}})
	ask.By = "site"
	w.audited(sighting{"top talkers by site", "POST", "/top-talkers", ask, nil})
	if views := w.views(); !slices.Contains(views, inside+"/32") {
		t.Errorf("the audit has %q", views)
	}
}
