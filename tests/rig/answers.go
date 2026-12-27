package rig

import (
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/truth"
)

// Viewer is who asks in these tests.
var Viewer = model.Viewer{Key: "account:1", Account: 1, Name: "Example Admin", Role: model.Admin}

// Questions is the query layer over a flow database, some time after the flows of a truth. Its limits stop no test.
func Questions(flows *chpool.Pool, s *model.Settings, want *model.Truth) *query.Querier {
	clock := new(model.TestClock)
	clock.Set(want.To.Add(time.Hour))
	return query.New(query.Options{Pool: flows, Settings: fake.Settings{S: s}, Clock: clock, Limits: func() query.Limits {
		return query.Limits{Timeout: time.Minute, Memory: 16 << 30, ReadRecords: 1e10, AtOnce: 8, PerAccount: 8, Cores: 8, ExportRows: 1e6, ExportSize: 1 << 30}
	}})
}

// Equal holds every total of flo against the truth.
func Equal(t *testing.T, q *query.Querier, s *model.Settings, want *model.Truth) {
	t.Helper()
	got, err := truth.Ask(t.Context(), q, Viewer, s, want)
	if err != nil {
		t.Fatal(err)
	}
	most := uint64(0)
	for _, m := range want.Minutes {
		most = max(most, m.Amount.Flows)
	}
	differences := truth.Differences(want, got, most)
	for _, d := range differences[:min(len(differences), 40)] {
		t.Error(d)
	}
	if len(differences) > 40 {
		t.Errorf("and %d more differences", len(differences)-40)
	}
	t.Logf("%d sites, %d pairs of sites, %d applications, %d interfaces, %d organizations, %d groups, %d lists, %d hosts and %d minutes compared. The total is %+v",
		len(got.Sites), len(got.SitePairs), len(got.Applications), len(got.Interfaces), len(got.Organizations), len(got.Groups), len(got.Providers), len(got.Hosts), len(got.Minutes), got.Total)
}
