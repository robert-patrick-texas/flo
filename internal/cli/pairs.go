package cli

import (
	"net/http"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func init() { register(groupAsk, newPairs) }

func newPairs(a *App) *cobra.Command {
	var p period
	var limit int
	order := "bytes"
	c := &cobra.Command{
		Use:   "pairs HOST [HOST]",
		Short: "List the hosts that a host talked to, and since when",
		Long: "List each host that a host talked to. A row has the application, how much went each way, the hours, and the first and last time.\n" +
			"With a second host, the list is about those two. flo keeps this by the hour, and longer than single connections.\n" +
			"Sent and received are those of the first host that you type. The list Host pairs on the page Relationships has the same rows.",
		Example: "  flo pairs 198.18.1.10\n  flo pairs 198.18.1.10 198.18.200.5 --last 30d\n  flo pairs 198.18.1.10 --order last -o csv",
		Args:    cobra.RangeArgs(1, 2),
	}
	p.flags(c, "7d")
	atMost(c, &limit, "limit", "rows", 50, maxListed)
	oneOf(c, &order, "order", "the column to `sort` by, the largest or the newest first (default bytes)", "bytes", "sent", "received", "hours", "first", "last")
	c.RunE = func(c *cobra.Command, args []string) error {
		q := apitypes.HostPairsQuery{Order: apitypes.HostPairsQueryOrder("-" + order)}
		for i, field := range []string{"near.host", "far.host"}[:len(args)] {
			address, err := a.address(c.Context(), args[i])
			if err != nil {
				return err
			}
			q.Selection = append(q.Selection, model.Term{Field: field, Values: []string{address}})
		}
		in := asked{}
		var err error
		if in.Time, _, _, err = p.read(c.Context(), a); err != nil {
			return err
		}
		in.zone, q.Time = a.tz, in.Time
		var last apitypes.HostPairs
		last.Items, err = inPages(limit, 1000, func(most int, cursor string) (_ []apitypes.HostPair, _ string, err error) {
			q.Limit, q.Cursor = int64(most), cursor
			last, err = do[apitypes.HostPairs](c.Context(), a, http.MethodPost, "/relations/pairs", q)
			return last.Items, last.Next, err
		})
		if err != nil {
			return err
		}
		last.Items = distinct(last.Items, &last.Info, func(x apitypes.HostPair) [4]any { return [4]any{x.Client.Id, x.Server.Id, x.Application.Id, x.Known} })
		return a.Print(last, pairTable(last, in, q.Selection[0].Values[0]))
	}
	return c
}

// pairTable shows each row from the side of one host.
func pairTable(p apitypes.HostPairs, in asked, host string) Table {
	at := showTime(in.zone)
	t := Table{Columns: []Column{{Name: "other"}, {Name: "other_name", Title: "NAME"}, {Name: "other_site", Title: "SITE"}, {Name: "class", Data: true}, {Name: "application", Title: "APP"},
		{Name: "sent", Show: showBytes}, {Name: "received", Show: showBytes}, {Name: "hours"}, {Name: "first", Show: at}, {Name: "last", Show: at}, {Name: "started_by", Title: "STARTED BY"}}}
	for _, x := range p.Items {
		other, sent, received, by := x.Server, x.Sent, x.Received, "host"
		if x.Client.Id != host {
			other, sent, received, by = x.Client, x.Received, x.Sent, "other"
		}
		if !x.Known {
			by = "unknown"
		}
		t.Rows = append(t.Rows, []any{other.Id, other.Name, other.Site.Name, other.Class, x.Application.Name, sent, received, x.Hours, x.First, x.Last, by})
	}
	t.Notes = append(list[apitypes.HostPair]{Items: p.Items, Total: p.Total, Next: p.Next}.cut(), in.notes(p.Info)...)
	if len(p.Items) == 0 {
		t.Notes = append([]string{"Nothing matches."}, t.Notes...)
	}
	return t
}
