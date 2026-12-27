package api

import (
	"context"
	"encoding/json"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

// rowsOf runs one SELECT in the flow database and reads each row into a T by the names of its columns. It is for short lists:
// each row travels as JSON. A NULL and a number that is none become nil in a pointer.
func rowsOf[T any](ctx context.Context, s *Server, v model.Viewer, sql string, a *query.Args) ([]T, error) {
	var line proto.ColStr
	out := []T{}
	err := s.Questions.Read(ctx, v, "SELECT formatRowNoNewline('JSONEachRow', *) AS line FROM ("+sql+")", a, proto.Results{{Name: "line", Data: &line}}, func(rows int) error {
		for i := range rows {
			var row T
			if err := json.Unmarshal(line.RowBytes(i), &row); err != nil {
				return err
			}
			out = append(out, row)
		}
		return nil
	})
	return out, err
}

func unix(s int64) time.Time {
	if s <= 0 {
		return time.Time{}
	}
	return time.Unix(s, 0).UTC()
}

const day = 24 * time.Hour
