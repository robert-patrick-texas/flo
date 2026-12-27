package cli

import (
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/backup"
)

func init() {
	register(groupServer, newBackup)
	register(groupServer, newRestore)
}

func newBackup(a *App) *cobra.Command {
	keep := 14
	c := &cobra.Command{
		Use:   "backup [FOLDER]",
		Short: "Save the settings, the accounts and the keys in one file",
		Long: "Saves the settings database, the files of /etc/flo with the passwords and keys, and the published settings.\n" +
			"Flow records are not in it. The file holds secrets: only root can read it. Copy it to another server.\n" +
			"FOLDER is " + backup.Directory + " when you name none. flo keeps the newest files of this server there and removes older ones.",
		Example: "  sudo flo backup\n  sudo flo backup /mnt/backup --keep 30",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			if err := a.root("flo backup"); err != nil {
				return err
			}
			if keep < 1 {
				return usage("--keep is 1 or more")
			}
			options, err := a.Config()
			if err != nil {
				return err
			}
			into := append(args, backup.Directory)[0]
			path, err := backup.Create(c.Context(), a.host(), a.ConfigDir, options, into, backup.Asked)
			if err != nil {
				return err
			}
			if _, err := backup.Prune(path, backup.Asked, keep); err != nil {
				return fmt.Errorf("%s was saved, but the older ones cannot be removed: %w", path, err)
			}
			t := Table{Columns: []Column{{Name: "file"}}, Rows: [][]any{{path}}, Notes: []string{"It holds passwords and keys. Copy it to another server, and keep it safe there."}}
			return a.Print(map[string]string{"file": path}, t)
		},
	}
	c.Flags().IntVar(&keep, "keep", keep, "`number` of backups that stay in the folder")
	return c
}

func newRestore(a *App) *cobra.Command {
	yes := false
	c := &cobra.Command{
		Use:   "restore FILE",
		Short: "Put a backup back",
		Long: "Puts the settings database, the files of /etc/flo and the keys of a backup in place of those that are there.\n" +
			"What people changed since the backup is lost, so flo saves the state of now first, for the way back.\n" +
			"The collector goes on, and stored flows stay. All people must sign in again, and a token that was ended stays ended.\n" +
			"On a new server, run flo setup first.",
		Example: "  sudo flo restore " + backup.Directory + "/flo-SERVER-20260102T030405Z.tar.gz",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 1 {
				return usage("name one backup: ls %s shows them", backup.Directory)
			}
			return nil
		},
		RunE: func(c *cobra.Command, args []string) error {
			if err := a.root("flo restore"); err != nil {
				return err
			}
			if !yes && !a.confirm(c.Context(), "This takes the place of all settings and accounts. The state of now is saved first. Go on?") {
				return ExitError{ExitFailed, errors.New("nothing was changed")}
			}
			m, saved, err := backup.Restore(c.Context(), a.host(), a.ConfigDir, args[0])
			if err != nil && saved != "" {
				return fmt.Errorf("%w\nThe state before is in %s: flo restore takes it back, and starts what ran", err, saved)
			}
			if err != nil {
				return err
			}
			return a.Say(fmt.Sprintf("The settings of %s are back, from flo %s on %s.\nEverybody must sign in again. The state before is in %s.", m.At.Format(time.RFC3339), m.Version, m.Server, saved))
		},
	}
	yesFlag(c, &yes)
	return c
}
