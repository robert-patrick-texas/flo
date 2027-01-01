package cli

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
)

func importHistory(a *App) *cobra.Command {
	var kind string
	var limit int
	c := &cobra.Command{
		Use: "history", Short: "List the imports, newest first", Example: "  flo import history\n  flo import history --kind ranges", Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			zone, err := a.zone(c.Context())
			if err != nil {
				return err
			}
			q := url.Values{}
			if kind != "" {
				q.Set("kind", kind)
			}
			found, err := pages[apitypes.Import](c.Context(), a, "/imports", q, limit)
			if err != nil {
				return err
			}
			return a.Print(found, importRows(found.Items, zone, found.cut()...))
		},
	}
	c.Flags().StringVar(&kind, "kind", "", "only this `kind`, such as ranges")
	atMost(c, &limit, "limit", "imports", 50, maxListed)
	return c
}

func importRows(items []apitypes.Import, zone *time.Location, notes ...string) Table {
	at := showTime(zone)
	t := Table{Columns: []Column{{Name: "import"}, {Name: "at", Show: at}, {Name: "kind"}, {Name: "name"}, {Name: "by"}, {Name: "state"}, {Name: "applied_at", Title: "APPLIED", Show: at}, {Name: "settings_version", Data: true}}, Notes: notes}
	for _, x := range items {
		t.Rows = append(t.Rows, []any{x.Id, x.At, x.Kind, x.Name, x.By, string(x.State), moment(x.AppliedAt), x.SettingsVersion})
	}
	return t
}

// hasPlan tells a plan without changes from an import without a plan: its list of changes is there, and empty.
func hasPlan(x apitypes.Import) bool { return x.Plan.Rows != nil }

func importShow(a *App) *cobra.Command {
	return &cobra.Command{
		Use: "show NUMBER", Short: "Show what an import changes, or changed", Example: "  flo import show 42", Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			id, err := numberOf(args[0], "an import", "flo import history")
			if err != nil {
				return err
			}
			x, err := do[apitypes.Import](c.Context(), a, http.MethodGet, importPath(id), nil)
			if err != nil {
				return err
			}
			return a.Print(x, planTable(x, true))
		},
	}
}

func importApply(a *App) *cobra.Command {
	var edits bool
	c := &cobra.Command{
		Use: "apply NUMBER", Short: "Apply an import that is planned", Long: "Apply an import that is planned. Look at it first with flo import show.", Example: "  flo import show 42\n  flo import apply 42", Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			id, err := numberOf(args[0], "an import", "flo import history")
			if err != nil {
				return err
			}
			if _, err := a.zone(c.Context()); err != nil {
				return err
			}
			return a.applyImport(c, id, edits)
		},
	}
	c.Flags().BoolVar(&edits, "replace-edits", false, "also replace what somebody changed in flo")
	return c
}

func importRollback(a *App) *cobra.Command {
	var yes bool
	c := &cobra.Command{
		Use: "rollback NUMBER", Short: "Take an import back", Example: "  flo import history\n  flo import rollback 42", Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			if err := a.canAsk(yes, ""); err != nil {
				return err
			}
			id, err := numberOf(args[0], "an import", "flo import history")
			if err != nil {
				return err
			}
			zone, err := a.zone(c.Context())
			if err != nil {
				return err
			}
			if err := a.agree(c.Context(), yes, fmt.Sprintf("Take import %d back?", id)); err != nil {
				return err
			}
			x, err := do[apitypes.Import](c.Context(), a, http.MethodPost, importPath(id)+"/rollback", nil)
			if err != nil {
				return err
			}
			if x.State != apitypes.ImportStateRolledBack {
				return fmt.Errorf("import %d is %s, and not taken back", id, x.State)
			}
			return a.Print(x, importRows([]apitypes.Import{x}, zone, "It is taken back."))
		},
	}
	yesFlag(c, &yes)
	return c
}

// numberOf reads the number of a thing that has no name.
func numberOf(text, word, where string) (int64, error) {
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil || n < 1 {
		return 0, usage("%q is not the number of %s. %s shows them", text, word, where)
	}
	return n, nil
}

// planTable shows the changes of an import, or its mistakes. last: the command ends here, so it says how to go on.
func planTable(x apitypes.Import, last bool) Table {
	p := x.Plan
	// The import says the same, and counts the numbers.
	p.Effect.NeedsApproval = ""
	p.Effect.Summary = strings.Replace(p.Effect.Summary, " "+format.Changes(p.Added, p.Changed, p.Removed)+".", "", 1)
	if len(p.Mistakes) > 0 {
		t := Table{Columns: []Column{{Name: "line"}, {Name: "field"}, {Name: "message", Title: "MISTAKE"}}}
		for _, m := range p.Mistakes {
			line := any(m.Line)
			if m.Line == 0 {
				line = nil
			}
			t.Rows = append(t.Rows, []any{line, m.Field, m.Message})
		}
		return t
	}
	t := Table{Columns: []Column{{Name: "change"}, {Name: "object"}, {Name: "what"}, {Name: "line", Data: true}}}
	if !hasPlan(x) {
		t.Notes = []string{fmt.Sprintf("Import %d is %s. flo-api does not say what it changes.", x.Id, x.State)}
		return t
	}
	for _, r := range p.Rows {
		t.Rows = append(t.Rows, []any{string(r.Change), r.Object, changed(r), r.Line})
	}
	if all := p.Added + p.Changed + p.Removed; all > int64(len(p.Rows)) {
		t.Notes = append(t.Notes, fmt.Sprintf("These are %s of %s changes.", format.Count(float64(len(p.Rows))), format.Count(float64(all))))
	}
	t.Notes = append(t.Notes, counts(x))
	if n := p.Effect.RecordsChanged; n != nil && *n > 0 {
		t.Notes = append(t.Notes, format.Plural(*n, "stored record")+" of these interfaces would count in another way. Counting the past again can also correct other routers.")
	}
	t.Notes = append(t.Notes, effectNotes(p.Effect)...)
	for _, q := range p.Questions {
		t.Notes = append(t.Notes, fmt.Sprintf("%s, %s: %s says %q, and %s says %q.", q.Object, q.Field, q.Winner, q.WinnerValue, q.Loser, q.LoserValue))
	}
	if len(p.Questions) > 0 {
		t.Notes = append(t.Notes, "A person set these values in flo. They stay, unless you apply the import with --replace-edits.")
	}
	if x.NeedsApproval != "" {
		t.Notes = append(t.Notes, "It needs a look by a person. "+x.NeedsApproval)
	}
	if last && x.State == apitypes.ImportStatePlanned && p.Added+p.Changed+p.Removed > 0 {
		t.Notes = append(t.Notes, fmt.Sprintf("Nothing is changed yet. To apply it: flo import apply %d", x.Id))
	}
	return t
}

func counts(x apitypes.Import) string {
	n := func(v int64) string { return format.Count(float64(v)) }
	return fmt.Sprintf("Import %d (%s): %s added, %s changed, %s removed, %s the same.", x.Id, x.State, n(x.Plan.Added), n(x.Plan.Changed), n(x.Plan.Removed), n(x.Plan.Same))
}

// runTable shows the changes of all imports of a run together, each with the number of its import.
func runTable(source string, run sourceRun) Table {
	if len(run.Imports) == 0 { // it read the source, and nothing is new
		return Table{Columns: []Column{{Name: "source"}, {Name: "summary"}}, Rows: [][]any{{source, run.Job.Summary}}}
	}
	t := Table{Columns: []Column{{Name: "import"}, {Name: "change"}, {Name: "object"}, {Name: "what"}, {Name: "line", Data: true}}}
	if run.Job.Summary != "" {
		t.Notes = []string{run.Job.Summary}
	}
	for _, x := range run.Imports {
		plan := planTable(x, true)
		t.Notes = append(t.Notes, plan.Notes...)
		for i, row := range plan.Rows {
			if len(x.Plan.Mistakes) > 0 {
				m := x.Plan.Mistakes[i]
				row = []any{"mistake", m.Field, m.Message, m.Line}
			}
			t.Rows = append(t.Rows, append([]any{x.Id}, row...))
		}
	}
	return t
}

func effectNotes(e apitypes.Effect) []string {
	var out []string
	if e.Summary != "" {
		out = append(out, e.Summary)
	}
	for _, w := range e.Warnings {
		out = append(out, "Look at this: "+w)
	}
	if e.NeedsApproval != "" {
		out = append(out, "It needs a second yes. "+e.NeedsApproval)
	}
	return out
}

// changed writes each field that differs: "site: S02 to S01".
func changed(r apitypes.ImportRow) string {
	fields := slices.Sorted(maps.Keys(r.After))
	for f := range r.Before {
		if _, both := r.After[f]; !both {
			fields = append(fields, f)
		}
	}
	slices.Sort(fields)
	var out []string
	for _, f := range fields {
		before, after := r.Before[f], r.After[f]
		switch {
		case before == after:
		case before == "":
			out = append(out, f+": "+after)
		case after == "":
			out = append(out, f+": "+before+" goes")
		default:
			out = append(out, f+": "+before+" to "+after)
		}
	}
	return strings.Join(out, ", ")
}
