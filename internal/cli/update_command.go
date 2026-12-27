package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/signal"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo"
	"github.com/robert-patrick-texas/flo/internal/network"
	"github.com/robert-patrick-texas/flo/internal/safetext"
	"github.com/robert-patrick-texas/flo/internal/update"
)

func init() { register(groupServer, newSelfUpdate) }

type updateFlags struct {
	check, rollback, yes, ifNewer, unattended bool
	version, channel                          string
	files                                     update.Files
}

func newSelfUpdate(a *App) *cobra.Command {
	f := new(updateFlags)
	c := &cobra.Command{
		Use:   "self-update",
		Short: "Install a newer signed release of flo, or go back",
		Long: "flo installs the newest release from GitHub. It checks the signature first, saves the settings and the settings database, and\n" +
			"checks the health of the new version. When something fails, it goes back by itself. Flows are received all the time, and the web\n" +
			"pages are away for about a minute. Run it as root.\n\n" +
			"The options update.* choose the releases: the channel, and a version that flo never goes past.",
		Example: "  sudo flo self-update --check\n" +
			"  sudo flo self-update\n" +
			"  sudo flo self-update --rollback\n" +
			"  sudo flo self-update --file flo_1.2.3_amd64.deb --sums SHA256SUMS --sig SHA256SUMS.sig",
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error { return a.selfUpdate(c.Context(), f) },
	}
	l := c.Flags()
	l.BoolVar(&f.check, "check", false, "only say whether there is a newer release")
	l.BoolVar(&f.rollback, "rollback", false, "go back to the version before, with its settings")
	l.StringVar(&f.version, "version", "", "install this `version`, also an older one")
	l.StringVar(&f.files.Package, "file", "", "install this `package`, without the Internet. It needs --sums and --sig")
	l.StringVar(&f.files.List, "sums", "", "the `file` SHA256SUMS of that release")
	l.StringVar(&f.files.Signature, "sig", "", "the `file` SHA256SUMS.sig of that release")
	l.StringVar(&f.channel, "channel", "", "stable or prerelease, in place of the option update.channel")
	l.BoolVar(&f.yes, "yes", false, "do not ask")
	l.BoolVar(&f.ifNewer, "if-newer", false, "with --version or --file: only when it is newer")
	l.BoolVar(&f.unattended, "unattended", false, "for the daily timer: ask nothing, and leave what needs a person")
	c.AddCommand(upgradeDatabase(a), raiseNumbers(a))
	return c
}

// mistake says what cannot be typed together.
func (f *updateFlags) mistake() error {
	ways := 0
	for _, given := range []bool{f.check, f.rollback, f.version != "", f.files.Package != ""} {
		if given {
			ways++
		}
	}
	switch {
	case ways > 1:
		return usage("give only one of --check, --rollback, --version and --file")
	case (f.files.Package != "") != (f.files.List != "") || (f.files.Package != "") != (f.files.Signature != ""):
		return usage("--file, --sums and --sig go together: the package, and the two files that prove it")
	}
	return nil
}

func (a *App) selfUpdate(ctx context.Context, f *updateFlags) error {
	if err := f.mistake(); err != nil {
		return err
	}
	if a.server != "" {
		return usage("flo self-update works only on the server of flo itself: sign in there, and leave out --server and FLO_SERVER")
	}
	u, q, err := a.updater(ctx, f)
	if err != nil {
		return err
	}
	var out update.Outcome
	switch {
	case f.check:
		out, err = u.Check(ctx, q)
	case !update.Root():
		return errors.New("flo self-update changes the server: run it as root, with sudo")
	default:
		signal.Ignore(syscall.SIGHUP, syscall.SIGPIPE) // the update goes on when the connection to the server breaks
		switch {
		case f.rollback:
			out, err = u.Rollback(ctx)
		case f.files.Package != "":
			out, err = u.InstallFiles(ctx, q, f.files)
		default:
			out, err = u.Update(ctx, q)
		}
	}
	if out.Status != "" {
		if err := a.Print(out, outcomeTable(out)); err != nil {
			return err
		}
	}
	if err == nil && !out.OK() {
		return ExitError{Code: ExitFailed}
	}
	return err
}

// updater reads the options and the flags. A mistake in a settings file does not stop --check: Update itself refuses it.
// Nor does it stop --rollback, which puts the older settings back: perhaps only this release calls it a mistake.
func (a *App) updater(ctx context.Context, f *updateFlags) (*update.Updater, update.Request, error) {
	q := update.Request{Channel: f.channel, IfNewer: f.ifNewer, Unattended: f.unattended}
	c, err := a.Config()
	if err != nil && (c == nil || !f.check && !f.rollback) {
		return nil, q, err
	}
	if err != nil {
		fmt.Fprintln(a.Err, safetext.Terminal("The settings have a mistake: "+err.Error()))
	}
	if q.Channel == "" {
		q.Channel = c.Text("update.channel")
	}
	if q.Channel != "stable" && q.Channel != "prerelease" {
		return nil, q, usage("--channel must be stable or prerelease")
	}
	if hold := c.Text("update.hold_version"); hold != "" {
		v, err := update.ParseVersion(hold)
		if err != nil {
			return nil, q, fmt.Errorf("the option update.hold_version: %w", err)
		}
		q.Hold = &v
	}
	if f.version != "" {
		v, err := update.ParseVersion(f.version)
		if err != nil {
			return nil, q, usage("--version: %w", err)
		}
		q.Version = &v
	}
	client, err := network.Client(c)
	if err != nil && f.rollback { // it needs GitHub only without a package on the disk
		client, err = &http.Client{Transport: noWay{err}}, nil
	}
	if err != nil {
		return nil, q, err
	}
	u, err := update.New(c, a.ConfigDir, flo.Version(), client)
	if err != nil {
		return nil, q, err
	}
	u.Say = func(line string) { fmt.Fprintln(a.Err, safetext.Terminal(line)) }
	u.Confirm = func(question string) (bool, error) {
		if f.yes || f.unattended {
			return true, nil
		}
		return a.ask(ctx, question)
	}
	return u, q, nil
}

// noWay is the way to GitHub when the options network.* have a mistake.
type noWay struct{ why error }

func (n noWay) RoundTrip(*http.Request) (*http.Response, error) { return nil, n.why }

// ask puts a question to the person at the terminal. Without an answer it is no, and so is Ctrl-C.
func (a *App) ask(ctx context.Context, question string) (bool, error) {
	fmt.Fprint(a.Err, safetext.Terminal(question)+" [y/N] ")
	var line string
	var err error
	answered := make(chan struct{})
	go func() {
		line, err = bufio.NewReader(io.LimitReader(a.In, 1000)).ReadString('\n')
		close(answered)
	}()
	select {
	case <-ctx.Done():
	case <-answered:
	}
	if ctx.Err() != nil {
		fmt.Fprintln(a.Err)
		return false, nil
	}
	if errors.Is(err, io.EOF) && line == "" {
		return false, usage("nobody answered. To go on without a question, give --yes")
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes", nil
}

func outcomeTable(out update.Outcome) Table {
	t := Table{
		Columns: []Column{{Name: "status"}, {Name: "from"}, {Name: "to"}},
		Rows:    [][]any{{out.Status, out.From, out.To}},
		Notes:   strings.Split(out.Message, "\n"),
	}
	add := func(title string, lines []string) {
		if len(lines) > 0 {
			t.Notes = append(append(t.Notes, "", title), lines...)
		}
	}
	add("Changes of the settings that are gone:", out.Lost)
	add("Release notes:", strings.FieldsFunc(out.Notes, func(r rune) bool { return r == '\n' }))
	add("New options, with their defaults:", out.NewOptions)
	return t
}
