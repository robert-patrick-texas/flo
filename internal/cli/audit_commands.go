package cli

import (
	"fmt"
	"net/http"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func init() { register(groupServer, newAudit) }

func newAudit(a *App) *cobra.Command {
	c := &cobra.Command{Use: "audit", Short: "Clear the older part of the audit", Long: "The page Admin, Audit shows who did what. This removes its older part."}
	c.AddCommand(auditClear(a))
	return c
}

// clearing holds the options of flo audit clear.
type clearing struct {
	before, reason string
	dry, yes       bool
}

func auditClear(a *App) *cobra.Command {
	var o clearing
	c := &cobra.Command{
		Use: "clear", Short: "Remove old entries for good", Args: cobra.NoArgs,
		Long: "Remove what is older than a day or a time from the audit and from the log of searches, for good. Only an admin can.\n\n" +
			"The audit gets an entry that says who cleared it, when, how much and why. No clearing removes that one. flo removes all entries by itself after the time in retention.audit_days.",
		Example: "  flo audit clear --before 2026-06-01 --dry-run\n  flo audit clear --before 2026-06-01 --reason \"Yearly cleanup\"",
		RunE:    func(c *cobra.Command, _ []string) error { return a.clearAudit(c, o) },
	}
	c.Flags().StringVar(&o.before, "before", "", "`time`, such as "+timeForm+". A date is the start of that day. What is older goes")
	c.Flags().StringVar(&o.reason, "reason", "", "`text` for the audit: why you do it")
	c.Flags().BoolVar(&o.dry, "dry-run", false, "only show what would go")
	yesFlag(c, &o.yes)
	return c
}

func (a *App) clearAudit(c *cobra.Command, o clearing) error {
	switch {
	case o.before == "":
		return usage("give --before: what is older than that day goes")
	case o.reason == "" && !o.dry:
		return usage("give --reason: the audit keeps it. To look first, give --dry-run")
	}
	if err := a.canAsk(o.yes || o.dry, "--dry-run or "); err != nil {
		return err
	}
	zone, err := a.zone(c.Context())
	if err != nil {
		return err
	}
	before, ok := model.ReadMoment(o.before, a.clock(), zone)
	if !ok {
		return noTime(o.before)
	}
	ask := func(path string) (apitypes.AuditCleared, error) {
		return do[apitypes.AuditCleared](c.Context(), a, http.MethodPost, path, apitypes.AuditClearing{Before: before, Reason: o.reason})
	}
	would, err := ask("/audit/clear?dry_run=true")
	if err != nil {
		return err
	}
	t := a.clearedTable(would)
	if o.dry || would.Entries+would.Searches == 0 {
		t.Notes = []string{"Nothing is changed."}
		return a.Print(would, t)
	}
	if a.people() {
		if err := a.show(t); err != nil {
			return err
		}
	}
	if err := a.agree(c.Context(), o.yes, "Remove "+bothLogs(would)+" for good?"); err != nil {
		return err
	}
	done, err := ask("/audit/clear")
	if err != nil {
		return err
	}
	if a.people() {
		return a.Say("Gone: " + bothLogs(done) + ". The audit says who cleared it.")
	}
	return a.Print(done, a.clearedTable(done))
}

func bothLogs(x apitypes.AuditCleared) string {
	word := "entries"
	if x.Entries == 1 {
		word = "entry"
	}
	return fmt.Sprintf("%s %s of the audit and %s of the log of searches", format.Count(float64(x.Entries)), word, format.Count(float64(x.Searches)))
}

func (a *App) clearedTable(x apitypes.AuditCleared) Table {
	at := showTime(a.tz)
	return Table{Columns: []Column{{Name: "before", Show: at}, {Name: "entries", Show: showCount}, {Name: "searches", Show: showCount}, {Name: "first_at", Title: "OLDEST", Show: at}, {Name: "last_at", Title: "NEWEST", Show: at}},
		Rows: [][]any{{x.Before, x.Entries, x.Searches, moment(x.FirstAt), moment(x.LastAt)}}}
}
