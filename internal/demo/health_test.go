package demo

import (
	"slices"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestTheCoverageOfTheDemo: it follows the rules of flod, also when somebody changes the definitions: a site that sends and has no counting
// router shows that it lacks one, and the places that are no site have no rows.
func TestTheCoverageOfTheDemo(t *testing.T) {
	t.Parallel()
	const center, own, bare = model.FirstNumber, model.FirstNumber + 1, model.FirstNumber + 2
	c := newCrew(&model.Settings{
		Sites:      []model.Site{{ID: model.SiteOutside, Kind: model.FieldSite}, {ID: center, Kind: model.DataCenter}, {ID: own, Kind: model.FieldSite}, {ID: bare, Kind: model.FieldSite}},
		Routers:    []model.Router{{ID: 1, Site: center}, {ID: 2, Site: own}, {ID: 3, Site: bare}},
		Interfaces: []model.Interface{{Router: 1, Role: model.RoleHosts}, {Router: 2, Role: model.RoleHosts}, {Router: 2, Role: model.RoleFirewall}, {Router: 3, Role: model.RoleWAN}},
	}, nil, nil, map[uint32]string{1: "a", 2: "b", 3: "c"})
	at := now.Truncate(time.Minute).UnixMilli()
	flow := model.Flow{Record: model.Record{Received: at + 5000, Router: 1}, SrcFacts: model.Facts{Site: bare}}
	h := (&story{begin: now, zone: time.UTC, rate: 1, plan: network}).health(c, []model.Flow{flow}, nil, at, at+60_000)
	row := func(site uint32, d model.Direction, routers uint16, share float32) model.CoverageMinute {
		return model.CoverageMinute{Time: at / 1000, Site: site, Direction: d, Expected: routers, Reporting: routers, Share: share}
	}
	want := []model.CoverageMinute{row(center, model.In, 1, 1), row(center, model.Out, 1, 1), row(own, model.In, 2, 1), row(own, model.Out, 1, 1), row(bare, model.In, 1, 1), row(bare, model.Out, 0, 0)}
	if got := h[0].Coverage; !slices.Equal(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if sent := h[0].Senders[0].Packets + h[0].Senders[1].Packets; h[0].Collector.Unknown != sent {
		t.Errorf("two senders that wait sent %d packets, and the collector counts %d", sent, h[0].Collector.Unknown)
	}
}
