package cli

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
)

// checkNames are the checks in the order of the page First week.
var checkNames = map[apitypes.RouterCheckId]string{"sends": "Sends", "fields": "Fields", "timeouts": "Timeouts", "clock": "Clock", "loss": "Loss", "roles": "Roles and direction", "counted-once": "Counted once", "bytes": "Bytes"}

var checkStates = map[apitypes.RouterCheckState]string{"good": "Good", "fix": "Fix", "unknown": "Not known"}

func routersCheck(a *App) *cobra.Command {
	var all bool
	c := &cobra.Command{
		Use:   "check [ROUTER]",
		Short: "Check whether each new router is measured right",
		Long: "Check each new router, as the page First week does: Good, Fix or Not known. A router leaves the list after its first days, once nothing is to fix.\n" +
			"With a name, check only that router, and print what to type on it. Its exit status is 1 when something says Fix, so a script can wait for it.",
		Example: "  flo routers check\n  flo routers check s01-wan-r01\n  flo routers check --all -o csv",
		Args:    cobra.MaximumNArgs(1), ValidArgsFunction: suggestions(a, "router"),
		RunE: func(c *cobra.Command, args []string) error {
			q := url.Values{}
			if all {
				q.Set("all", "true")
			}
			if len(args) > 0 {
				if all {
					return usage("--all goes with no router")
				}
				r, err := a.router(c.Context(), args[0])
				if err != nil {
					return err
				}
				q.Set("router", strconv.FormatInt(r.Id, 10))
			}
			found, err := do[apitypes.RouterChecksList](c.Context(), a, http.MethodGet, "/routers/checks?"+q.Encode(), nil)
			if err != nil {
				return err
			}
			if err := a.Print(found, checksTable(found, len(args) > 0, a.people())); err != nil {
				return err
			}
			if found.Fix > 0 {
				return ExitError{Code: ExitFailed}
			}
			return nil
		},
	}
	c.Flags().BoolVar(&all, "all", false, "every router, and not only the new ones")
	return c
}

// checksTable has a row for each check. For people a list of several routers has only what is not good: a page of rows that say Good hides the rest.
func checksTable(found apitypes.RouterChecksList, one, people bool) Table {
	t := Table{Columns: []Column{{Name: "router"}, {Name: "site"}, {Name: "day"}, {Name: "check"}, {Name: "state"}, {Name: "text", Title: "WHAT FLO SEES"}, {Name: "next", Data: true}, {Name: "router_id", Data: true}}}
	var notes []string
	for _, r := range found.Items {
		short, before := people && !one, len(t.Rows)
		for _, x := range r.Checks {
			if short && x.State == "good" {
				continue
			}
			t.Rows = append(t.Rows, []any{r.Router.Name, r.Site.Name, r.Day, checkNames[x.Id], checkStates[x.State], x.Text, x.Next, r.Router.Id})
			if one && x.State != "good" && x.Next != "" {
				notes = append(notes, checkNames[x.Id]+": "+x.Next)
				if x.Lines != (apitypes.RouterLines{}) {
					notes = append(notes, "On Cisco IOS XE:\n"+indented(x.Lines.IosXe), "On Junos:\n"+indented(x.Lines.Junos))
				}
			}
		}
		if short && len(t.Rows) == before {
			t.Rows = append(t.Rows, []any{r.Router.Name, r.Site.Name, r.Day, "All", checkStates["good"], "", "", r.Router.Id})
		}
	}
	switch {
	case len(found.Items) == 0:
		notes = append(notes, "No new router. When one sends, it shows here. To see the older ones: flo routers check --all")
	case found.Fix == 0:
		notes = append(notes, "Nothing to fix.")
	case !one:
		need := " need a fix."
		if found.Fix == 1 {
			need = " needs a fix."
		}
		notes = append(notes, format.Count(float64(found.Fix))+" of "+format.Plural(found.Total, "router")+need+" To see what to do: flo routers check ROUTER")
	}
	t.Notes = notes
	return t
}

func indented(lines string) string { return "  " + strings.ReplaceAll(lines, "\n", "\n  ") }
