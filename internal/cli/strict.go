package cli

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// strict makes a command refuse what was typed wrong before it asks anything. It ends then with ExitUsage.
func strict(c *cobra.Command) {
	for _, sub := range c.Commands() {
		strict(sub)
	}
	ofFiles := slices.ContainsFunc([]string{"FILE", "FOLDER", "CONFIG"}, func(word string) bool { return strings.Contains(c.Use, word) })
	if c.ValidArgsFunction == nil && len(c.ValidArgs) == 0 && !ofFiles {
		c.ValidArgsFunction = cobra.NoFileCompletions // else the TAB key offers the files of the folder
	}
	check := c.Args
	c.Args = func(c *cobra.Command, args []string) error {
		if err := noEmptyOption(c); err != nil {
			return err
		}
		if check == nil {
			return nil
		}
		err := check(c, args)
		switch {
		case err == nil:
			return nil
		case strings.Contains(err.Error(), "arg(s)"): // cobra counts, and does not say what is missing
			return usage("type it in this form: %s\nTo see more: %s --help", c.UseLine(), c.CommandPath())
		}
		return usage("%w\nTo see how: %s --help", err, c.CommandPath())
	}
}

// noEmptyOption refuses an option that is given and empty, as a script does with a variable that is not set. Left out without a
// word, it would make the answer, or the delete, about more than was meant. The options with a form of their own refuse it too.
func noEmptyOption(c *cobra.Command) (err error) {
	c.Flags().Visit(func(f *pflag.Flag) {
		if err == nil && f.Value.Type() == "string" && strings.TrimSpace(f.Value.String()) == "" {
			err = usage("--%s has no value. Give one, or leave the option out", f.Name)
		}
	})
	return err
}

// needCommand makes a command that only holds others refuse a name that it does not have, and no name at all. cobra alone
// shows the help and ends with 0, so a script would go on as if the work were done.
func needCommand(c *cobra.Command) {
	for _, sub := range c.Commands() {
		needCommand(sub)
	}
	if c.HasSubCommands() && !c.Runnable() {
		c.Args = cobra.NoArgs
		c.DisableFlagsInUseLine = true
		c.RunE = func(c *cobra.Command, _ []string) error {
			return usage("%s needs one of its commands\nTo see them: %[1]s --help", c.CommandPath())
		}
	}
}
