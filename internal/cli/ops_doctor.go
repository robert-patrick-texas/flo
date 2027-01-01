package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/doctor"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/healthcheck"
	"github.com/robert-patrick-texas/flo/internal/safetext"
)

func init() {
	register(groupServer, newDoctor)
	register(groupServer, newCheck)
}

func newDoctor(a *App) *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Look at the whole server, and say what is wrong and what to do",
		Long: "Checks the services, both databases and their nightly updates, the kernel, the secrets, and the way to GitHub. It changes nothing.\n" +
			"Its exit status is 1 when it finds a fault, and 0 when there are only warnings.",
		Example: "  sudo flo doctor\n  sudo flo doctor -o json",
		Args:    cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			if err := a.root("flo doctor"); err != nil {
				return err
			}
			findings := doctor.Open(a.host(), a.ConfigDir).All(c.Context())
			if err := c.Context().Err(); err != nil { // each check after Ctrl-C failed, and says nothing of the server
				return err
			}
			if err := a.Print(findings, findingsTable(findings)); err != nil {
				return err
			}
			for _, f := range findings {
				if f.State == doctor.Fault {
					return ExitError{Code: ExitFailed}
				}
			}
			return nil
		},
	}
}

func findingsTable(findings []doctor.Finding) Table {
	t := Table{Columns: []Column{{Name: "state"}, {Name: "check"}, {Name: "finding"}}}
	count := map[doctor.State]int{}
	for _, f := range findings {
		count[f.State]++
		t.Rows = append(t.Rows, []any{string(f.State), f.Check, f.Text})
	}
	for _, f := range findings {
		if f.Next != "" {
			t.Notes = append(t.Notes, "What to do about "+f.Check+": "+f.Next)
		}
	}
	summary := format.Plural(count[doctor.Fault], "fault") + ", " + format.Plural(count[doctor.Warning], "warning")
	if n := count[doctor.Unknown]; n > 0 {
		summary += ", and " + format.Plural(n, "check") + " that failed"
	}
	t.Notes = append(t.Notes, summary+".")
	return t
}

func newCheck(a *App) *cobra.Command {
	c := &cobra.Command{Use: "check", Short: "Checks for a monitoring system"}
	c.AddCommand(&cobra.Command{
		Use:   "health",
		Short: "One line for Nagios and CheckMK",
		Long: "Prints one line with the worst first, as a Nagios plugin does. It ends with 0 (OK), 1 (WARNING), 2 (CRITICAL) or 3 (UNKNOWN).\n" +
			"Run it each minute, as root.",
		Example: "  sudo flo check health",
		Args:    cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			err := a.root("flo check health")
			if !a.people() {
				err = errors.New("flo check health has one form: leave out --output. For JSON: flo doctor -o json")
			}
			if err != nil {
				fmt.Fprintln(a.Out, "FLO UNKNOWN - "+safetext.Terminal(err.Error())) // the line is what the monitoring system shows
				return ExitError{Code: healthcheck.Unknown}
			}
			line, code := healthcheck.Line(doctor.Open(a.host(), a.ConfigDir).Quick(c.Context()))
			if _, err := fmt.Fprintln(a.Out, safetext.Terminal(line)); err != nil {
				return errors.Join(err, ExitError{Code: healthcheck.Unknown})
			}
			if code == healthcheck.OK {
				return nil
			}
			return ExitError{Code: code}
		},
	})
	return c
}
