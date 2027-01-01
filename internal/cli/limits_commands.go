package cli

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

func init() { register(groupDefine, newLimits) }

func newLimits(a *App) *cobra.Command {
	c := &cobra.Command{
		Use:   "limits",
		Short: "The numbers by which flo judges new routers and tunnels",
		Long:  "List the numbers by which flo judges new routers and tunnels, or change one. A change works at once, and counts nothing again.",
	}
	c.AddCommand(limitsList(a), limitsSet(a))
	return c
}

func limitsList(a *App) *cobra.Command {
	return &cobra.Command{
		Use: "list", Short: "List the limits, and the numbers that flo came with", Example: "  flo limits list", Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			l, err := do[apitypes.CheckLimits](c.Context(), a, http.MethodGet, "/check-limits", nil)
			if err != nil {
				return err
			}
			return a.Print(l, limitsTable(l.Items))
		},
	}
}

func limitsTable(items []apitypes.CheckLimit) Table {
	t := Table{Columns: []Column{{Name: "name"}, {Name: "value"}, {Name: "shipped"}, {Name: "low", Title: "FROM"}, {Name: "high", Title: "TO"}, {Name: "unit"}, {Name: "about"}}}
	for _, x := range items {
		t.Rows = append(t.Rows, []any{x.Key, x.Value, x.Shipped, x.Low, x.High, string(x.Unit), x.Name})
	}
	return t
}

func limitsSet(a *App) *cobra.Command {
	return &cobra.Command{
		Use:     "set NAME VALUE [NAME VALUE]...",
		Short:   "Change a limit, or bring back the number that flo came with",
		Long:    "Change one limit or several. The word shipped brings back the number that flo came with. Set a lowest and a highest number together when both move.",
		Example: "  flo limits set bytes-low 85\n  flo limits set esp-low 80 esp-high 95\n  flo limits set bytes-low shipped",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) == 0 || len(args)%2 != 0 {
				return usage("give a name and a number, such as: flo limits set bytes-low 85")
			}
			return nil
		},
		RunE: func(c *cobra.Command, args []string) error {
			var in apitypes.CheckLimitsInput
			for i := 0; i < len(args); i += 2 {
				x := apitypes.CheckLimitInput{Key: args[i]}
				if args[i+1] != "shipped" {
					n, err := strconv.ParseInt(strings.TrimSuffix(args[i+1], "%"), 10, 64)
					if err != nil {
						return usage("%q is not a whole number. Give one, or the word shipped", args[i+1])
					}
					x.Value = &n
				}
				in.Items = append(in.Items, x)
			}
			now, err := do[apitypes.CheckLimits](c.Context(), a, http.MethodGet, "/check-limits", nil)
			if err != nil {
				return err
			}
			l, err := do[apitypes.CheckLimits](c.Context(), a, http.MethodPut, "/check-limits?revision="+strconv.FormatInt(now.Revision, 10), in)
			if err != nil {
				return err
			}
			changed := l.Items[:0:0]
			for _, x := range l.Items {
				for _, want := range in.Items {
					if want.Key == x.Key {
						changed = append(changed, x)
					}
				}
			}
			t := limitsTable(changed)
			t.Notes = []string{"flo judges by it from now on."}
			return a.Print(l, t)
		},
	}
}
