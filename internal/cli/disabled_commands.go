package cli

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

func init() { register(groupDefine, newDisabled) }

func newDisabled(a *App) *cobra.Command {
	c := &cobra.Command{
		Use:   "disabled",
		Short: "What is disabled, and what to do with it",
		Long:  "List all that is disabled: tags, labels, groups, categories, routers and more. An admin can enable or delete what the list shows.",
	}
	c.AddCommand(disabledList(a), disabledChange(a, apitypes.DisabledActionActionEnable, "Enable what the list shows", "  flo disabled enable --all --kind tag"),
		disabledChange(a, apitypes.DisabledActionActionDelete, "Delete what the list shows, and nothing that is still used",
			"  flo disabled delete --all --older-than 30d --dry-run\n  flo disabled delete --all --older-than 30d --reason \"Yearly cleanup\""))
	return c
}

type disabledFilter struct {
	kind, older string
	days        int64
}

func (f *disabledFilter) flags(c *cobra.Command) {
	c.Flags().StringVar(&f.kind, "kind", "", "only this `kind`, such as tag, label, group or router")
	c.Flags().StringVar(&f.older, "older-than", "", "only what was disabled this `time` ago or longer, such as 30d")
}

func (f *disabledFilter) read() (err error) {
	if f.older != "" {
		f.days, err = days(f.older)
	}
	return err
}

func disabledList(a *App) *cobra.Command {
	var f disabledFilter
	c := &cobra.Command{
		Use: "list", Short: "List it, oldest first", Example: "  flo disabled list --older-than 30d", Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			if err := f.read(); err != nil {
				return err
			}
			q := url.Values{}
			if f.kind != "" {
				q.Set("kind", f.kind)
			}
			if f.days > 0 {
				q.Set("older_than_days", strconv.FormatInt(f.days, 10))
			}
			if _, err := a.zone(c.Context()); err != nil {
				return err
			}
			all, err := do[apitypes.DisabledList](c.Context(), a, http.MethodGet, "/disabled?"+q.Encode(), nil)
			if err != nil {
				return err
			}
			t := a.disabledTable(all.Items, nil)
			if more := all.Total - int64(len(all.Items)); more > 0 {
				t.Notes = append(t.Notes, "The list has "+count(float64(more))+" more. Give --kind or --older-than.")
			}
			return a.Print(all, t)
		},
	}
	f.flags(c)
	return c
}

func (a *App) disabledTable(all []apitypes.Disabled, kept []apitypes.Disabled) Table {
	t := Table{Columns: []Column{{Name: "kind"}, {Name: "name"}, {Name: "disabled_at", Show: showTime(a.tz)}, {Name: "by"}, {Name: "still", Title: "WHAT IT STILL DOES"}, {Name: "uses_30_days", Title: "TRIED IN 30 DAYS"}, {Name: "used_by"}, {Name: "kept", Data: len(kept) == 0, Show: showYesNo}, {Name: "id", Data: true}}}
	for i, x := range append(all[:len(all):len(all)], kept...) {
		t.Rows = append(t.Rows, []any{x.Kind, x.Name, x.At, x.By, x.Still, x.Uses30Days, refNames(x.UsedBy), i >= len(all), x.Id})
	}
	if len(t.Rows) == 0 {
		t.Notes = []string{"There is none."}
	}
	return t
}

func disabledChange(a *App, action apitypes.DisabledActionAction, short, example string) *cobra.Command {
	var f disabledFilter
	var all, dry, yes bool
	var reason string
	c := &cobra.Command{Use: string(action), Short: short, Example: example, Args: cobra.NoArgs}
	f.flags(c)
	c.Flags().BoolVar(&all, "all", false, "all that --kind and --older-than leave. It must be there")
	c.Flags().BoolVar(&dry, "dry-run", false, "only show what would happen")
	c.Flags().BoolVar(&yes, "yes", false, "do not ask")
	c.Flags().StringVar(&reason, "reason", "", "`text` for the log: why you do it")
	c.RunE = func(c *cobra.Command, _ []string) error {
		switch {
		case !all:
			return usage("give --all. To see what that is: flo disabled list")
		case action == apitypes.DisabledActionActionDelete && reason == "" && !dry:
			return usage("give --reason: the log keeps it. To look first, give --dry-run")
		case !a.people() && !dry && !yes:
			return usage("give --dry-run or --yes with --output %s: nobody would see the question", a.format)
		}
		if err := f.read(); err != nil {
			return err
		}
		if _, err := a.zone(c.Context()); err != nil {
			return err
		}
		q := apitypes.DisabledAction{Action: action, Kind: f.kind, OlderThanDays: f.days, Reason: reason}
		would, err := do[apitypes.DisabledResult](c.Context(), a, http.MethodPost, "/disabled?dry_run=true", q)
		if err != nil {
			return err
		}
		t := a.disabledTable(would.Done, would.Kept)
		if len(would.Kept) > 0 {
			t.Notes = append(t.Notes, "KEPT: something still uses it, so it stays.")
		}
		if dry || len(would.Done) == 0 {
			t.Notes = append(t.Notes, "Nothing is changed.")
			return a.Print(would, t)
		}
		if a.people() {
			if err := t.text(a.Out); err != nil {
				return err
			}
		}
		if err := a.confirm(yes, map[apitypes.DisabledActionAction]string{"enable": "Enable ", "delete": "Delete for good: "}[action]+plural(int64(len(would.Done)), "thing")+"?"); err != nil {
			return err
		}
		done, err := do[apitypes.DisabledResult](c.Context(), a, http.MethodPost, "/disabled", q)
		if err != nil {
			return err
		}
		result := Table{Columns: []Column{{Name: "action"}, {Name: "done"}, {Name: "kept"}}, Rows: [][]any{{string(action), len(done.Done), len(done.Kept)}}}
		return a.Print(done, result)
	}
	return c
}
