package cli

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
)

func init() { register(groupDefine, newUser) }

var roles = []string{"read-only", "operator", "admin"}

func newUser(a *App) *cobra.Command {
	c := &cobra.Command{
		Use:   "user",
		Short: "Accounts of people, and tokens of programs",
		Long: "Add, change and delete accounts. Only an admin can. flo makes each new password itself and shows it once, so none stands in the history of a shell.\n" +
			"Roles: read-only sees the traffic. operator also changes labels, groups, tags, dashboards and alerts. admin does everything.",
	}
	c.AddCommand(userList(a), userAdd(a), userPassword(a), userRole(a), userEnabled(a, true), userEnabled(a, false), userDelete(a), newTokens(a))
	return c
}

func (a *App) account(ctx context.Context, signIn string) (apitypes.Account, error) {
	return byName(ctx, a, "/accounts", url.Values{"state": {"all"}}, "account", signIn, func(x apitypes.Account) []string { return []string{x.SignIn} })
}

func accountPath(id int64) string { return "/accounts/" + strconv.FormatInt(id, 10) }

func (a *App) accountTable(all []apitypes.Account, notes ...string) Table {
	t := Table{Columns: []Column{{Name: "sign_in"}, {Name: "name"}, {Name: "role"}, {Name: "enabled", Show: showYesNo}, {Name: "last_sign_in", Show: showTime(a.tz)}, {Name: "sessions"}, {Name: "tokens"}, {Name: "id", Data: true}}, Notes: notes}
	for _, x := range all {
		t.Rows = append(t.Rows, []any{x.SignIn, x.Name, string(x.Role), x.Enabled, moment(x.LastSignIn), x.Sessions, x.Tokens, x.Id})
	}
	return t
}

func userList(a *App) *cobra.Command {
	return &cobra.Command{
		Use: "list", Short: "List the accounts", Example: "  flo user list", Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			if _, err := a.zone(c.Context()); err != nil {
				return err
			}
			all, err := pages[apitypes.Account](c.Context(), a, "/accounts", url.Values{"state": {"all"}}, everything)
			if err != nil {
				return err
			}
			return a.Print(all, a.accountTable(all.Items))
		},
	}
}

func userAdd(a *App) *cobra.Command {
	var name string
	role := "read-only"
	c := &cobra.Command{
		Use: "add SIGN-IN", Short: "Add an account, with a first password", Example: "  flo user add example-operator --name \"Example Operator\" --role operator", Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			if name == "" {
				return usage("give --name: the name that others see")
			}
			x, err := do[apitypes.Account](c.Context(), a, http.MethodPost, "/accounts", apitypes.AccountInput{SignIn: args[0], Name: name, Role: apitypes.AccountRole(role), Enabled: true})
			if err != nil {
				return err
			}
			if err := a.passwordFor(c, x); err != nil {
				return fmt.Errorf("the account %s is there, but nobody can sign in with it yet. Try again: flo user password %s\n%w", x.SignIn, x.SignIn, err)
			}
			return nil
		},
	}
	c.Flags().StringVar(&name, "name", "", "`name` that others see")
	oneOf(c, &role, "role", "the `role` of the person (default read-only)", roles...)
	return c
}

func userPassword(a *App) *cobra.Command {
	return &cobra.Command{
		Use: "password SIGN-IN", Short: "Give an account a new password", Long: "Make a new password for an account, and end its sessions. The person must choose another one at the next sign-in.",
		Example: "  flo user password example-operator", Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			x, err := a.account(c.Context(), args[0])
			if err != nil {
				return err
			}
			return a.passwordFor(c, x)
		},
	}
}

// passwordFor makes a password, stores it and prints it. It is on no command line and in no log.
func (a *App) passwordFor(c *cobra.Command, x apitypes.Account) error {
	password := rand.Text()
	if err := send(c.Context(), a, http.MethodPut, accountPath(x.Id)+"/password", apitypes.NewPassword{Password: password, MustChange: true}); err != nil {
		return err
	}
	return a.Print(map[string]string{"sign_in": x.SignIn, "password": password}, Table{Columns: []Column{{Name: "sign_in"}, {Name: "password"}}, Rows: [][]any{{x.SignIn, password}},
		Notes: []string{"flo shows this password only now. The person must choose another one at the next sign-in."}})
}

// change saves an account with one thing changed.
func (a *App) change(c *cobra.Command, signIn string, edit func(*apitypes.AccountInput)) error {
	x, err := a.account(c.Context(), signIn)
	if err != nil {
		return err
	}
	if _, err := a.zone(c.Context()); err != nil {
		return err
	}
	in := apitypes.AccountInput{SignIn: x.SignIn, Name: x.Name, Role: x.Role, Enabled: x.Enabled}
	edit(&in)
	x, err = do[apitypes.Account](c.Context(), a, http.MethodPut, accountPath(x.Id)+"?revision="+strconv.FormatInt(x.Revision, 10), in)
	if err != nil {
		return err
	}
	return a.Print(x, a.accountTable([]apitypes.Account{x}))
}

func userRole(a *App) *cobra.Command {
	return &cobra.Command{
		Use: "role SIGN-IN ROLE", Short: "Give an account another role", Example: "  flo user role example-operator admin", Args: cobra.ExactArgs(2),
		ValidArgsFunction: func(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
			if len(args) != 1 { // the first one is a sign-in name
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			return roles, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(c *cobra.Command, args []string) error {
			role := apitypes.AccountRole(args[1])
			if !role.Valid() {
				return usage("the role is read-only, operator or admin")
			}
			return a.change(c, args[0], func(in *apitypes.AccountInput) { in.Role = role })
		},
	}
}

func userEnabled(a *App, enabled bool) *cobra.Command {
	word, short := "disable", "Stop an account from signing in, and keep it"
	if enabled {
		word, short = "enable", "Let a disabled account sign in again"
	}
	return &cobra.Command{
		Use: word + " SIGN-IN", Short: short, Example: "  flo user " + word + " example-operator", Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			return a.change(c, args[0], func(in *apitypes.AccountInput) { in.Enabled = enabled })
		},
	}
}

func userDelete(a *App) *cobra.Command {
	var yes bool
	c := &cobra.Command{
		Use: "delete SIGN-IN", Short: "Delete an account for good", Long: "Delete an account for good. Its tokens work on: end them with flo user token end. To stop an account and keep it, use flo user disable.",
		Example: "  flo user delete example-operator", Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			if err := a.canAsk(yes, ""); err != nil {
				return err
			}
			x, err := a.account(c.Context(), args[0])
			if err != nil {
				return err
			}
			if err := a.agree(c.Context(), yes, fmt.Sprintf("Delete the account %s (%s) for good?", x.SignIn, x.Name)); err != nil {
				return err
			}
			if err := send(c.Context(), a, http.MethodDelete, accountPath(x.Id)+"?revision="+strconv.FormatInt(x.Revision, 10), nil); err != nil {
				return err
			}
			said := "The account " + x.SignIn + " is deleted."
			if x.Tokens > 0 {
				said += " " + format.Plural(x.Tokens, "token") + " that it made still work: flo user token list"
			}
			return a.Say(said)
		},
	}
	c.Flags().BoolVar(&yes, "yes", false, "do not ask")
	return c
}
