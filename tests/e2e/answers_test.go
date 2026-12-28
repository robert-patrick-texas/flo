//go:build e2e

package e2e

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/truth"
	"github.com/robert-patrick-texas/flo/tests/rig"
)

func (p *played) ask(t *testing.T, in model.Query) *model.Answer {
	t.Helper()
	if in.Time.To.IsZero() {
		in.Time = model.TimeRange{From: p.truth.From, To: p.truth.To}
	}
	a, err := p.query.Query(t.Context(), viewer, in)
	if err != nil {
		t.Fatalf("%+v: %v", in, err)
	}
	return a
}

// equal holds every total of flo against the truth.
func (p *played) equal(t *testing.T) {
	t.Helper()
	rig.Equal(t, p.query, p.settings, p.truth)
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

// minutes holds the bytes of each minute that no fault touches against the truth: what is missing in a gap must not move those of the others.
// So many seconds of traffic can stand in the minute beside the right one.
func (p *played) minutes(t *testing.T, seconds uint64) {
	t.Helper()
	touched := func(at time.Time) bool {
		return slices.ContainsFunc(p.truth.Expect, func(e model.Expect) bool {
			return e.Share != nil && at.Before(e.To) && at.Add(time.Minute).After(e.From.Add(-unsaid-time.Minute))
		})
	}
	a := p.ask(t, model.Query{Kind: "series", View: "counted", Measure: "bytes", Step: 60})
	slack, compared := seconds*p.truth.Total.Bytes/uint64(p.truth.To.Sub(p.truth.From).Seconds()), 0
	for i, m := range p.truth.Minutes {
		if touched(m.Time) || i >= len(a.Total.PointsIn) {
			continue
		}
		compared++
		got := uint64(*a.Total.PointsIn[i] + *a.Total.PointsOut[i])
		if off := max(got, m.Amount.Bytes) - min(got, m.Amount.Bytes); !a.PointAt(i).Equal(m.Time) || off > slack {
			t.Errorf("minute %s has %d bytes, and %d are right: more than %d are in the wrong minute", m.Time.Format("15:04"), got, m.Amount.Bytes, slack)
		}
	}
	t.Logf("%d minutes without a fault compared", compared)
}

// complete asks each site for what it sent, and holds what the answer says of itself against what the scenario planted: the
// share where something is missing, and "complete" where nothing is. After the scenario nothing more comes. So flo cannot know whether
// the last reports came, and says "complete" only of the time before.
func (p *played) complete(t *testing.T) {
	t.Helper()
	for _, s := range p.settings.Sites {
		var planted []model.Expect
		for _, e := range p.truth.Expect {
			if e.Site == s.Code && e.Share != nil {
				planted = append(planted, e)
			}
		}
		q := model.Query{Kind: "total", View: "counted", Selection: []model.Term{{Field: "src.site", Values: []string{strconv.FormatUint(uint64(s.ID), 10)}}}}
		if len(planted) == 0 {
			q.Time = model.TimeRange{From: p.truth.From, To: p.truth.To.Add(-p.late)}
		}
		c := p.ask(t, q).Info.Coverage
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

// unsaid is how long before a gap the last reports of a router are missing too: its two timeouts, as contract/query.md says. No scenario
// has a gap of a router with longer ones.
const unsaid = 75 * time.Second

// share is the mean over the whole scenario of what the faults of one site leave. At each moment every fault gives that of all of them.
// The time before a gap counts as half, for the part that the gap took.
func (p *played) share(planted []model.Expect) float64 {
	all, sum := p.truth.To.Unix()-p.truth.From.Unix(), 0.0
	for at := p.truth.From; at.Before(p.truth.To); at = at.Add(time.Second) {
		share := 1.0
		for _, e := range planted {
			switch {
			case !at.Before(e.From) && at.Before(e.To):
				share = min(share, *e.Share)
			case at.Before(e.From) && !at.Before(e.From.Add(-unsaid)):
				share = min(share, (1+*e.Share)/2)
			}
		}
		sum += share
	}
	return sum / float64(all)
}
