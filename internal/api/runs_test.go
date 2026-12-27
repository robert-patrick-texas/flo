package api

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// flo itself writes what a run changes. So the audit says who started the run. A provider list is read without an address, too.
func TestTheAuditSaysWhoStartedARun(t *testing.T) {
	b := newBench(t)
	source := func(kind, name string, options map[string]any) int64 {
		t.Helper()
		s, _, err := b.store.Sources.Create(t.Context(), b.actor(b.admin), apitypes.SourceInput{Kind: apitypes.SourceInputKind(kind), Name: name, Options: options, EveryMinutes: 1440, Enabled: true}, false)
		must(t, err)
		return s.Id
	}
	b.wants(b.admin, "POST", fmt.Sprintf("/sources/%d/run", source("infoblox", "Infoblox", nil)), nil, http.StatusUnprocessableEntity, "not_possible")
	b.wants(b.admin, "POST", fmt.Sprintf("/sources/%d/run", source("provider", "Microsoft 365", map[string]any{"list": "microsoft-365"})), nil, http.StatusAccepted, "")
	b.wants(b.admin, "POST", "/routers/discover", apitypes.Discover{Routers: []int64{101, 102}}, http.StatusAccepted, "")
	for name, kind := range map[string]string{"Read Microsoft 365": "read-source", "Ask 2 routers for interfaces": "discover"} {
		if n := b.count(`SELECT count(*) FROM audit a JOIN job j ON j.id = a.object_id::bigint AND j.kind = $1 WHERE a.kind = 'job' AND a.action = 'created' AND a.name = $2 AND a.actor = $3 AND a.after->>'kind' = $1`, kind, name, b.actor(b.admin).Name); n != 1 {
			t.Errorf("%s: %d lines in the audit", name, n)
		}
	}
}
