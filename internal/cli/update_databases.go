package cli

import (
	"path/filepath"

	"github.com/jackc/pgx/v5"
	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/migrate"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/numbers"
)

// Two steps of flo self-update that the installed version must do, and not the one that runs the update. It runs them as
// flo-worker, because root has no access to the settings database.

func upgradeDatabase(a *App) *cobra.Command {
	return &cobra.Command{
		Use:    "upgrade-database",
		Short:  "Give the settings database the tables of this version",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			o, err := a.Config()
			if err != nil {
				return err
			}
			db, err := pgx.Connect(c.Context(), o.Text("postgres.connection"))
			if err != nil {
				return err
			}
			defer db.Close(c.Context())
			_, err = migrate.Postgres(c.Context(), db, contract.Postgres)
			return err
		},
	}
}

func raiseNumbers(a *App) *cobra.Command {
	return &cobra.Command{
		Use:    "raise-numbers",
		Short:  "Move the numbers of the settings database above every one that is in use",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			o, err := a.Config()
			if err != nil {
				return err
			}
			db, err := pgx.Connect(c.Context(), o.Text("postgres.connection"))
			if err != nil {
				return err
			}
			defer db.Close(c.Context())
			where, err := chdb.OptionsFrom(o, false)
			if err != nil {
				return err
			}
			flows, err := chdb.Open(c.Context(), where)
			if err != nil {
				return err
			}
			defer flows.Close()
			return numbers.Raise(c.Context(), db, flows, filepath.Join(o.Text("settings.directory"), model.SettingsFile))
		},
	}
}
