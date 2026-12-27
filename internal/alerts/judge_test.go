package alerts

import (
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func pt(minutes float64, value, covered any) point {
	number := func(v any) *float64 {
		if n, ok := v.(int); ok {
			return new(float64(n))
		}
		if f, ok := v.(float64); ok {
			return &f
		}
		return nil
	}
	return point{minutes: minutes, value: number(value), covered: number(covered)}
}

// TestAGapIsNoAnswer: what is missing could change the verdict, or it could not.
func TestAGapIsNoAnswer(t *testing.T) {
	for _, x := range []struct {
		name        string
		p           point
		over, under verdict
	}{
		{"above", pt(1, 120, 1), yes, no},
		{"below", pt(1, 80, 1), no, yes},
		{"at the limit", pt(1, 100, 1), no, no},
		{"no data", pt(1, nil, nil), unknown, unknown},
		{"a real zero", pt(1, 0, 1), no, yes},
		{"above, although a part is missing", pt(1, 120, 0.5), yes, no},
		{"below, and the missing part could change it", pt(1, 80, 0.75), unknown, unknown},
		{"far below, whatever is missing", pt(1, 10, 0.75), no, yes},
		{"below, and nobody knows what is missing", pt(1, 80, nil), unknown, unknown},
		{"nothing was measured", pt(1, 80, 0), unknown, unknown},
	} {
		if got := over(x.p, 100); got != x.over {
			t.Errorf("%s: over is %d, want %d", x.name, got, x.over)
		}
		if got := under(x.p, 100); got != x.under {
			t.Errorf("%s: under is %d, want %d", x.name, got, x.under)
		}
	}
}

func TestSteady(t *testing.T) {
	high, low, gap := pt(1, 120, 1), pt(1, 80, 1), pt(1, nil, nil)
	many := func(n int, p point) (out []point) {
		for range n {
			out = append(out, p)
		}
		return out
	}
	join := func(parts ...[]point) (out []point) {
		for _, p := range parts {
			out = append(out, p...)
		}
		return out
	}
	for _, x := range []struct {
		name    string
		points  []point
		want    verdict
		missing bool
	}{
		{"no points", nil, unknown, true},
		{"all above", many(5, high), yes, false},
		{"one below", join(many(2, high), many(1, low), many(2, high)), unknown, false},
		{"all below", many(5, low), no, false},
		{"the last 10 minutes below, and an hour before it above", join(many(50, high), many(10, low)), no, false},
		{"the last 9 minutes below", join(many(50, high), many(9, low)), unknown, false},
		{"a gap in the calm", join(many(50, low), many(1, gap), many(5, low)), unknown, true},
		{"a gap before the calm", join(many(1, gap), many(12, low)), no, false},
		{"two steps of 5 minutes", []point{pt(5, 80, 1), pt(5, 80, 1), pt(5, 120, 1)}, unknown, false},
	} {
		got, missing := steady(x.points, func(p point) verdict { return over(p, 100) })
		if got != x.want || missing != x.missing {
			t.Errorf("%s: %d %v, want %d %v", x.name, got, missing, x.want, x.missing)
		}
	}
}

// TestPointsAtTheEnds: the first and the last step can be cut, and an amount in them is still that of one minute.
func TestPointsAtTheEnds(t *testing.T) {
	a := &model.Answer{Measure: apitypes.MeasureFlows, Points: 3, Start: noon, Covered: []*float64{new(1.0), new(1.0), new(1.0)}}
	a.Info = model.Info{From: noon.Add(3 * time.Minute), To: noon.Add(11 * time.Minute), Step: 300}
	row := &model.Row{PointsIn: []*float64{new(20.0), new(50.0), new(10.0)}, PointsOut: []*float64{new(0.0), nil, new(0.0)}}
	got := pointsOf(a, row, apitypes.FocusDirectionIn)
	if len(got) != 3 || got[0].minutes != 2 || got[1].minutes != 5 || got[2].minutes != 1 {
		t.Fatalf("%+v", got)
	}
	for i, p := range got {
		if *p.value != 10 {
			t.Errorf("point %d has %v flows a minute", i, *p.value)
		}
	}
	if both := pointsOf(a, row, ""); both[1].value != nil || *both[0].value != 10 {
		t.Error("a point of both directions is known although one of them is not")
	}
}
