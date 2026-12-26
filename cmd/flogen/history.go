package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/migrate"
	"github.com/robert-patrick-texas/flo/internal/truth"
)

func newHistory() *cobra.Command {
	s, h := new(setup), new(flogen.History)
	db := chdb.Options{}
	c := &cobra.Command{Use: "history <scenario>", Short: "Write days of flows into an empty flow database",
		Long: `Play an hour, and let the flow database repeat it for days: a billion records in minutes, with totals that are known.
For tests of the pages. The database must be empty. The password comes from FLOGEN_PASSWORD.`,
		RunE: func(c *cobra.Command, args []string) error {
			ctx := c.Context()
			db.Password = os.Getenv("FLOGEN_PASSWORD")
			pool, err := chdb.Open(ctx, db)
			if err != nil {
				return err
			}
			defer pool.Close()
			if _, err := migrate.ClickHouse(ctx, pool, contract.ClickHouse); err != nil {
				return err
			}
			if h.Run, err = s.open(args[0]); err != nil {
				return err
			}
			began := time.Now()
			h.Pool, h.To = pool, time.Now().UTC().Truncate(time.Hour)
			t, err := h.Fill(ctx, func(line string) { fmt.Fprintf(c.OutOrStdout(), "%6.1f s  %s\n", time.Since(began).Seconds(), line) })
			if err != nil {
				return err
			}
			if err := truth.Write(filepath.Join(s.out, "truth.json"), t); err != nil {
				return err
			}
			return say(c.OutOrStdout(), t, 0, time.Since(began))
		}}
	s.flags(c)
	c.Flags().IntVar(&h.Days, "days", 10, "how many days, up to this hour")
	c.Flags().Uint64Var(&h.Records, "records", 1_000_000_000, "about how many records in all")
	c.Flags().StringVar(&db.Address, "clickhouse", "127.0.0.1:9000", "host and port of the flow database")
	c.Flags().StringVar(&db.Database, "database", "flo", "its name")
	c.Flags().StringVar(&db.User, "user", "default", "who signs in")
	return c
}
