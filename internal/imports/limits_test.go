package imports

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// A plan shows the first rows and questions, and counts all of them. A source keeps so many conflicts, and no more.
func TestAPlanHasALimit(t *testing.T) {
	b := newBench(t)
	var file strings.Builder
	file.WriteString("prefix,scope\n")
	for i := range maxPlanRows + 1 {
		fmt.Fprintf(&file, "10.%d.%d.0/24,private\n", i/250, i%250)
	}
	i := b.planOf(b.admin, "ranges", file.String(), false)
	if i.Plan.Added != maxPlanRows+1 || len(i.Plan.Rows) != maxPlanRows {
		t.Errorf("the plan adds %d and shows %d rows", i.Plan.Added, len(i.Plan.Rows))
	}
	c := &change{plan: newPlan(), from: origin{name: "vakr"}}
	for n := range maxConflicts + 1 {
		c.conflicts = append(c.conflicts, clash{"site", fmt.Sprint("S", n), "name", "flo", "One", "Two"})
		c.ask(c.conflicts[n])
	}
	if n := len(c.plan.Questions); n != maxPlanRows {
		t.Errorf("the plan has %d questions", n)
	}
	must(t, second(b.store.Change(b.ctx, b.admin, false, func(ctx context.Context, tx *settings.Tx) error {
		c.tx = tx
		return c.keepConflicts(ctx)
	})))
	if n := b.count("SELECT count(*) FROM conflict"); n != maxConflicts {
		t.Errorf("flo keeps %d conflicts", n)
	}
}

// flo looks up each new range by itself, so with too many of them it asks nothing and says so.
func TestTooManyNewRangesAreNotMeasured(t *testing.T) {
	asked := false
	i := &Imports{o: Options{Flows: func(context.Context) (*chpool.Pool, error) { asked = true; return nil, errors.New("away") }}}
	for _, n := range []int{mostNew, mostNew + 1} {
		asked = false
		var e apitypes.Effect
		i.measure(t.Context(), &settings.Preview{Before: new(model.Settings), After: new(model.Settings), Fresh: slices.Repeat([]settings.Fresh{{Prefix: v4(1)}}, n)}, &e)
		if asked != (n == mostNew) || strings.Contains(strings.Join(e.Warnings, " "), "too many new ranges") == asked {
			t.Errorf("%d new ranges: asked is %v, and the plan says %q", n, asked, e.Warnings)
		}
	}
}
