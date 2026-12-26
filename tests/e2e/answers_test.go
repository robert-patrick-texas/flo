//go:build e2e

package e2e

import (
	"fmt"
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/truth"
)

func (p *played) ask(t *testing.T, in model.Query) *model.Answer {
	t.Helper()
	in.Time = model.TimeRange{From: p.truth.From, To: p.truth.To}
	a, err := p.query.Query(t.Context(), viewer, in)
	if err != nil {
		t.Fatalf("%+v: %v", in, err)
	}
	return a
}

// equal holds every total of flo against the truth.
func (p *played) equal(t *testing.T) {
	t.Helper()
	got, err := truth.Ask(t.Context(), p.query, viewer, p.settings, p.truth)
	if err != nil {
		t.Fatal(err)
	}
	most := uint64(0)
	for _, m := range p.truth.Minutes {
		most = max(most, m.Amount.Flows)
	}
	differences := truth.Differences(p.truth, got, most)
	for _, d := range differences[:min(len(differences), 40)] {
		t.Error(d)
	}
	if len(differences) > 40 {
		t.Errorf("and %d more differences", len(differences)-40)
	}
	t.Logf("%d sites, %d pairs of sites, %d applications, %d interfaces, %d organizations, %d groups, %d lists, %d hosts and %d minutes compared. The total is %+v",
		len(got.Sites), len(got.SitePairs), len(got.Applications), len(got.Interfaces), len(got.Organizations), len(got.Groups), len(got.Providers), len(got.Hosts), len(got.Minutes), got.Total)
}

// lacks holds the total alone against what must be left of it: nobody knows what else each thing on a page lacks.
func (p *played) lacks(t *testing.T) {
	t.Helper()
	want := truth.MustShow(p.truth)
	got := model.Amount{}
	for measure, into := range map[apitypes.Measure]*uint64{"bytes": &got.Bytes, "packets": &got.Packets, "flows": &got.Flows} {
		a := p.ask(t, model.Query{Kind: "total", View: "counted", Measure: measure})
		*into = uint64(*a.Total.In + *a.Total.Out)
	}
	if got != want {
		t.Errorf("the total is %+v, want %+v: the truth is %+v", got, want, p.truth.Total)
	}
}

// complete asks each site for what it sent, and holds what the answer says of itself against what the scenario planted: the
// share where something is missing, and "complete" where nothing is.
func (p *played) complete(t *testing.T) {
	t.Helper()
	for _, s := range p.settings.Sites {
		var planted []model.Expect
		for _, e := range p.truth.Expect {
			if e.Site == s.Code && e.Share != nil {
				planted = append(planted, e)
			}
		}
		a := p.ask(t, model.Query{Kind: "total", View: "counted", Selection: []model.Term{{Field: "src.site", Values: []string{strconv.FormatUint(uint64(s.ID), 10)}}}})
		c := a.Info.Coverage
		if len(planted) == 0 {
			if _, sends := p.truth.Sites[s.Code]; sends && (c.Status != "complete" || c.Share == nil || *c.Share != 1) {
				t.Errorf("%s: nothing is missing, and the answer says %s", s.Code, said(&c))
			}
			continue
		}
		want := p.share(planted)
		if c.Status == "complete" || (want > 0 && (c.Share == nil || math.Abs(*c.Share-want) > 0.05)) || (want == 0 && c.Share != nil && *c.Share > 0) {
			t.Errorf("%s: a share of %.3f reached flo, and the answer says %s", s.Code, want, said(&c))
		}
	}
}

func said(c *model.Coverage) string {
	share := "not known"
	if c.Share != nil {
		share = strconv.FormatFloat(*c.Share, 'f', 3, 64)
	}
	return fmt.Sprintf("%s, share %s, lost %.4f, silent %d, %q", c.Status, share, c.Lost, len(c.Silent), c.Notes)
}

// share is the mean over the whole scenario of what the faults of one site leave.
func (p *played) share(planted []model.Expect) float64 {
	all, sum := p.truth.To.Unix()-p.truth.From.Unix(), 0.0
	for at := p.truth.From; at.Before(p.truth.To); at = at.Add(time.Minute) {
		share := 1.0
		for _, e := range planted {
			if !at.Before(e.From) && at.Before(e.To) {
				share = min(share, *e.Share)
			}
		}
		sum += share * 60
	}
	return sum / float64(all)
}
