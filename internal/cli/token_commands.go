package cli

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

func newTokens(a *App) *cobra.Command {
	c := &cobra.Command{Use: "token", Short: "Tokens for programs, and for flo on another computer",
		Long: "A token lets a program ask flo-api, or flo on another computer with --server and --token-file."}
	c.AddCommand(tokenList(a), tokenAdd(a), tokenEnd(a))
	return c
}

func (a *App) tokens(c *cobra.Command) (apitypes.TokenList, error) {
	if _, err := a.zone(c.Context()); err != nil {
		return apitypes.TokenList{}, err
	}
	return do[apitypes.TokenList](c.Context(), a, http.MethodGet, "/tokens", nil)
}

func tokenList(a *App) *cobra.Command {
	return &cobra.Command{
		Use: "list", Short: "List the tokens", Example: "  flo user token list", Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			all, err := a.tokens(c)
			if err != nil {
				return err
			}
			at := showTime(a.tz)
			t := Table{Columns: []Column{{Name: "token"}, {Name: "name"}, {Name: "kind"}, {Name: "role"}, {Name: "made_by"}, {Name: "last_used", Show: at}, {Name: "expires", Show: at}}}
			for _, x := range all.Items {
				t.Rows = append(t.Rows, []any{x.Id, x.Name, string(x.Kind), string(x.Role), x.CreatedBy, moment(x.LastUsedAt), x.ExpiresAt})
			}
			return a.Print(all, t)
		},
	}
}

func tokenAdd(a *App) *cobra.Command {
	var file string
	var lasts int
	role := "read-only"
	c := &cobra.Command{
		Use: "add NAME", Short: "Make a token, and write it to a new file", Long: "Make a service token, and write it to a new file that only you can read. flo shows no token on the screen.",
		Example: "  flo user token add \"Report script\" --file report.token --days 90\n  flo status --server https://flo.example.com --token-file report.token", Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			if file == "" {
				return usage("give --file: a new file for the token")
			}
			out, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
			if err != nil {
				return fmt.Errorf("the token needs a new file: %w", err)
			}
			made, err := do[apitypes.NewToken](c.Context(), a, http.MethodPost, "/tokens", apitypes.TokenInput{Kind: apitypes.TokenInputKindService, Name: args[0], Role: apitypes.AccountRole(role), Days: int64(lasts)})
			if err != nil {
				return errors.Join(err, out.Close(), os.Remove(file)) // this program made it a moment ago
			}
			_, err = out.WriteString(made.Secret + "\n")
			if err := errors.Join(err, out.Close()); err != nil {
				return fmt.Errorf("the token %d is made, and could not be written. End it: flo user token end %d\n%w", made.Token.Id, made.Token.Id, err)
			}
			return a.Say(fmt.Sprintf("The token %d is in %s. It ends on %s.", made.Token.Id, file, made.Token.ExpiresAt.UTC().Format("2006-01-02")))
		},
	}
	c.Flags().StringVar(&file, "file", "", "new `file` for the token")
	atMost(c, &lasts, "days", "days until it ends", 30, 365)
	oneOf(c, &role, "role", "what the token may do (default read-only)", "read-only", "operator", "admin")
	return c
}

func tokenEnd(a *App) *cobra.Command {
	return &cobra.Command{
		Use: "end NUMBER", Short: "End a token now", Example: "  flo user token list\n  flo user token end 7", Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			id, err := numberOf(args[0], "a token", "flo user token list")
			if err != nil {
				return err
			}
			all, err := a.tokens(c)
			if err != nil {
				return err
			}
			i := slices.IndexFunc(all.Items, func(x apitypes.Token) bool { return x.Id == id })
			if i < 0 {
				return usage("there is no token %d", id)
			}
			if err := send(c.Context(), a, http.MethodDelete, "/tokens/"+strconv.FormatInt(id, 10), nil); err != nil {
				return err
			}
			return a.Say(fmt.Sprintf("The token %d (%s) has ended.", id, all.Items[i].Name))
		},
	}
}
