package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chstore"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// RemoveFlows is the kind of the job behind flo flows remove. flo-api makes it.
const RemoveFlows = "remove-flows"

// Removal is its input: the older part goes, up to a midnight in UTC.
type Removal struct {
	Before    time.Time `json:"before"`
	Summaries bool      `json:"summaries"`
}

// Remover removes flow records. chstore.Store.Remove is one: what it took before an error stands beside the error, and the next call has
// only the rest.
type Remover func(ctx context.Context, before time.Time, summaries bool, progress func(float64)) (chstore.Removed, error)

// Kinds gives that job.
func (remove Remover) Kinds(db *pgxpool.Pool) map[string]model.JobFunc {
	return map[string]model.JobFunc{RemoveFlows: func(ctx context.Context, input []byte, progress func(float64)) (any, error) {
		var in Removal
		if err := json.Unmarshal(input, &in); err != nil {
			return nil, err
		}
		all, err := Kept[chstore.Removed](ctx, db)
		if err != nil {
			return nil, IfAway(err)
		}
		part, err := remove(ctx, in.Before, in.Summaries, progress)
		addRemoved(&all, part)
		if err == nil {
			return Result{Summary: removedWords(all, in.Before)}, nil
		}
		if all.Days == 0 && len(all.Summaries) == 0 {
			return nil, IfAway(Why(ctx, err))
		}
		saving, stop := context.WithTimeout(context.WithoutCancel(ctx), lost/3)
		defer stop()
		_ = Keep(saving, db, all) // without it, the next try reports only what it takes itself
		return nil, IfAway(fmt.Errorf("%w. Before that: %s", Why(ctx, err), removedWords(all, in.Before)))
	}}
}

// addRemoved adds what a later try took.
func addRemoved(all *chstore.Removed, part chstore.Removed) {
	all.Before, all.Days, all.Records = part.Before, all.Days+part.Days, all.Records+part.Records
	if !part.Oldest.IsZero() && (all.Oldest.IsZero() || part.Oldest.Before(all.Oldest)) {
		all.Oldest = part.Oldest
	}
	if part.Newest.After(all.Newest) {
		all.Newest = part.Newest
	}
	for _, x := range part.Summaries {
		if i := slices.IndexFunc(all.Summaries, func(y apitypes.SummaryGone) bool { return y.Table == x.Table }); i >= 0 {
			all.Summaries[i] = x
		} else {
			all.Summaries = append(all.Summaries, x)
		}
	}
}

// removedWords says what went. The page Jobs and flo flows remove show it. What a try took before flo-worker was killed is not in it, so it
// never says that nothing had to go.
func removedWords(x chstore.Removed, before time.Time) string {
	date := func(t time.Time) string { return t.UTC().Format(time.DateOnly) }
	out := "There are no flow records from before " + date(before) + " any more."
	if x.Days > 0 {
		out = fmt.Sprintf("%s of flow records went, with %s from %s to %s.", format.Plural(x.Days, "day"), format.Plural(int64(x.Records), "record"), date(x.Oldest), date(x.Newest))
	}
	var shorter []string
	for _, s := range x.Summaries {
		shorter = append(shorter, s.Table+" before "+date(s.Before))
	}
	if len(shorter) > 0 {
		out += " The summaries lost their older part: " + strings.Join(shorter, ", ") + "."
	}
	return out
}
