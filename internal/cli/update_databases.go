package cli

import (
	"context"
	"path/filepath"

	"github.com/jackc/pgx/v5"
	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/migrate"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/numbers"
)

// Two steps of flo self-update that the installed version must do, and not the one that runs the update. It runs them as
// flo-worker, because root has no access to the settings database.

func upgradeDatabase(a *App) *cobra.Command {
	return a.databaseStep("upgrade-database", "Give the settings database the tables of this version", func(ctx context.Context, _ *config.Config, db *pgx.Conn) error {
		_, err := migrate.Postgres(ctx, db, contract.Postgres)
		return err
	})
}

func raiseNumbers(a *App) *cobra.Command {
	return a.databaseStep("raise-numbers", "Move the numbers of the settings database above every one that is in use", func(ctx context.Context, c *config.Config, db *pgx.Conn) error {
		where, err := chdb.OptionsFrom(c, false)
		if err != nil {
			return err
		}
		flows, err := chdb.Open(ctx, where)
		if err != nil {
			return err
		}
		defer flows.Close()
		return numbers.Raise(ctx, db, flows, filepath.Join(c.Text("settings.directory"), model.SettingsFile))
	})
}

func (a *App) databaseStep(name, short string, do func(context.Context, *config.Config, *pgx.Conn) error) *cobra.Command {
	return &cobra.Command{
		Use:    name,
		Short:  short,
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := a.Config()
			if err != nil {
				return err
			}
			db, err := pgx.Connect(cmd.Context(), c.Text("postgres.connection"))
			if err != nil {
				return err
			}
			defer db.Close(cmd.Context())
			return do(cmd.Context(), c, db)
		},
	}
}
