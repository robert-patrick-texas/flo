package cli

import (
	"net/http"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
)

func init() { register(groupDefine, newNames) }

func newNames(a *App) *cobra.Command {
	c := &cobra.Command{Use: "names", Short: "Forget names of hosts that name servers gave",
		Long: "The page Host names lists the names of hosts. Some are given in flo or in a file: flo import hosts. flo looks up the others, and this forgets those."}
	c.AddCommand(namesClear(a))
	return c
}

func namesClear(a *App) *cobra.Command {
	var inside string
	var dry, yes bool
	c := &cobra.Command{
		Use: "clear", Short: "Forget looked-up names, so that flo asks again", Args: cobra.NoArgs,
		Long: "Forget the names that flo looked up: all, or those in a range. flo also forgets which hosts had no name. Only an admin can. Given names stay.\n\n" +
			"With reverse_dns on, flo then asks the name servers again for hosts with traffic, up to 5,000 every ten minutes. It also asks for those that had no name. Until then the pages show their addresses.",
		Example: "  flo names clear --dry-run\n  flo names clear --range 192.0.2.0/24",
		RunE:    func(c *cobra.Command, _ []string) error { return a.clearNames(c, inside, dry, yes) },
	}
	c.Flags().StringVar(&inside, "range", "", "only addresses in this `prefix`, such as 192.0.2.0/24")
	c.Flags().BoolVar(&dry, "dry-run", false, "only show how many names would go")
	yesFlag(c, &yes)
	return c
}

func (a *App) clearNames(c *cobra.Command, inside string, dry, yes bool) error {
	if err := a.canAsk(yes || dry, "--dry-run or "); err != nil {
		return err
	}
	ask := func(path string) (apitypes.HostNamesCleared, error) {
		return do[apitypes.HostNamesCleared](c.Context(), a, http.MethodPost, path, apitypes.HostNameClearing{Range: inside})
	}
	would, err := ask("/host-names/clear?dry_run=true")
	if err != nil {
		return err
	}
	table := func(x apitypes.HostNamesCleared, notes ...string) Table {
		return Table{Columns: []Column{{Name: "names", Title: "LOOKED-UP NAMES", Show: showCount}}, Rows: [][]any{{x.Names}}, Notes: notes}
	}
	if dry {
		return a.Print(would, table(would, "Nothing is changed."))
	}
	if err := a.agree(c.Context(), yes, "Forget "+forgotten(would)+"?"); err != nil {
		return err
	}
	done, err := ask("/host-names/clear")
	if err != nil {
		return err
	}
	if a.people() {
		return a.Say("Gone: " + forgotten(done) + ".")
	}
	return a.Print(done, table(done))
}

// forgotten says what goes. flo-api counts only the names, and with none of them there can still be hosts that flo would not ask about again soon.
func forgotten(x apitypes.HostNamesCleared) string {
	return format.Plural(x.Names, "looked-up name") + `, and each answer "no name"`
}
