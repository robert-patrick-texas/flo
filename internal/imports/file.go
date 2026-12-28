package imports

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// hasFile is a condition for a row i of the table import. What a source said in a run is no file that an import takes.
const hasFile = "(i.content IS NOT NULL AND i.kind <> '" + sourceRun + "')"

// File gives the file of an import as flo took it in, and its name. The audit has it among the saved files, and not among the exports, which
// have a job. jobs.TrimImports says how long flo keeps one.
func (i *Imports) File(ctx context.Context, who audit.Actor, id int64) (name string, content []byte, err error) {
	if err := settings.Check(who.Viewer, "getImportFile"); err != nil {
		return "", nil, err
	}
	var kind string
	err = i.o.DB.QueryRow(ctx, "SELECT i.kind, i.name, CASE WHEN "+hasFile+" THEN i.content END FROM import i WHERE i.id = $1", id).Scan(&kind, &name, &content)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, apitypes.NotFound("import")
	}
	if err != nil {
		return "", nil, err
	}
	gone := apitypes.Problem{Code: "file_gone", Status: http.StatusNotFound, Title: "flo does not have the file of this import any more. It keeps those of the newest 20 of each source and kind.", Next: "Take the file from where it came from. Or save what flo has now, on the page Imports."}
	switch {
	case kind == sourceRun:
		gone.Title, gone.Next = "This import is a run of a source, and has no file.", "The page Sources says where flo reads it."
		return "", nil, gone
	case content == nil:
		return "", nil, gone
	}
	return name, content, audit.Write(ctx, i.o.DB, audit.Entry{Who: who, Action: audit.Exported, Kind: "csv", Name: name, After: map[string]any{"import": id}})
}
