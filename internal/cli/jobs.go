package cli

import (
	"context"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// finish waits for a job and prints how it ended.
func (a *App) finish(ctx context.Context, ref apitypes.JobRef) error {
	job, err := a.job(ctx, ref.JobId)
	if err != nil {
		return err
	}
	return a.Print(job, Table{Columns: []Column{{Name: "job"}, {Name: "state"}, {Name: "summary"}}, Rows: [][]any{{job.Id, string(job.State), job.Summary}}})
}
