package cli

import (
	"context"
	"net/http"
	"os"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/client"
	"github.com/robert-patrick-texas/flo/internal/tui"
)

func init() { register(groupAsk, newTUI) }

func newTUI(a *App) *cobra.Command {
	return &cobra.Command{
		Use:     "tui",
		Short:   "Look around on a full screen, also over SSH",
		Long:    "Shows the traffic, the routers and the alerts on a full screen, and follows the network as it changes.\nThe key ? shows all keys. The window needs 60 by 16 characters at least.",
		Example: "  flo tui\n  flo tui --server https://flo.example.com --token-file ~/.config/flo-token",
		Args:    cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			if a.format != "" {
				return usage("flo tui has no --output: take flo top or flo status for a script")
			}
			if !isTerminal(a.In) || !isTerminal(a.Out) {
				return usage("flo tui needs a terminal to show and to read keys from\nFor a script, take flo top or flo status")
			}
			o, err := a.tuiOptions(c.Context())
			if err != nil {
				return err
			}
			return tui.Run(c.Context(), o, a.In, a.Out)
		},
	}
}

// tuiOptions asks who is there and which time zone flo has. When flo-api is away, the command says so and no screen opens.
func (a *App) tuiOptions(ctx context.Context) (tui.Options, error) {
	api, err := a.API()
	if err != nil {
		return tui.Options{}, err
	}
	ctx, stop := context.WithTimeout(ctx, client.Quick)
	defer stop()
	o := tui.Options{API: api}
	var v apitypes.Version
	if err := api.Do(ctx, http.MethodGet, "/version", nil, &v); err != nil {
		return o, err
	}
	if err := api.Do(ctx, http.MethodGet, "/session", nil, &o.Me); err != nil {
		return o, err
	}
	o.Demo = v.Demo
	o.Zone, err = time.LoadLocation(v.TimeZone)
	return o, err
}

// isTerminal asks the system. That a file is a device is not enough: /dev/null is one too.
func isTerminal(stream any) bool {
	f, ok := stream.(*os.File)
	return ok && term.IsTerminal(f.Fd())
}
