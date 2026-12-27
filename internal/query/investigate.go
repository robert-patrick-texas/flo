package query

import (
	"context"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Reach says how far back each kind of detail goes at one moment. A chart that somebody kept can then say whether the detail
// behind it is still there.
type Reach struct{ of *kept }

// Reach reads it. It costs next to nothing, so it needs no place in the line.
func (q *Querier) Reach(ctx context.Context) (*Reach, error) {
	ctx, stop := context.WithTimeout(ctx, newestTime)
	defer stop()
	k, err := q.horizon(ctx)
	if err != nil {
		return nil, problemOf(ctx, err)
	}
	return &Reach{k}, nil
}

// Gone says that an answer read detail that is not there any more. in is its question: the view, the fields and the selection
// say which table it was. Where that is not sure, because a typed text can name any field, the one that is kept longer counts:
// nothing is called gone that may be there.
func (r *Reach) Gone(in model.Query, was model.Info) bool {
	return !was.From.IsZero() && was.From.UnixMilli() < r.of.since[tableOf(in, was.Resolution).name]
}

func tableOf(in model.Query, read apitypes.InfoResolution) *table {
	fields := slices.Clone(in.GroupBy)
	for _, t := range in.Selection {
		fields = append(fields, t.Field)
	}
	family := sitePairs
	switch {
	case in.View == apitypes.QueryViewInterface:
		family = lines
	case in.View == apitypes.QueryViewOutside:
		family = outside
	case slices.ContainsFunc(fields, func(name string) bool {
		_, f, _ := model.FindField(name)
		fact := factOf(f.Name)
		return fact != "" && !slices.Contains(pairFacts, fact)
	}):
		family = rangePairs
	}
	switch read {
	case apitypes.InfoResolutionHour:
		return family[0]
	case apitypes.InfoResolutionMinute, apitypes.InfoResolutionN5Minutes:
		return family[1]
	}
	return flow
}
