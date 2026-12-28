package cli

import (
	"cmp"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/setup"
)

func init() { register(groupServer, newSetup) }

type setupFlags struct {
	yes          bool
	admin        setup.Admin
	passwordFile string
}

func newSetup(a *App) *cobra.Command {
	var f setupFlags
	c := &cobra.Command{
		Use:   "setup",
		Short: "Prepare this server: both databases, the first admin, and the start",
		Long: "Prepares a clean Ubuntu 26.04 for flo, and starts flo. It says what it will do and asks once.\n" +
			"It may run again: it leaves out what is done, and repairs what is missing.",
		Example: "  sudo flo setup\n  sudo flo setup --yes --admin jsmith --name \"Jo Smith\" --password-file /root/password",
		Args:    cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			if err := a.root("flo setup"); err != nil {
				return err
			}
			return a.setup(c, f)
		},
	}
	yesFlag(c, &f.yes)
	c.Flags().StringVar(&f.admin.SignIn, "admin", "", "sign-in `name` of the first admin")
	c.Flags().StringVar(&f.admin.Name, "name", "", "full `name` of the first admin (default: the sign-in name)")
	c.Flags().StringVar(&f.passwordFile, "password-file", "", "`file` that holds only the password of the first admin")
	c.AddCommand(setupDatabase(a), setupFlowRights(a))
	return c
}

func (a *App) setup(c *cobra.Command, f setupFlags) error {
	ctx, h := c.Context(), a.host()
	options, err := a.Config()
	if err != nil {
		return fmt.Errorf("the settings have a mistake. flo config edit corrects it:\n%w", err)
	}
	if err := h.Check(ctx, options); err != nil {
		return fmt.Errorf("this server is not ready for flo:\n%w", err)
	}
	if !f.yes {
		fmt.Fprint(a.Err, setup.Plan+"\n")
		if !a.confirm(ctx, "Go on?") {
			return ExitError{ExitFailed, fmt.Errorf("nothing was changed")}
		}
	}
	if err := h.Prepare(ctx, a.ConfigDir, options); err != nil {
		return err
	}
	if options, err = a.Config(); err != nil { // the port of PostgreSQL may be new
		return err
	}
	changes, _ := h.SQL(ctx, setup.Database, "SELECT count(*) FROM migration") // a new database has no such table yet
	if behind := setup.Behind(changes); behind != "" {
		return errors.New(behind + " " + setup.GoBack)
	}
	done, err := h.Database(ctx, a.ConfigDir, setup.Task{})
	if err != nil {
		return fmt.Errorf("the settings database cannot take the tables of flo: %w", err)
	}
	if done.Admins == 0 {
		if err := a.firstAdmin(c, h, options, &f); err != nil {
			return err
		}
	}
	fmt.Fprintln(a.Err, "  starts flo")
	if err := h.Start(ctx); err != nil {
		return err
	}
	if err := h.Nights(ctx, options); err != nil {
		return fmt.Errorf("flo runs, but the nightly updates have no time yet. Run flo setup again: %w", err)
	}
	return a.Say("flo runs. Next:\n" +
		"  1. sudo flo doctor           checks the whole server\n" +
		"  2. put nginx with TLS before " + options.Text("api.listen") + ": an example is in " + setup.Share + "/flo.conf\n" +
		"  3. sudo flo config edit      puts the networks of your operators in auth.trusted_sources\n" +
		"  4. sign in, import sites and address ranges, and add routers")
}

// firstAdmin asks for what the flags do not say.
func (a *App) firstAdmin(c *cobra.Command, h *setup.Host, options *config.Config, f *setupFlags) (err error) {
	who := f.admin
	if who.SignIn == "" {
		if f.yes {
			return usage("give --admin and --password-file with --yes: there is no admin yet")
		}
		fmt.Fprint(a.Err, "Sign-in name of the first admin: ")
		if who.SignIn, err = a.line(c.Context()); err != nil {
			return err
		}
	}
	if who.Name == "" && !f.yes {
		fmt.Fprint(a.Err, "Full name: ")
		if who.Name, err = a.line(c.Context()); err != nil {
			return err
		}
	}
	who.Name = cmp.Or(who.Name, who.SignIn)
	if f.passwordFile != "" {
		who.Password, err = passwordFrom(f.passwordFile)
	} else {
		who.Password, err = a.newPassword(c.Context(), who.SignIn, options.Int("auth.password_length"))
	}
	if err != nil {
		return err
	}
	if _, err := h.Database(c.Context(), a.ConfigDir, setup.Task{Admin: &who}); err != nil {
		return fmt.Errorf("the first admin cannot be made. Correct it and run flo setup again: %w", err)
	}
	fmt.Fprintf(a.Err, "  made the admin %s\n", who.SignIn)
	return nil
}

// setupFlowRights is for the package of flo: it runs this before the services of a new release start.
func setupFlowRights(a *App) *cobra.Command {
	return &cobra.Command{
		Use: "flow-rights", Hidden: true, Args: cobra.NoArgs,
		Short: "For flo itself: the rights of this release in the flow database",
		RunE: func(c *cobra.Command, _ []string) error {
			if err := a.root("flo setup flow-rights"); err != nil {
				return err
			}
			options, err := a.Config()
			if err != nil {
				return err
			}
			return a.host().FlowRights(c.Context(), options)
		},
	}
}

// setupDatabase does the part that needs the settings database. flo starts it as the user flo-worker, and gives it the task
// as JSON: a password never stands in a command.
func setupDatabase(a *App) *cobra.Command {
	return &cobra.Command{
		Use: "database", Hidden: true, Args: cobra.NoArgs,
		Short: "For flo itself: a task in the settings database",
		RunE: func(c *cobra.Command, _ []string) error {
			var t setup.Task
			if err := json.UnmarshalRead(io.LimitReader(a.In, 1<<16), &t); err != nil {
				return usage("flo setup and flo restore start this command, and nobody else: %w", err)
			}
			options, err := a.Config()
			if err != nil {
				return err
			}
			r, err := setup.Work(c.Context(), options, t)
			if err != nil {
				return err
			}
			return json.MarshalWrite(a.Out, r)
		},
	}
}
