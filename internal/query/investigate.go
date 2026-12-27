package query

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Reach says how far back each kind of detail goes at one moment. A chart that somebody kept can then say whether the detail
// behind it is still there.
type Reach struct {
	q  *Querier
	of *kept
}

// Reach reads it. It costs next to nothing, so it needs no place in the line.
func (q *Querier) Reach(ctx context.Context) (*Reach, error) {
	ctx, stop := context.WithTimeout(ctx, newestTime)
	defer stop()
	k, err := q.horizon(ctx)
	if err != nil {
		return nil, problemOf(ctx, err)
	}
	return &Reach{q, k}, nil
}

// Gone says that an answer read detail that is not there any more. in is its question. Where nobody can say which table that
// was, such as after the end of a label that the question names, it is false: nothing is called gone that may be there.
func (r *Reach) Gone(ctx context.Context, in model.Query, was model.Info) bool {
	return !was.From.IsZero() && was.From.UnixMilli() < r.of.since[r.q.tableOf(ctx, in, was.Resolution)]
}

// tableOf is the name of the table with the steps of an answer, in the family that its question reads, or "".
func (q *Querier) tableOf(ctx context.Context, in model.Query, read apitypes.InfoResolution) string {
	tables := records
	switch {
	case read == apitypes.InfoResolutionRecords:
	case in.View == apitypes.QueryViewInterface: // one family has its summaries, whatever the fields are
		tables = lines
	case in.View == apitypes.QueryViewOutside:
		tables = outside
	default:
		qu, err := q.question(ctx, model.Viewer{Role: model.Operator}, model.Question{View: cmp.Or(in.View, apitypes.QueryViewCounted), GroupBy: in.GroupBy}, in.Selection, in.Search)
		if err == nil {
			err = qu.prepare()
		}
		if err != nil {
			return ""
		}
		tables = qu.family
	}
	i := slices.IndexFunc(tables, func(t *table) bool { return (&period{pieces: []piece{{t: t}}}).resolution() == read })
	if i < 0 {
		return ""
	}
	return tables[i].name
}

// Secret says that a selection or a search text names a thing that this package hides from a read-only account: the class
// watched or threat, a group made of them, or a range that only their list names.
func (q *Querier) Secret(ctx context.Context, selection []model.Term, search string) bool {
	everything := model.Viewer{Role: model.Operator}
	typed, err := q.Parse(ctx, everything, search)
	return err != nil || slices.ContainsFunc(slices.Concat(selection, typed.Terms), func(t model.Term) bool {
		refused := q.refuses(ctx, model.Viewer{Role: model.ReadOnly}, t)
		// What an operator cannot ask either is not there any more, and that is no secret.
		p, _ := errors.AsType[apitypes.Problem](refused)
		return p.Code == apitypes.HiddenRanges().Code || refused != nil && q.refuses(ctx, everything, t) == nil
	})
}

func (q *Querier) refuses(ctx context.Context, v model.Viewer, t model.Term) error {
	if err := v.Check(model.Question{View: apitypes.QueryViewCounted, Terms: []model.Term{t}}); err != nil {
		return err
	}
	_, err := q.resolve(ctx, q.current(), v, []model.Term{t})
	return err
}
