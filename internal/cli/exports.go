package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
)

func exportFlag(c *cobra.Command, file *string) {
	c.Flags().StringVar(file, "export", "", "write all rows to this new `file`, as CSV, or as JSON with --output json")
}

// export has flo-api make a file with all rows, and fetches it. The rows never go through the memory of this program.
func (a *App) export(c *cobra.Command, file string, in apitypes.ExportRequest) error {
	ctx := c.Context()
	if c.Flags().Changed("limit") {
		return usage("give --limit or --export: a file has all rows")
	}
	switch a.format {
	case "", "table", "csv":
		in.Format = apitypes.ExportRequestFormatCsv
	case "json":
		in.Format = apitypes.ExportRequestFormatJson
	default:
		return usage("a file of --export is CSV or JSON")
	}
	if _, err := os.Lstat(file); !errors.Is(err, os.ErrNotExist) {
		return usage("%s is there already, or cannot be looked at: name a new file", file)
	}
	made, err := do[apitypes.Export](ctx, a, http.MethodPost, "/exports", in)
	if err != nil {
		return err
	}
	fmt.Fprintln(a.Err, "flo makes the file.")
	path := fmt.Sprintf("/exports/%d", made.Id)
	made, err = await(ctx, a, work{fmt.Sprintf("export %d", made.Id), path, "Until it ends, it is one of the exports that your account can have at a time."}, func(e apitypes.Export) step {
		return map[apitypes.ExportState]step{apitypes.ExportStateDone: ended, apitypes.ExportStateFailed: ended, apitypes.ExportStateRunning: running}[e.State]
	})
	if err != nil {
		return err
	}
	if made.State != apitypes.ExportStateDone {
		return fmt.Errorf("flo could not make the file. %s", made.Error)
	}
	if err := a.fetch(ctx, path+"/file", file); err != nil {
		return err
	}
	note := ""
	if made.Error != "" { // a file can be good and still end at a limit
		note = " " + made.Error
	}
	fmt.Fprintf(a.Err, "%s is written: %s.%s If the file leaves anything out, its end says so.\n", file, format.Plural(made.Rows, "row"), note)
	return nil
}

// fetch copies an answer to a new file that only this user can read: it holds addresses. A copy that stops half way goes again.
func (a *App) fetch(ctx context.Context, path, file string) error {
	api, err := a.API()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err = errors.Join(api.Download(ctx, path, out), out.Close()); err != nil {
		return errors.Join(fmt.Errorf("the file did not arrive whole, so it is removed: %w", err), os.Remove(file)) // this program made it a moment ago
	}
	return nil
}
