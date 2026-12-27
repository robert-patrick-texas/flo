package cli

import (
	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo"
)

func init() { register(groupServer, newVersion) }

// newVersion is also the shortest example of a command.
func newVersion(a *App) *cobra.Command {
	return &cobra.Command{
		Use:     "version",
		Short:   "Show the version of this program and of the server",
		Example: "  flo version",
		Args:    cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			v, err := a.serverVersion(c.Context())
			if err != nil {
				return err
			}
			return a.Print(v, Table{
				Columns: []Column{{Name: "program"}, {Name: "server"}, {Name: "time_zone"}},
				Rows:    [][]any{{flo.Version(), v.Version, v.TimeZone}},
			})
		},
	}
}
