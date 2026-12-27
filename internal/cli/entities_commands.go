package cli

import (
	"cmp"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
)

func init() { register(groupAsk, newServer) }

func newServer(a *App) *cobra.Command {
	var p period
	by := "sites"
	c := &cobra.Command{
		Use:   "server ADDRESS",
		Short: "Say who uses a server, and what an outage would touch",
		Long: "Show who uses a server, from which sites, what it offers, and which other servers it needs. A client is the end that started the conversation.\n" +
			"The page Server has the same numbers.",
		Example: "  flo server 198.18.200.5\n  flo server 198.18.200.5 --list needs --period yesterday\n  flo server 198.18.200.5 --list services -o csv",
		Args:    cobra.ExactArgs(1),
	}
	p.flags(c, "24h")
	oneOf(c, &by, "list", "what to `list` (default sites): who uses it by site, the services that it offers, or the servers that it needs", "sites", "services", "needs")
	c.RunE = func(c *cobra.Command, args []string) error {
		if _, err := netip.ParseAddr(args[0]); err != nil {
			return usage("%q is not an address. Write one such as 192.0.2.73 or 2001:db8::1", args[0])
		}
		in := asked{}
		var err error
		if in.Time, _, _, err = p.read(c.Context(), a); err != nil {
			return err
		}
		in.zone = a.tz
		x, err := do[apitypes.ServerPage](c.Context(), a, http.MethodPost, "/servers/"+url.PathEscape(args[0]), in.Focus)
		if err != nil {
			return err
		}
		t := map[string]func(apitypes.ServerPage, asked) Table{"sites": sitesOfServer, "services": servicesOfServer, "needs": needsOfServer}[by](x, in)
		name := cmp.Or(x.About.Name, x.About.Address)
		t.Notes = append([]string{name + ": " + x.Outage}, t.Notes...)
		if x.Unstarted != nil && *x.Unstarted > 0 {
			t.Notes = append(t.Notes, "Nobody knows who started "+format.Percent(*x.Unstarted)+" of its traffic. That is in no list here.")
		}
		t.Notes = append(t.Notes, in.notes(x.Info)...)
		return a.Print(x, t)
	}
	return c
}

var showBytes = showAs(apitypes.MeasureBytes)

func sitesOfServer(x apitypes.ServerPage, in asked) Table {
	t := Table{Columns: []Column{{Name: "site"}, {Name: "clients", Show: showAs(apitypes.MeasureHosts)}, {Name: "bytes", Title: "TRAFFIC", Show: showBytes}, {Name: "last", Title: "LAST USED", Show: showTime(in.zone)}}}
	for _, s := range x.Sites {
		t.Rows = append(t.Rows, []any{s.Site.Name, s.Clients, s.Bytes, s.Last})
	}
	return t
}

func servicesOfServer(x apitypes.ServerPage, _ asked) Table {
	count := showAs(apitypes.MeasureHosts)
	t := Table{Columns: []Column{{Name: "service"}, {Name: "application"}, {Name: "clients", Show: count}, {Name: "outside", Show: count}, {Name: "bytes", Title: "TRAFFIC", Show: showBytes}}}
	for _, s := range x.Services {
		t.Rows = append(t.Rows, []any{serviceWord(s.Protocol, s.Port), s.Category.Name, s.Clients, s.Outside, s.Bytes})
	}
	return withRest(t, x.MoreServices)
}

func needsOfServer(x apitypes.ServerPage, in asked) Table {
	t := Table{Columns: []Column{{Name: "server"}, {Name: "name"}, {Name: "site"}, {Name: "service"}, {Name: "application"}, {Name: "bytes", Title: "TRAFFIC", Show: showBytes}, {Name: "last", Title: "LAST USED", Show: showTime(in.zone)}}}
	for _, n := range x.Needs {
		t.Rows = append(t.Rows, []any{n.Server.Address, n.Server.Name, n.Server.Site.Name, serviceWord(n.Protocol, n.Server.Port), n.Category.Name, n.Bytes, n.Last})
	}
	return withRest(t, x.MoreNeeds)
}

func withRest(t Table, yes bool) Table {
	if yes {
		t.Notes = append(t.Notes, fmt.Sprintf("These are the %d with the most traffic. There are more.", len(t.Rows)))
	}
	return t
}

// serviceWord writes a service as the search box takes it, such as tcp/443. A protocol without ports has only its name.
func serviceWord(protocol, port int64) string {
	name := map[int64]string{1: "icmp", 6: "tcp", 17: "udp", 33: "dccp", 58: "icmpv6", 132: "sctp", 136: "udp-lite"}[protocol]
	if name == "" {
		return fmt.Sprintf("protocol %d", protocol)
	}
	return strings.TrimSuffix(fmt.Sprintf("%s/%d", name, port), "/0")
}
