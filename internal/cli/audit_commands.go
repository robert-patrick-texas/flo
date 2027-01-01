package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
)

func init() { register(groupServer, newAudit) }

func newAudit(a *App) *cobra.Command {
	c := &cobra.Command{Use: "audit", Short: "Clear the older part of the audit", Long: "The page Admin, Audit shows who did what. This removes its older part."}
	c.AddCommand(auditClear(a))
	return c
}

func auditClear(a *App) *cobra.Command {
	var o older
	c := &cobra.Command{
		Use: "clear", Short: "Remove old entries for good", Args: cobra.NoArgs,
		Long: "Remove for good what is older than a day or a time. It goes from the audit and from the log of searches. Only an admin can.\n\n" +
			"The audit gets an entry that says who cleared it, when, how much and why. No clearing removes that one. flo removes all entries by itself after the time in retention.audit_days.",
		Example: "  flo audit clear --before 2026-06-01 --dry-run\n  flo audit clear --before 2026-06-01 --reason \"Yearly cleanup\"",
		RunE:    func(c *cobra.Command, _ []string) error { return a.clearAudit(c, o) },
	}
	o.flags(c, "A date is the start of that day. What is older goes")
	return c
}

func (a *App) clearAudit(c *cobra.Command, o older) error {
	return removeOlder(c, a, o, removal[apitypes.AuditCleared]{
		path: "/audit/clear", goes: "what is older than that day goes",
		body:  func(before time.Time) any { return apitypes.AuditClearing{Before: before, Reason: o.reason} },
		table: a.clearedTable,
		parts: func(x apitypes.AuditCleared) string {
			if x.Entries+x.Searches == 0 {
				return ""
			}
			return bothLogs(x)
		},
		end: func(done apitypes.AuditCleared) error {
			if a.people() {
				return a.Say("Gone: " + bothLogs(done) + ". The audit says who cleared it.")
			}
			return a.Print(done, a.clearedTable(done))
		},
	})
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
