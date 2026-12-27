package cli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/setup"
)

func init() { register(groupServer, newConfig) }

func newConfig(a *App) *cobra.Command {
	c := &cobra.Command{
		Use:   "config",
		Short: "Edit, check and show the options in /etc/flo",
		PersistentPreRunE: func(*cobra.Command, []string) error {
			return a.here("flo config")
		},
	}
	c.AddCommand(configEdit(a), configValidate(a), configShow(a), configNew(a), configUpgrade(a))
	return c
}

func configValidate(a *App) *cobra.Command {
	return &cobra.Command{
		Use:     "validate",
		Short:   "Check the settings files, as each service does at its start",
		Long:    "Checks config.toml and conf.d/*.toml, and names each mistake with its file and its line. It ends with 1 when there is one.",
		Example: "  sudo flo config validate",
		Args:    cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			c, err := a.readable()
			if err != nil {
				return err
			}
			if err := setup.TrustedProxies(c); err != nil {
				return err
			}
			return a.Say("The settings in " + a.ConfigDir + " are right.")
		},
	}
}

// readable reads the options, and says when the reason is that this person may not.
func (a *App) readable() (*config.Config, error) {
	if _, err := os.ReadDir(a.ConfigDir); err != nil {
		if errors.Is(err, os.ErrPermission) {
			return nil, ExitError{ExitRefused, fmt.Errorf("only root and the services of flo read %s: put sudo before the command", a.ConfigDir)}
		}
		return nil, err
	}
	return a.Config()
}

func configShow(a *App) *cobra.Command {
	changed := false
	c := &cobra.Command{
		Use:     "show-effective [WORD]",
		Short:   "Show what is in force, and where each value comes from",
		Long:    "Shows each option with its value, and the file and the line that it comes from. WORD shows only options that have it in their name.",
		Example: "  sudo flo config show-effective\n  sudo flo config show-effective retention\n  sudo flo config show-effective --changed",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			c, err := a.readable()
			if err != nil {
				return err
			}
			t := Table{Columns: []Column{{Name: "option"}, {Name: "value"}, {Name: "from"}}}
			for _, o := range config.Options() {
				if len(args) == 1 && !strings.Contains(o.Key, args[0]) || changed && c.From(o.Key) == "default" {
					continue
				}
				t.Rows = append(t.Rows, []any{o.Key, valueOf(c, o), c.From(o.Key)})
			}
			return a.Print(objects(t), t)
		},
	}
	c.Flags().BoolVar(&changed, "changed", false, "only those that a file sets")
	return c
}

// valueOf writes a value as it stands in config.toml, without the quotes.
func valueOf(c *config.Config, o config.Option) string {
	switch o.Type {
	case "bool":
		return fmt.Sprint(c.Bool(o.Key))
	case "int":
		return fmt.Sprint(c.Int(o.Key))
	case "size":
		return sizeText(c.Size(o.Key))
	case "duration":
		return durationText(c.Duration(o.Key))
	case "list":
		return strings.Join(c.List(o.Key), ", ")
	}
	return c.Text(o.Key)
}

func sizeText(n int64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	i := 0
	for ; i < len(units)-1 && n > 0 && n%1024 == 0; i++ {
		n /= 1024
	}
	return fmt.Sprintf("%d %s", n, units[i])
}

func durationText(d time.Duration) string {
	for _, u := range []struct {
		size time.Duration
		name string
	}{{24 * time.Hour, "d"}, {time.Hour, "h"}, {time.Minute, "m"}} {
		if d >= u.size && d%u.size == 0 {
			return fmt.Sprintf("%d%s", d/u.size, u.name)
		}
	}
	return fmt.Sprintf("%ds", d/time.Second)
}

// objects gives the rows of a table as JSON has them.
func objects(t Table) []map[string]any {
	out := make([]map[string]any, 0, len(t.Rows))
	for _, row := range t.Rows {
		o := map[string]any{}
		for i, v := range row {
			o[t.Columns[i].Name] = v
		}
		out = append(out, o)
	}
	return out
}

func configNew(a *App) *cobra.Command {
	since := ""
	c := &cobra.Command{
		Use:     "new-options",
		Short:   "List every option, or those that came after a release",
		Long:    "Lists each option with its default and its meaning. An option that no file sets has its default, so nothing must be done after an update.",
		Example: "  flo config new-options\n  flo config new-options --since 1.2.0",
		Args:    cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if since != "" && !setup.Newer(since, "0.0.0") {
				return usage("--since needs a version such as 1.2.0, and not %q", since)
			}
			t := Table{Columns: []Column{{Name: "option"}, {Name: "default"}, {Name: "since"}, {Name: "meaning"}}}
			for _, o := range config.Options() {
				if setup.Newer(o.Since, since) {
					t.Rows = append(t.Rows, []any{o.Key, strings.Trim(fmt.Sprint(o.Default), "[]"), o.Since, o.Description})
				}
			}
			if len(t.Rows) == 0 {
				t.Notes = append(t.Notes, "No option came after "+since+".")
			}
			return a.Print(objects(t), t)
		},
	}
	c.Flags().StringVar(&since, "since", "", "only options that came after this `version`")
	return c
}

func configUpgrade(a *App) *cobra.Command {
	return &cobra.Command{
		Use:     "upgrade",
		Short:   "Give the options in the files the names of this release",
		Long:    "A release may give an option another name. This puts the new name in the files, and keeps each old file with the ending .old.\nThe package does it at each update.",
		Example: "  sudo flo config upgrade",
		Args:    cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if err := a.root("flo config upgrade"); err != nil {
				return err
			}
			did, err := a.host().Upgrade(a.ConfigDir, setup.Renames)
			if err != nil {
				return err
			}
			if len(did) == 0 {
				return a.Say("Nothing to do: the files have the names of this release.")
			}
			return a.Say(strings.Join(did, "\n"))
		},
	}
}

func configEdit(a *App) *cobra.Command {
	return &cobra.Command{
		Use:   "edit [FILE]",
		Short: "Edit a settings file, and save it only without a mistake",
		Long: "Opens config.toml, or conf.d/NAME.toml, in the editor of SUDO_EDITOR, VISUAL or EDITOR, or in that of Ubuntu.\n" +
			"A file with a mistake is never saved: you can go on with it, or drop it. Then flo offers to put the change in force.",
		Example: "  sudo flo config edit\n  sudo flo config edit conf.d/50-site.toml",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			if err := a.root("flo config edit"); err != nil {
				return err
			}
			return a.edit(c, append(args, "config.toml")[0])
		},
	}
}

func (a *App) edit(c *cobra.Command, name string) error {
	path, err := setup.ConfigFile(a.ConfigDir, name)
	if err != nil {
		return usage("%w", err)
	}
	h := a.host()
	before, err := h.Read(path)
	if err != nil {
		return err
	}
	old, _ := a.Config() // with a mistake in it: then all is new
	for text := before; ; {
		if text, err = a.inEditor(text); err != nil {
			return err
		}
		if text == before {
			return a.Say("Nothing was changed.")
		}
		if err = h.Save(a.ConfigDir, name, before, text); err == nil {
			break
		}
		fmt.Fprintf(a.Err, "%v\n\nNot saved.\n", err)
		if !a.confirm("Edit it again? No drops your change.") {
			return ExitError{ExitFailed, errors.New("nothing was saved")}
		}
	}
	return a.putInForce(c, old)
}

// inEditor gives a text back as the person left it.
func (a *App) inEditor(text string) (string, error) {
	f, err := os.CreateTemp("", "flo-*.toml") // only its owner opens it
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(text)
	if err = errors.Join(err, f.Close()); err != nil {
		return "", err
	}
	editor := "editor"
	for _, name := range []string{"EDITOR", "VISUAL", "SUDO_EDITOR"} {
		if e := os.Getenv(name); e != "" {
			editor = e
		}
	}
	words := append(strings.Fields(editor), f.Name())
	cmd := exec.Command(words[0], words[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = a.In, a.Out, a.Err
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("the editor %s failed, so nothing was saved: %w", editor, err)
	}
	data, err := os.ReadFile(f.Name())
	return string(data), err
}

// putInForce tells the services, when the person says yes. old is nil when it could not be read.
func (a *App) putInForce(c *cobra.Command, old *config.Config) error {
	ctx, h := c.Context(), a.host()
	now, err := a.Config()
	if err != nil {
		return err
	}
	if err := setup.TrustedProxies(now); err != nil {
		fmt.Fprintf(a.Err, "WARNING: %v\n", err)
	}
	var waiting []string
	if old != nil {
		waiting = now.Keep(old)
	}
	if now, err = a.Config(); err != nil { // Keep has put the old values back
		return err
	}
	changed, err := h.Sockets(ctx, now)
	if err != nil {
		return err
	}
	action, question := "reload", "Saved. Tell the services now? Nothing stops."
	if changed {
		question = "Saved. Restart the services now? Flows that arrive in the next second or two are lost: they go to other addresses, or to a new buffer."
	} else if len(waiting) > 0 || old == nil {
		action, question = "restart", "Saved. "+strings.Join(waiting, ", ")+" needs a restart. Restart the services now? No flow is lost."
	}
	if !a.confirm(question) {
		return a.Say("Saved, and not in force yet. To put it in force: sudo systemctl " + action + " flod flo-api flo-worker" + map[bool]string{true: "\nFor the new addresses or buffer: sudo systemctl stop flo-listen.socket flod, then sudo systemctl start flo-listen.socket flod"}[changed])
	}
	if changed && h.Active(ctx, "flo-listen.socket") {
		if err := h.RestartSockets(ctx); err != nil {
			return err
		}
	}
	if changed {
		action = "restart"
	}
	for _, unit := range setup.Services {
		if h.Active(ctx, unit) {
			if _, err := h.Run(ctx, "systemctl", action, unit); err != nil {
				return err
			}
		}
	}
	return a.Say("Saved, and in force.")
}
