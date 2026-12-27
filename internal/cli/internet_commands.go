package cli

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
)

func init() { register(groupAsk, newInternet) }

func newInternet(a *App) *cobra.Command {
	c := &cobra.Command{Use: "internet", Short: "Internet exits, published servers, and both sides of the firewall",
		Long: "See which sites would gain from an Internet exit of their own, which published servers the Internet reaches, and what flo sees on each side of the firewall. For providers and AS numbers: flo top providers, flo top networks."}
	c.AddCommand(internetExits(a), internetServers(a), internetSides(a))
	return c
}

// internetScope has the flags of scope that these questions can take.
func internetScope(a *App, c *cobra.Command, last string) *scope {
	s := &scope{values: make([]string, len(selectors)), view: "counted", direction: "both"}
	i := slices.IndexFunc(selectors, func(x struct{ flag, word, about string }) bool { return x.flag == "site" })
	c.Flags().StringVar(&s.values[i], "site", "", selectors[i].about)
	offer(c, "site", suggestions(a, "site"))
	c.Flags().StringVar(&s.search, "search", "", "`text` as in the search box")
	s.period.flags(c, last)
	return s
}

func internetExits(a *App) *cobra.Command {
	limit := 20
	c := &cobra.Command{Use: "exits", Short: "Which sites would gain from an Internet exit of their own?", Args: cobra.NoArgs,
		Long:    "List the field sites that reach the Internet through a data center. The one whose circuit would gain the most comes first. The selection takes a site, a region or a kind of site only.",
		Example: "  flo internet exits --last 7d\n  flo internet exits --site S01,S02 -o csv"}
	s := internetScope(a, c, "24h")
	c.Flags().IntVar(&limit, "limit", limit, "how many `sites`")
	c.RunE = func(c *cobra.Command, _ []string) error {
		if limit < 1 {
			return usage("--limit must be 1 or more")
		}
		q, err := s.read(c.Context(), a)
		if err != nil {
			return err
		}
		x, err := do[apitypes.SiteExits](c.Context(), a, http.MethodPost, "/internet/exits", q.Focus)
		if err != nil {
			return err
		}
		rate := showAs(apitypes.MeasureBitsPerSecond)
		t := Table{Columns: []Column{{Name: "site"}, {Name: "internet_share", Title: "INTERNET", Show: showPercent}, {Name: "internet_p95", Title: "95TH PERCENTILE", Show: rate}, {Name: "way"}, {Name: "rate", Title: "CIRCUIT", Show: rate}, {Name: "circuit_share", Title: "FILLS", Show: showPercent},
			{Name: "through"}, {Name: "largest_provider"}, {Name: "provider_share", Title: "ITS SHARE", Show: showPercent}, {Name: "measured", Show: showPercent, Data: true}, {Name: "internet_bytes", Data: true}, {Name: "why", Data: true}}}
		for _, e := range x.Items[:min(limit, len(x.Items))] {
			provider, part := any(nil), any(nil)
			if len(e.Providers) > 0 {
				provider, part = e.Providers[0].Provider.Name, e.Providers[0].Share
			}
			t.Rows = append(t.Rows, []any{e.Site.Name, known(e.InternetShare), known(e.InternetP95), string(e.Way), known(e.Rate), known(e.CircuitShare), word(e.Through.Name), provider, part, e.Measured, e.InternetBytes, e.Why})
		}
		switch {
		case x.Info.Coverage.Status == apitypes.CoverageStatusNone: // nobody knows, and the notes say that there is no data
		case len(x.Items) == 0:
			t.Notes = append(t.Notes, "No site here is known to reach the Internet through a data center.")
		default:
			t.Notes = append(t.Notes, "INTERNET is the part of all that crosses the edge of the site. Traffic with partners is not in it. The 95th percentile is over means of "+strconv.FormatInt(x.MeanSeconds/60, 10)+" minutes.")
		}
		if n := len(x.Items); n > limit {
			t.Notes = append(t.Notes, "These are the first "+strconv.Itoa(limit)+" of "+format.Plural(n, "site")+". For more, give a larger --limit.")
		}
		if len(x.Own) > 0 {
			t.Notes = append(t.Notes, "With a line of their own to the Internet: "+namesIn(x.Own))
		}
		t.Notes = append(t.Notes, q.notes(x.Info)...)
		return a.Print(x, t)
	}
	return c
}

func namesIn(list []apitypes.Ref) string {
	var names []string
	for _, x := range list {
		names = append(names, x.Name)
	}
	return strings.Join(names, ", ") + "."
}

func word(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func internetServers(a *App) *cobra.Command {
	c := &cobra.Command{Use: "servers", Short: "Published servers, joined across the firewall", Args: cobra.NoArgs,
		Long:    "List each published server with what came to its public address and what reached the server. The selection takes a site or an address only.",
		Example: "  flo internet servers --last 24h\n  flo internet servers --search host:192.0.2.25"}
	s := internetScope(a, c, "1h")
	c.RunE = func(c *cobra.Command, _ []string) error {
		q, err := s.read(c.Context(), a)
		if err != nil {
			return err
		}
		x, err := do[apitypes.ServersJoined](c.Context(), a, http.MethodPost, "/internet/servers", q.Focus)
		if err != nil {
			return err
		}
		size := showAs(apitypes.MeasureBytes)
		t := Table{Columns: []Column{{Name: "server"}, {Name: "public"}, {Name: "outside_bytes", Title: "OUTSIDE", Show: size}, {Name: "inside_bytes", Title: "INSIDE", Show: size}, {Name: "outside_clients", Title: "CLIENTS OUTSIDE", Show: showCount}, {Name: "inside_clients", Title: "CLIENTS INSIDE", Show: showCount}, {Name: "state"},
			{Name: "address", Data: true}, {Name: "site", Data: true}, {Name: "detail", Data: true}}}
		for _, j := range x.Items {
			t.Rows = append(t.Rows, []any{j.Server.Name, endpoint(j.Server.PublicAddress, j.Server.PublicPort), known(j.OutsideBytes), known(j.InsideBytes), known(j.OutsideClients), known(j.InsideClients), string(j.State),
				endpoint(j.Server.ServerAddress, j.Server.ServerPort), word(j.Server.Site.Name), j.Detail})
		}
		switch {
		case len(x.Items) > 0:
		case len(q.Focus.Selection) > 0 || q.Focus.Search != "":
			t.Notes = append(t.Notes, "No published server has this site or address. Take it away to see all of them.")
		default:
			t.Notes = append(t.Notes, "No server was published in this period. An admin adds them, or imports them: flo import published-servers FILE.")
		}
		if x.Total > int64(len(x.Items)) {
			t.Notes = append(t.Notes, "These are the busiest "+format.Count(float64(len(x.Items)))+" of "+format.Count(float64(x.Total))+".")
		}
		t.Notes = append(t.Notes, q.notes(x.Info)...)
		return a.Print(x, t)
	}
	return c
}

func endpoint(address string, port int64) string {
	if port == 0 {
		return address
	}
	return address + " " + strconv.FormatInt(port, 10)
}

func internetSides(a *App) *cobra.Command {
	c := &cobra.Command{Use: "sides", Short: "The traffic with the Internet on both sides of the firewall, by provider", Args: cobra.NoArgs,
		Long:    "Show the traffic with the Internet as flo counts it inside, beside what the routers outside the firewall saw. The two are the same traffic, so they never add up.",
		Example: "  flo internet sides --last 1h\n  flo internet sides --search app:web-browsing"}
	s := internetScope(a, c, "1h")
	c.RunE = func(c *cobra.Command, _ []string) error {
		q, err := s.read(c.Context(), a)
		if err != nil {
			return err
		}
		x, err := do[apitypes.InsideOutside](c.Context(), a, http.MethodPost, "/internet/both-sides", q.Focus)
		if err != nil {
			return err
		}
		if x.NoInside != "" && x.NoOutside != "" {
			return errors.New(x.NoOutside)
		}
		rate := showAs(apitypes.MeasureBitsPerSecond)
		t := Table{Columns: []Column{{Name: "provider"}, {Name: "inside_in", Title: "IN, INSIDE", Show: rate}, {Name: "outside_in", Title: "IN, OUTSIDE", Show: rate}, {Name: "inside_out", Title: "OUT, INSIDE", Show: rate}, {Name: "outside_out", Title: "OUT, OUTSIDE", Show: rate}}}
		t.Rows = sideRows(x)
		info := x.Inside.Info
		if x.NoOutside != "" {
			t.Notes = append(t.Notes, "There is no view outside. "+x.NoOutside)
		}
		if x.NoInside != "" {
			t.Notes, info = append(t.Notes, "There is no view inside. "+x.NoInside), x.Outside.Info
		}
		t.Notes = append(t.Notes, "The two sides are the same traffic: never add them up. Outside, flo also sees what the firewall stops and the tunnels between sites.",
			"Traffic of a site with its own Internet line shows only inside.")
		t.Notes = append(t.Notes, q.notes(info)...)
		if x.NoInside == "" && x.NoOutside == "" && x.Outside.Info.Coverage.Status != apitypes.CoverageStatusComplete {
			t.Notes = append(append(t.Notes, "Outside the firewall:"), coverageNotes(x.Outside.Info.Coverage, q.zone)...)
		}
		return a.Print(x, t)
	}
	return c
}

// sideRows puts the providers of the two answers beside each other. One that only one side names is not known on the other: it
// can be in the rest there.
func sideRows(x apitypes.InsideOutside) [][]any {
	var order []string
	rows := map[string][]any{}
	put := func(name string, at int, r apitypes.Row) {
		if rows[name] == nil {
			order, rows[name] = append(order, name), []any{name, nil, nil, nil, nil}
		}
		rows[name][at], rows[name][at+2] = known(r.In), known(r.Out)
	}
	for i, side := range []apitypes.Answer{x.Inside, x.Outside} {
		for _, r := range side.Rows {
			put(r.Key[0].Name, i+1, r)
		}
		if side.Rest.Count > 0 {
			put("Other", i+1, side.Rest.Row)
		}
	}
	for i, side := range []apitypes.Answer{x.Inside, x.Outside} {
		if !side.Info.To.IsZero() {
			put("Total", i+1, side.Total)
		}
	}
	out := make([][]any, len(order))
	for i, name := range order {
		out[i] = rows[name]
	}
	return out
}
