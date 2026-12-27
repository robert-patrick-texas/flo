package cli

import (
	"net/http"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

func routersAccept(a *App) *cobra.Command {
	var name, site, position string
	c := &cobra.Command{
		Use:     "accept ADDRESS",
		Short:   "Take a sender that waits as a router",
		Long:    "Register the address as a router. Its flows count from now on, and not the ones before.",
		Example: "  flo routers list --waiting\n  flo routers accept 192.0.2.77 --name s02-wan-r01 --site S02 --position site-edge",
		Args:    cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			if name == "" || site == "" {
				return usage("give --name and --site")
			}
			s, err := a.site(c.Context(), site)
			if err != nil {
				return err
			}
			r, err := do[apitypes.Router](c.Context(), a, http.MethodPost, "/senders/accept", apitypes.AcceptSender{Address: args[0], Name: name, SiteId: s.Id, Position: position})
			if err != nil {
				return err
			}
			return a.Print(r, Table{Columns: []Column{{Name: "router"}, {Name: "site"}, {Name: "address"}}, Rows: [][]any{{r.Name, r.Site.Name, r.Address}},
				Notes: []string{"It is a router of flo now. Next, look at the roles of its interfaces: flo routers interfaces " + r.Name}})
		},
	}
	c.Flags().StringVar(&name, "name", "", "`name` of the router")
	c.Flags().StringVar(&site, "site", "", "its `site`, by code")
	_ = c.RegisterFlagCompletionFunc("site", suggestions(a, "site")) // it fails only for a name that is no flag
	oneOf(c, &position, "position", "its `position` in the network", "site-core", "site-edge", "hub", "cloud-edge", "inside", "internet-edge")
	return c
}

func routersIgnore(a *App) *cobra.Command {
	var undo bool
	c := &cobra.Command{
		Use: "ignore ADDRESS", Short: "Leave a sender out of the list of those that wait", Example: "  flo routers ignore 192.0.2.77\n  flo routers ignore 192.0.2.77 --undo", Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			if err := send(c.Context(), a, http.MethodPost, "/senders/ignore", apitypes.SenderAddress{Address: args[0], Ignored: !undo}); err != nil {
				return err
			}
			if undo {
				return a.Say(args[0] + " is in the list of senders that wait again.")
			}
			return a.Say(args[0] + " is ignored. flo drops its flows, as before.")
		},
	}
	c.Flags().BoolVar(&undo, "undo", false, "take it back into the list")
	return c
}

func routersDiscover(a *App) *cobra.Command {
	return &cobra.Command{
		Use:               "discover ROUTER...",
		Short:             "Ask routers for their interfaces now",
		Long:              "Ask the routers for the names and numbers of their interfaces by SNMP. flo does it each day by itself.",
		Example:           "  flo routers discover s01-wan-r01 s02-wan-r01",
		Args:              cobra.MinimumNArgs(1),
		ValidArgsFunction: suggestions(a, "router"),
		RunE: func(c *cobra.Command, args []string) error {
			var q apitypes.Discover
			for _, name := range args {
				r, err := a.router(c.Context(), name)
				if err != nil {
					return err
				}
				q.Routers = append(q.Routers, r.Id)
			}
			ref, err := do[apitypes.JobRef](c.Context(), a, http.MethodPost, "/routers/discover", q)
			if err != nil {
				return err
			}
			return a.finish(c.Context(), ref)
		},
	}
}
