// Flogen makes the flows of a made-up network, and writes the totals that flo must show for them.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := root().ExecuteContext(ctx)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "flogen:", err)
		os.Exit(1)
	}
}

func root() *cobra.Command {
	version := false
	c := &cobra.Command{
		Use:   "flogen",
		Short: "Make the flows of a made-up network, and the totals that flo must show for them",
		Long: `flogen plays a scenario from testdata/scenarios: a network, its conversations, and what goes wrong on purpose.
Each command writes a folder with what flo needs to know of the network, and the truth:

  settings.json   the published settings, for flod and the query layer
  *.csv           the same as files for flo import
  as-data.csv     which AS has which addresses
  truth.json      what flo must show`,
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(c *cobra.Command, _ []string) error {
			if version {
				_, err := fmt.Fprintln(c.OutOrStdout(), flo.VersionLine("flogen"))
				return err
			}
			return c.Help()
		},
	}
	c.Flags().BoolVar(&version, "version", false, "print the version")
	c.CompletionOptions.DisableDefaultCmd = true
	c.AddCommand(newFiles(), newSend(), newPcap(), newHistory())
	return c
}
