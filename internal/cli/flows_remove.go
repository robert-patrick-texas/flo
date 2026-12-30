package cli

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
)

func flowsRemove(a *App) *cobra.Command {
	var o older
	var summaries bool
	c := &cobra.Command{
		Use: "remove", Short: "Remove the older flow records for good", Args: cobra.NoArgs,
		Long: "Remove the flow records of the days before a day, for good, to make space on the disk. Only an admin can.\n\n" +
			"flo shows first what would go, and asks. Only whole days go, by UTC, and the day of now always stays. The summaries stay too, so totals of sites, ranges and applications reach back as before: --summaries removes their older part as well. " +
			"A summary by the hour goes by whole months.\n\nflo removes old data by itself after the days in retention.*, and earlier when a limit of the disk is reached. The audit says who removed what, and why.",
		Example: "  flo flows remove --before 2026-12-20 --dry-run\n  flo flows remove --before 2026-12-20 --reason \"The disk is needed for something else\"",
		RunE:    func(c *cobra.Command, _ []string) error { return a.removeFlows(c, o, summaries) },
	}
	o.flags(c, "The days that end by then go")
	c.Flags().BoolVar(&summaries, "summaries", false, "remove the older part of each summary too")
	return c
}

func (a *App) removeFlows(c *cobra.Command, o older, summaries bool) error {
	return removeOlder(c, a, o, removal[apitypes.FlowsRemoved]{
		path: "/flows/remove", goes: "the days that end by then go",
		body: func(before time.Time) any {
			return apitypes.FlowRemoval{Before: before, Summaries: summaries, Reason: o.reason}
		},
		table: func(would apitypes.FlowsRemoved) Table {
			a.tz = time.UTC // only whole days of UTC go
			return removedTable(would)
		},
		parts: removedParts,
		end: func(done apitypes.FlowsRemoved) error {
			if done.JobId == nil {
				return errors.New("flo-api did not say which job does it: look on the page Admin, Jobs")
			}
			return a.finish(c.Context(), apitypes.JobRef{JobId: *done.JobId})
		},
	})
}

func removedParts(x apitypes.FlowsRemoved) string {
	var parts []string
	if x.Days > 0 {
		parts = append(parts, fmt.Sprintf("%s of flow records (%s)", format.Plural(x.Days, "day"), format.Plural(x.Records, "record")))
	}
	if n := len(x.Summaries); n > 0 {
		word := "summaries"
		if n == 1 {
			word = "summary"
		}
		parts = append(parts, fmt.Sprintf("the older part of %d %s", n, word))
	}
	return strings.Join(parts, " and ")
}

func removedTable(x apitypes.FlowsRemoved) Table {
	at := showTime(time.UTC)
	t := Table{Columns: []Column{{Name: "before", Show: at}, {Name: "days"}, {Name: "records", Show: showCount}, {Name: "oldest", Show: at}, {Name: "newest", Show: at}, {Name: "summaries", Data: true}}}
	var names []string
	for _, s := range x.Summaries {
		names = append(names, s.Table)
		t.Notes = append(t.Notes, "Of the summary \""+s.Table+"\", all before "+at(s.Before)+" goes too.")
	}
	row := []any{x.Before, x.Days, x.Records, nil, nil, strings.Join(names, ", ")}
	if x.Oldest != nil && x.Newest != nil {
		row[3], row[4] = *x.Oldest, *x.Newest
	}
	t.Rows = [][]any{row}
	return t
}
