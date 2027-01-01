// Package cli is the program flo. This file and print.go are the frame. Each command has a file of its
// own, which adds itself in its init function:
//
//	func init() { register(groupAsk, newTop) }
//
// A command asks the API through App.API, prints through App.Print, and returns its error. It never ends
// the program and never reads os.Stdout, so a test can run it.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/client"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/safetext"
)

// Exit codes. Scripts depend on them: they never change. `flo check health` has the codes of Nagios.
const (
	ExitOK      = 0
	ExitFailed  = 1
	ExitUsage   = 2 // the command was typed wrong
	ExitRefused = 3 // the role is not enough, or nobody is signed in
	ExitAway    = 4 // flo-api does not answer
)

// ExitError ends the program with a code of its own. Err may be nil when the output says it all.
type ExitError struct {
	Code int
	Err  error
}

func (e ExitError) Error() string {
	if e.Err == nil {
		return ""
	}
	return e.Err.Error()
}
func (e ExitError) Unwrap() error { return e.Err }

// The groups of the help page.
const (
	groupAsk    = "ask"
	groupDefine = "define"
	groupServer = "server"
)

var groups = []*cobra.Group{{ID: groupAsk, Title: "Ask about flows:"}, {ID: groupDefine, Title: "Define and import:"}, {ID: groupServer, Title: "Run the server:"}}

type maker struct {
	group string
	make  func(*App) *cobra.Command
}

var makers []maker

func register(group string, make func(*App) *cobra.Command) {
	makers = append(makers, maker{group, make})
}

// App is what each command gets.
type App struct {
	In       io.Reader
	Out, Err io.Writer

	ConfigDir string
	format    string
	server    string
	tokenFile string
	api       *client.Client
	tz        *time.Location   // zone reads it once
	now       func() time.Time // nil: the clock of this computer
}

func (a *App) clock() time.Time {
	if a.now == nil {
		return time.Now()
	}
	return a.now()
}

// Config reads the options of this server, and says when the reason is that this person may not.
func (a *App) Config() (*config.Config, error) {
	c, err := config.Load(a.ConfigDir)
	if errors.Is(err, os.ErrPermission) {
		return nil, ExitError{ExitRefused, fmt.Errorf("only root and the services of flo read %s: put sudo before the command", a.ConfigDir)}
	}
	return c, err
}

// API gives the client: the server of --server or FLO_SERVER with the token in a file, else the socket of
// this server.
func (a *App) API() (*client.Client, error) {
	if a.api != nil {
		return a.api, nil
	}
	if a.server == "" {
		c, err := a.Config()
		if err != nil {
			return nil, err
		}
		a.api = client.Socket(c.Text("api.socket"))
		return a.api, nil
	}
	if a.tokenFile == "" {
		return nil, usage("give --token-file or FLO_TOKEN_FILE with --server: a file that holds only a service token")
	}
	if err := safeServer(a.server); err != nil {
		return nil, err
	}
	token, err := readAtMost(a.tokenFile, maxToken)
	switch {
	case err != nil:
		return nil, err
	case len(token) > maxToken:
		return nil, fmt.Errorf("%s holds more than a token: name the file that flo user token add wrote", a.tokenFile)
	}
	a.api = client.Server(a.server, strings.TrimSpace(string(token)))
	return a.api, nil
}

// maxToken is more than any token has.
const maxToken = 4096

// readAtMost reads a file up to a limit. One byte more than most says that the file is larger.
func readAtMost(file string, most int64) ([]byte, error) {
	in, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	return io.ReadAll(io.LimitReader(in, most+1))
}

// safeServer refuses an address that would send the token over the network for everyone on the way to read, and one with a
// password, which errors would show.
func safeServer(server string) error {
	u, err := url.Parse(server)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return usage("give --server a whole address, such as https://flo.example.com")
	}
	if u.User != nil {
		return usage("leave the name and the password out of the address of --server: flo signs in with the token alone")
	}
	a, _ := netip.ParseAddr(u.Hostname()) // a name gives no address, and that is not this computer
	if u.Scheme == "http" && u.Hostname() != "localhost" && !a.IsLoopback() {
		return usage("over http, everyone on the way can read your token: give --server an address that begins with https://")
	}
	return nil
}

func usage(format string, args ...any) error {
	return ExitError{ExitUsage, fmt.Errorf(format, args...)}
}

// durationOf reads the value of an option that is a time, in the form of config.toml: 90s, 15m, 12h or 30d.
func durationOf(d *time.Duration) func(string) error {
	return func(s string) (err error) {
		*d, err = config.ParseDuration(s)
		return err
	}
}

// New makes the whole command line.
func New(a *App) *cobra.Command {
	root := &cobra.Command{
		Use:   "flo",
		Short: "See what uses the network",
		Long: "flo shows which hosts, sites and applications use the network.\n\nOn the server of flo, run it as root. From elsewhere, give --server and --token-file.\n\n" +
			"It ends with one of these numbers:\n  0  all went well\n  1  something failed\n  2  the command was typed wrong\n  3  your role is not enough\n  4  flo-api does not answer",
		Example:       "  flo status\n  flo top apps --site S01 --last 1h",
		Version:       flo.VersionLine("flo"),
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	root.SetVersionTemplate("{{.Version}}\n")
	root.SetIn(a.In)
	root.SetOut(a.Out)
	root.SetErr(a.Err)
	root.SetFlagErrorFunc(func(c *cobra.Command, err error) error {
		return usage("%w\nTo see how: %s --help", err, c.CommandPath())
	})
	f := root.PersistentFlags()
	f.FuncP("output", "o", "`form` of the output: table, json, jsonl or csv (default table)", a.setFormat)
	f.StringVar(&a.server, "server", os.Getenv("FLO_SERVER"), "URL of another server (FLO_SERVER)")
	f.StringVar(&a.tokenFile, "token-file", os.Getenv("FLO_TOKEN_FILE"), "file with a service token (FLO_TOKEN_FILE)")
	f.StringVar(&a.ConfigDir, "config", config.Directory, "folder of config.toml")
	root.AddGroup(groups...)
	for _, m := range makers {
		c := m.make(a)
		c.GroupID = m.group
		root.AddCommand(c)
	}
	root.InitDefaultCompletionCmd()
	for _, c := range root.Commands() {
		needCommand(c)
		strict(c)
	}
	return root
}

// Main runs one command and gives the exit code.
func Main(args []string, in io.Reader, out, errOut io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	defer context.AfterFunc(ctx, stop)() // a second Ctrl-C ends the program at once
	return Run(ctx, &App{In: in, Out: out, Err: errOut}, args)
}

// Run is Main for a test, which can give an App with a client of its own.
func Run(ctx context.Context, a *App, args []string) int {
	root := New(a)
	root.SetArgs(args)
	err := root.ExecuteContext(ctx)
	if err == nil {
		return ExitOK
	}
	if err.Error() == context.Canceled.Error() {
		err = errors.New("stopped before the end")
	}
	if text := err.Error(); text != "" {
		fmt.Fprintln(a.Err, "flo: "+safetext.Terminal(text))
	}
	return exitCode(err)
}

func exitCode(err error) int {
	var exit ExitError
	var problem apitypes.Problem
	switch {
	case errors.As(err, &exit):
		return exit.Code
	case errors.As(err, &problem) && (problem.Status == 401 || problem.Status == 403):
		return ExitRefused
	case errors.Is(err, client.ErrAway):
		return ExitAway
	case strings.HasPrefix(err.Error(), "unknown command"):
		return ExitUsage
	}
	return ExitFailed
}
