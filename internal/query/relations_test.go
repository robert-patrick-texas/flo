package query

import (
	"fmt"
	"maps"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func matrix(field string, limit int64, when model.TimeRange) model.Query {
	return model.Query{View: "counted", Kind: "cross", GroupBy: []string{"src." + field, "dst." + field}, Limit: limit, Time: when}
}

// cellsOf gives each cell of a matrix as "from>to".
func cellsOf(a *model.Answer) map[string]uint64 {
	out := map[string]uint64{}
	for _, r := range a.Rows {
		out[r.Key[0].Id+">"+r.Key[1].Id] = number(r.In) + number(r.Out)
	}
	return out
}

// TestWhoSendsToWhom: each cell of the page Relationships is what one end sent to the other, whichever of them is near. The answer
// names the site of a silent router, because the page may not show 0 in its row.
func TestWhoSendsToWhom(t *testing.T) {
	p, s := database(t), settings()
	list := talks(s, 900, 7*time.Hour, 14)
	store(t, p, counted(list))
	healthy(t, p, now.Add(-7*time.Hour).Truncate(time.Hour), now, func(site uint32, _ model.Direction, at time.Time) float64 {
		if site == s02 && at.Hour() == 12 {
			return 0
		}
		return 1
	})
	q, when := querier(p, s), stretches[0]
	for field, of := range map[string]func(host) string{"site": func(h host) string { return itoa(h.Site) }, "organization": organizationOf, "group": groupOf} {
		want, total := map[string]uint64{}, uint64(0)
		for _, x := range list {
			if n := x.within(when.from.UnixMilli(), when.to.UnixMilli()).Bytes; n > 0 {
				want[of(x.src)+">"+of(x.dst)] += n
				total += n
			}
		}
		a := ask(t, q, matrix(field, 100, model.TimeRange{From: when.from, To: when.to}))
		if got := cellsOf(a); !maps.Equal(got, want) || number(a.Total.In)+number(a.Total.Out) != total || total == 0 {
			t.Errorf("by %s: %v\nwant %v", field, got, want)
		}
		if c := a.Info.Coverage; c.Status != apitypes.CoverageStatusIncomplete || len(c.Silent) != 1 || c.Silent[0].Site.Id != itoa(s02) || a.Info.SecondsIn != 6*3600 || a.Info.SecondsOut != 6*3600 {
			t.Errorf("by %s: %+v", field, a.Info)
		}
	}
}

// TestAHundredSites is the size of the page: 110 sites that all talk to each other. 100 have a row, and the others are one.
func TestAHundredSites(t *testing.T) {
	p, s := database(t), settings()
	const sites, first = 110, 1000
	var flows []model.Flow
	want, total := map[string]uint64{}, uint64(0)
	for i := range uint32(sites) {
		s.Sites = append(s.Sites, model.Site{ID: first + i, Code: fmt.Sprintf("S%d", first+i), Region: west, Kind: model.FieldSite})
		for k := range uint32(sites) {
			bytes := uint64(1000 * (sites - i) * (sites - k))
			x := talk{src: host{addr: ip("198.18.1.10"), Facts: model.Facts{Range: rangeS01, Site: first + i, Scope: model.ScopePrivate, Class: model.ClassInternal}}, dst: host{addr: ip("198.18.2.10"), Facts: model.Facts{Range: rangeS02, Site: first + k, Scope: model.ScopePrivate, Class: model.ClassInternal}},
				sport: 40000, dport: 443, proto: 6, app: web, bytes: bytes, packets: 1, from: at(14, 10).UnixMilli(), to: at(14, 11).UnixMilli(), started: model.BySource}
			flows = append(flows, talkFlow(x))
			from, to := itoa(first+i), itoa(first+k)
			if i >= 100 {
				from = ""
			}
			if k >= 100 {
				to = ""
			}
			want[from+">"+to] += bytes
			total += bytes
		}
	}
	store(t, p, flows)
	healthy(t, p, at(13, 0), now, nil)
	q := querier(p, s)
	begin := time.Now()
	a := ask(t, q, matrix("site", 100, model.TimeRange{From: at(14, 0), To: at(15, 0)}))
	t.Logf("%d cells in %v", len(a.Rows), time.Since(begin))
	if got := cellsOf(a); len(got) != 101*101 || !maps.Equal(got, want) || number(a.Total.In)+number(a.Total.Out) != total {
		t.Errorf("%d cells of %d, and %d + %d of %d bytes", len(got), len(want), number(a.Total.In), number(a.Total.Out), total)
	}
}
