package cli

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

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

// disabling holds the options of flo disabled enable and delete.
type disabling struct {
	disabledFilter
	all, dry, yes bool
	reason        string
}

func disabledChange(a *App, action apitypes.DisabledActionAction, short, example string) *cobra.Command {
	var o disabling
	c := &cobra.Command{Use: string(action), Short: short, Example: example, Args: cobra.NoArgs}
	o.flags(c)
	c.Flags().BoolVar(&o.all, "all", false, "all that --kind and --older-than leave. It must be there")
	c.Flags().BoolVar(&o.dry, "dry-run", false, "only show what would happen")
	c.Flags().BoolVar(&o.yes, "yes", false, "do not ask")
	c.Flags().StringVar(&o.reason, "reason", "", "`text` for the log: why you do it")
	c.RunE = func(c *cobra.Command, _ []string) error {
		switch {
		case !o.all:
			return usage("give --all. To see what that is: flo disabled list")
		case action == apitypes.DisabledActionActionDelete && o.reason == "" && !o.dry:
			return usage("give --reason: the log keeps it. To look first, give --dry-run")
		}
		if err := a.canAsk(o.yes || o.dry, "--dry-run or "); err != nil {
			return err
		}
		if err := o.read(); err != nil {
			return err
		}
		if _, err := a.zone(c.Context()); err != nil {
			return err
		}
		return a.changeDisabled(c, apitypes.DisabledAction{Action: action, Kind: o.kind, OlderThanDays: o.days, Reason: o.reason}, o)
	}
	return c
}

func (a *App) changeDisabled(c *cobra.Command, q apitypes.DisabledAction, o disabling) error {
	ask := func(path string) (apitypes.DisabledResult, error) {
		return do[apitypes.DisabledResult](c.Context(), a, http.MethodPost, path, q)
	}
	const look = "/disabled?dry_run=true"
	would, err := ask(look)
	if err != nil {
		return err
	}
	t := a.disabledTable(would.Done, would.Kept)
	if len(would.Kept) > 0 {
		t.Notes = append(t.Notes, "KEPT: something still uses it, so it stays.")
	}
	if o.dry || len(would.Done) == 0 {
		t.Notes = append(t.Notes, "Nothing is changed.")
		return a.Print(would, t)
	}
	if a.people() {
		if err := a.show(t); err != nil {
			return err
		}
	}
	if err := a.agree(c.Context(), o.yes, map[apitypes.DisabledActionAction]string{"enable": "Enable ", "delete": "Delete for good: "}[q.Action]+plural(int64(len(would.Done)), "thing")+"?"); err != nil {
		return err
	}
	if !o.yes { // flo-api takes the filter and no names, so what it does must still be what the person saw
		now, err := ask(look)
		if err != nil {
			return err
		}
		if more := newIn(now.Done, would.Done); len(more) > 0 {
			return fmt.Errorf("nothing is changed: %s came to the list while you looked. Give the command again", strings.Join(more, ", "))
		}
	}
	done, err := ask("/disabled")
	if err != nil {
		return err
	}
	if !a.people() {
		return a.Print(done, a.disabledTable(done.Done, done.Kept))
	}
	result := Table{Columns: []Column{{Name: "action"}, {Name: "done"}, {Name: "kept"}}, Rows: [][]any{{string(q.Action), len(done.Done), len(done.Kept)}}}
	if more := newIn(done.Done, would.Done); len(more) > 0 {
		result.Notes = []string{"This was not in the list above, and is in what flo did: " + strings.Join(more, ", ") + "."}
	}
	return a.Print(done, result)
}

// newIn names what is in a list, and was not in the one before.
func newIn(now, before []apitypes.Disabled) []string {
	var out []string
	for _, x := range now {
		if !slices.ContainsFunc(before, func(y apitypes.Disabled) bool { return x.Kind == y.Kind && x.Id == y.Id }) {
			out = append(out, x.Kind+" "+x.Name)
		}
	}
	return out
}
