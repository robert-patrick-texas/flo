package cli

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func init() {
	register(groupDefine, newTag)
	register(groupDefine, newCategory)
}

func newTag(a *App) *cobra.Command {
	c := &cobra.Command{
		Use:   "tag",
		Short: "Flow tags, and tags of stored flows",
		Long: "A tag is a mark that a rule writes on a flow when it arrives. People make and change tags on the web pages.\n" +
			"Only an admin can change the tags of stored flows, and only here. The bytes, the addresses and the ports of a flow never change.",
	}
	c.AddCommand(tagList(a),
		a.rebuild(correction{use: "rebuild TAG", kind: apitypes.RebuildKindTag, short: "Test the rules of a tag again on stored flows",
			example: "  flo tag rebuild teams-unmarked --from 2026-12-14 --to 2026-12-15 --dry-run"}),
		a.rebuild(correction{use: "add TAG", kind: apitypes.RebuildKindTagAdd, short: "Put a tag on the stored flows that match a search",
			example: "  flo tag add incident-1234 --match \"site:S01 port:445\" --from 2026-12-14 --to 2026-12-15 --reason \"Case 1234\""}),
		a.rebuild(correction{use: "remove TAG", kind: apitypes.RebuildKindTagRemove, short: "Take a tag off stored flows",
			example: "  flo tag remove old-name --from 2026-12-01 --to 2026-12-15 --reason \"Renamed\""}))
	return c
}

func newCategory(a *App) *cobra.Command {
	c := &cobra.Command{
		Use:   "category",
		Short: "Applications, and those of stored flows",
		Long: "A category says which application a flow belongs to. Its rules act when a flow arrives, so a change is about new flows.\n" +
			"Only an admin can change stored flows, and only here.",
	}
	c.AddCommand(categoryList(a), a.rebuild(correction{use: "rebuild", kind: apitypes.RebuildKindCategory, short: "Test the rules of all categories again on stored flows",
		example: "  flo category rebuild --from 2026-12-14 --to 2026-12-15 --dry-run"}))
	return c
}

func tagList(a *App) *cobra.Command {
	return listOf(a, "tag", "List the tags", "/tags", func(all []apitypes.Tag) Table {
		t := Table{Columns: []Column{{Name: "tag"}, {Name: "name"}, {Name: "enabled", Show: showYesNo}, {Name: "rules"}, {Name: "flows_day", Title: "FLOWS, PAST DAY", Show: showCount}, {Name: "used_by"}, {Name: "note"}, {Name: "id", Data: true}}}
		for _, x := range all {
			t.Rows = append(t.Rows, []any{x.Slug, x.Name, x.Enabled, len(x.Rules), known(x.FlowsDay), refNames(x.UsedBy), x.Note, x.Id})
		}
		return t
	})
}

func categoryList(a *App) *cobra.Command {
	return listOf(a, "category", "List the categories, in the order in which they are tried", "/categories", func(all []apitypes.Category) Table {
		t := Table{Columns: []Column{{Name: "place"}, {Name: "category"}, {Name: "name"}, {Name: "enabled", Show: showYesNo}, {Name: "rules"}, {Name: "share_day", Title: "PAST DAY", Show: showPercent}, {Name: "changed", Title: "CHANGED HERE", Show: showYesNo}, {Name: "id", Data: true}},
			Notes: []string{"The first one that matches wins."}}
		for _, x := range all {
			t.Rows = append(t.Rows, []any{x.Place, x.Slug, x.Name, x.Enabled, len(x.Rules), known(x.ShareDay), x.Changed, x.Id})
		}
		return t.orNone("There is none.")
	})
}

func listOf[T any](a *App, word, short, path string, table func([]T) Table) *cobra.Command {
	return &cobra.Command{
		Use: "list", Short: short, Example: "  flo " + word + " list", Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			all, err := pages[T](c.Context(), a, path, url.Values{"state": {"all"}}, everything)
			if err != nil {
				return err
			}
			return a.Print(all, table(all.Items))
		},
	}
}

// correction is a change of stored flows. flo-worker makes it in the background, and rebuilds the summaries too.
type correction struct {
	use, short, example string
	kind                apitypes.RebuildKind

	from, to, match, reason string
	dry, yes, quick         bool
}

func (a *App) rebuild(o correction) *cobra.Command {
	what := "tag"
	if o.kind == apitypes.RebuildKindSite {
		what = "site"
	}
	named := strings.Contains(o.use, " ")
	c := &cobra.Command{Use: o.use, Short: o.short, Example: o.example, Args: cobra.NoArgs,
		Long: o.short + ".\n\nflo shows the period, and asks. How many flows change is known when the work is done. It goes on in the background, and the summaries follow. Flows that have expired stay as they are in the summaries."}
	if named {
		c.Args, c.ValidArgsFunction = cobra.ExactArgs(1), suggestions(a, what)
	}
	f := c.Flags()
	f.StringVar(&o.from, "from", "", "start `time`, such as "+timeForm)
	f.StringVar(&o.to, "to", "", "end `time`, not included. A date is the start of that day")
	f.StringVar(&o.reason, "reason", "", "`text` for the audit: why you do it")
	f.BoolVar(&o.dry, "dry-run", false, "only check the command, and show the period")
	yesFlag(c, &o.yes)
	f.BoolVar(&o.quick, "no-wait", false, "do not wait for the end of the work")
	if o.kind == apitypes.RebuildKindTagAdd {
		f.StringVar(&o.match, "match", "", "the flows: `text` as in the search box")
	}
	c.RunE = func(c *cobra.Command, args []string) error {
		q, err := o.question(c, a, args)
		if err != nil {
			return err
		}
		return a.correct(c, q, o)
	}
	return c
}

func (o *correction) question(c *cobra.Command, a *App, args []string) (apitypes.Rebuild, error) {
	q := apitypes.Rebuild{Kind: o.kind, Match: o.match, Reason: o.reason}
	switch {
	case o.from == "" || o.to == "":
		return q, usage("give --from and --to")
	case o.kind == apitypes.RebuildKindTagAdd && strings.TrimSpace(o.match) == "":
		return q, usage("give --match, or the tag would go on every flow")
	case o.reason == "" && !o.dry:
		return q, usage("give --reason: the audit keeps it. To look first, give --dry-run")
	}
	if err := a.canAsk(o.yes || o.dry, "--dry-run or "); err != nil {
		return q, err
	}
	zone, err := a.zone(c.Context())
	if err != nil {
		return q, err
	}
	var ok bool
	if q.From, ok = model.ReadMoment(o.from, a.clock(), zone); !ok {
		return q, noTime(o.from)
	}
	if q.To, ok = model.ReadEnd(o.to, q.From, a.clock(), zone); !ok {
		return q, noTime(o.to)
	}
	if !q.From.Before(q.To) {
		return q, usage("--from must be before --to")
	}
	if len(args) > 0 && o.kind == apitypes.RebuildKindSite {
		site, err := a.site(c.Context(), args[0])
		if err != nil {
			return q, err
		}
		q.Id = site.Id
	} else if len(args) > 0 {
		tag, err := byName(c.Context(), a, "/tags", url.Values{"state": {"all"}}, "tag", args[0], func(t apitypes.Tag) []string { return []string{t.Slug, t.Name} })
		if err != nil {
			return q, err
		}
		q.Id = tag.Id
	}
	return q, nil
}

func (a *App) correct(c *cobra.Command, q apitypes.Rebuild, o correction) error {
	effect, err := do[apitypes.Effect](c.Context(), a, http.MethodPost, "/rebuilds?dry_run=true", q)
	if err != nil {
		return err
	}
	at := showTime(a.tz)
	t := Table{Upright: true, Columns: []Column{{Name: "from", Show: at}, {Name: "to", Show: at}, {Name: "records_changed", Title: "FLOWS THAT CHANGE", Show: showCount}, {Name: "bytes_day", Title: "BYTES OF THE PAST DAY", Show: showAs(apitypes.MeasureBytes)}},
		Rows: [][]any{{q.From, q.To, known(effect.RecordsChanged), known(effect.BytesDay)}}, Notes: effectNotes(effect)}
	if o.dry {
		t.Notes = append(t.Notes, "Nothing is changed.")
		return a.Print(effect, t)
	}
	if a.people() {
		if err := a.show(t); err != nil {
			return err
		}
		fmt.Fprintln(a.Err)
	}
	if err := a.agree(c.Context(), o.yes, "Change these stored flows?"); err != nil {
		return err
	}
	ref, err := do[apitypes.JobRef](c.Context(), a, http.MethodPost, "/rebuilds", q)
	if err != nil {
		return err
	}
	if ref.JobId == 0 {
		return errors.New("flo-api did not say which job does it: look on the page Admin")
	}
	if o.quick {
		return a.Print(ref, Table{Columns: []Column{{Name: "job"}}, Rows: [][]any{{ref.JobId}}, Notes: []string{"The job goes on by itself. The page Admin shows how far it is."}})
	}
	return a.finish(c.Context(), ref)
}

// days reads a time such as 30d, for a route that counts in whole days.
func days(text string) (int64, error) {
	var d time.Duration
	if err := durationOf(&d)(text); err != nil {
		return 0, usage("%w", err)
	}
	if d%(24*time.Hour) != 0 {
		return 0, usage("give a number of whole days, such as 30d")
	}
	return int64(d / (24 * time.Hour)), nil
}
