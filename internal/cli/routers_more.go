package cli

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
)

func routersFaults(a *App) *cobra.Command {
	var p period
	c := &cobra.Command{
		Use: "faults", Short: "Say what is wrong with routers, and what to do", Example: "  flo routers faults --last 7d", Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			q, err := p.query(c, a)
			if err != nil {
				return err
			}
			found, err := do[apitypes.RouterFaultList](c.Context(), a, http.MethodGet, "/quality/routers?"+q.Encode(), nil)
			if err != nil {
				return err
			}
			t := Table{Columns: []Column{{Name: "router"}, {Name: "site"}, {Name: "fault"}, {Name: "since", Show: showTime(a.tz)}, {Name: "detail"}, {Name: "next", Title: "WHAT TO DO"}}}
			for _, x := range found.Items {
				t.Rows = append(t.Rows, []any{x.Router.Name, x.Site.Name, string(x.Fault), x.Since, x.Detail, x.Next})
			}
			if len(found.Items) == 0 {
				t.Notes = []string{"flo knows of no fault in this time."}
			}
			return a.Print(found, t)
		},
	}
	p.flags(c, "24h")
	return c
}

// query gives a period to a route that takes it in its address.
func (p *period) query(c *cobra.Command, a *App) (url.Values, error) {
	t, from, to, err := p.read(c.Context(), a)
	if err != nil {
		return nil, err
	}
	if t.Last != "" {
		return url.Values{"last": {t.Last}}, nil
	}
	return url.Values{"from": {from.Format(time.RFC3339)}, "to": {to.Format(time.RFC3339)}}, nil
}

func routersReport(a *App) *cobra.Command {
	return &cobra.Command{
		Use:   "report ROUTER",
		Short: "Show what flo learned of a router from its flows",
		Long: "Show the format, the timeouts, the sampling, the templates and the fields of a router, for each observation domain.\n" +
			"Compare it with the settings that flo asks for.",
		Example:           "  flo routers report s01-wan-r01\n  flo routers report s01-wan-r01 -o json",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: suggestions(a, "router"),
		RunE: func(c *cobra.Command, args []string) error {
			r, err := a.router(c.Context(), args[0])
			if err != nil {
				return err
			}
			zone, err := a.zone(c.Context())
			if err != nil {
				return err
			}
			x, err := do[apitypes.RouterReport](c.Context(), a, http.MethodGet, "/routers/"+strconv.FormatInt(r.Id, 10)+"/report", nil)
			if err != nil {
				return err
			}
			return a.Print(x, reportTable(x, zone))
		},
	}
}

func reportTable(x apitypes.RouterReport, zone *time.Location) Table {
	at := showTime(zone)
	sampling := func(v any) string {
		switch n := number(v); n {
		case 0:
			return "the router did not say"
		case 1:
			return "off"
		default:
			return "1 in " + format.Count(n) + ": totals are wrong"
		}
	}
	leaving := func(v any) string {
		switch asked := len(x.MeasuredLeaving) > 0; {
		case v == true && asked:
			return "yes, as the settings ask"
		case asked:
			return "no: the settings ask for it"
		}
		return showYesNo(v)
	}
	t := Table{Upright: true, Columns: []Column{{Name: "router"}, {Name: "domain"}, {Name: "format"}, {Name: "first", Show: at}, {Name: "last", Show: at}, {Name: "records_per_second", Show: showRate}, {Name: "packets_per_second", Show: showRate},
		{Name: "active_seconds", Title: "ACTIVE TIMEOUT, SECONDS"}, {Name: "idle_seconds", Title: "INACTIVE TIMEOUT, SECONDS"}, {Name: "template_seconds", Title: "SECONDS BETWEEN TEMPLATES"}, {Name: "sampling", Show: sampling},
		{Name: "egress", Title: "MEASURES LEAVING TRAFFIC", Show: leaving}, {Name: "missing", Title: "MISSING FIELDS"}, {Name: "unknown", Title: "FIELDS NOT KNOWN TO FLO"}, {Name: "options", Title: "OPTION DATA"}, {Name: "templates"}}}
	for _, d := range x.Domains {
		var templates []string
		for _, m := range d.Templates {
			templates = append(templates, strconv.FormatInt(m.Id, 10)+": "+strings.Join(m.Fields, " "))
		}
		t.Rows = append(t.Rows, []any{x.Router.Name, d.Domain, string(d.Format), d.First, d.Last, d.RecordsPerSecond, d.PacketsPerSecond, known(d.ActiveSeconds), known(d.IdleSeconds), known(d.TemplateSeconds), d.Sampling,
			d.Egress, strings.Join(d.Missing, ", "), strings.Join(d.Unknown, ", "), strings.Join(d.Options, ", "), strings.Join(templates, "; ")})
	}
	if len(x.Domains) == 0 {
		t.Notes = []string{"This router has sent nothing yet."}
	}
	return t
}

func routersEvents(a *App) *cobra.Command {
	var p period
	var router string
	var limit int
	c := &cobra.Command{
		Use: "events", Short: "List restarts, silences and changes of routers", Example: "  flo routers events --router s01-wan-r01 --last 30d", Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			_, from, to, err := p.read(c.Context(), a)
			if err != nil {
				return err
			}
			q := url.Values{"from": {from.Format(time.RFC3339)}, "to": {to.Format(time.RFC3339)}}
			if router != "" {
				r, err := a.router(c.Context(), router)
				if err != nil {
					return err
				}
				q.Set("router", strconv.FormatInt(r.Id, 10))
			}
			found, err := pages[apitypes.RouterEvent](c.Context(), a, "/router-events", q, limit)
			if err != nil {
				return err
			}
			t := Table{Columns: []Column{{Name: "at", Show: showTime(a.tz)}, {Name: "router"}, {Name: "event"}, {Name: "detail"}}, Notes: found.cut()}
			for _, x := range found.Items {
				t.Rows = append(t.Rows, []any{x.At, x.Router.Name, string(x.Kind), x.Detail})
			}
			return a.Print(found, t)
		},
	}
	p.flags(c, "7d")
	c.Flags().StringVar(&router, "router", "", "only this `router`")
	offer(c, "router", suggestions(a, "router"))
	atMost(c, &limit, "limit", "events", 100, maxListed)
	return c
}

func routersInterfaces(a *App) *cobra.Command {
	var role, find string
	c := &cobra.Command{
		Use:   "interfaces [ROUTER]",
		Short: "List interfaces with their roles and circuits",
		Long: "List the interfaces of one router, or of all. The role says what counts: an interface without one can hide traffic from the totals.\n" +
			"Measured is arriving as a rule. It is leaving where the router measures what arrives as it leaves, such as on the LANs.\nTo set both, use flo import interfaces.",
		Example: "  flo routers interfaces s01-wan-r01\n  flo routers interfaces --role not-set\n" +
			"  flo routers interfaces -o csv",
		Args: cobra.MaximumNArgs(1), ValidArgsFunction: suggestions(a, "router"),
		RunE: func(c *cobra.Command, args []string) error {
			q := url.Values{}
			if role != "" {
				q.Set("role", role)
			}
			if find != "" {
				q.Set("find", find)
			}
			if len(args) > 0 {
				r, err := a.router(c.Context(), args[0])
				if err != nil {
					return err
				}
				q.Set("router", strconv.FormatInt(r.Id, 10))
			}
			found, err := pages[apitypes.Interface](c.Context(), a, "/interfaces", q, everything)
			if err != nil {
				return err
			}
			t := Table{Columns: []Column{{Name: "router"}, {Name: "interface"}, {Name: "index"}, {Name: "role"}, {Name: "measured"}, {Name: "suggested_role", Title: "SUGGESTED"}, {Name: "speed", Show: showAs(apitypes.MeasureBitsPerSecond)}, {Name: "circuit"},
				{Name: "bytes_day", Title: "PAST DAY", Show: showAs(apitypes.MeasureBytes)}, {Name: "counted_day", Title: "COUNTED", Show: showPercent}, {Name: "description"}, {Name: "source", Data: true}, {Name: "site", Data: true}, {Name: "id", Data: true}}}
			for _, x := range found.Items {
				t.Rows = append(t.Rows, []any{x.Router.Name, x.Name, known(x.Index), string(x.Role), string(x.Measured), string(x.SuggestedRole), known(x.Speed), x.Circuit.Name, known(x.BytesDay), known(x.CountedDay), x.Description, x.Source, x.Site.Name, x.Id})
			}
			t.Notes = []string{format.Plural(int64(len(found.Items)), "interface") + "."}
			return a.Print(found, t)
		},
	}
	c.Flags().StringVar(&find, "find", "", "only names and descriptions that hold this `text`")
	oneOf(c, &role, "role", "only this `role`", "not-set", "hosts", "cloud", "firewall", "wan", "router", "outside", "unused", "tunnel")
	return c
}

func routersBalance(a *App) *cobra.Command {
	var p period
	c := &cobra.Command{
		Use:   "balance",
		Short: "Compare what entered the network with what left it",
		Long: "Compare the bytes that entered the network with those that left it. A large gap in all points to a router that is missing, or to an interface with the wrong role.\n" +
			"The gap of one router alone is no fault: traffic enters at one router and leaves at another.",
		Args: cobra.NoArgs, Example: "  flo routers balance --last 24h",
		RunE: func(c *cobra.Command, _ []string) error {
			q, err := p.query(c, a)
			if err != nil {
				return err
			}
			x, err := do[apitypes.Balance](c.Context(), a, http.MethodGet, "/quality/balance?"+q.Encode(), nil)
			if err != nil {
				return err
			}
			bytes := showAs(apitypes.MeasureBytes)
			t := Table{Columns: []Column{{Name: "router"}, {Name: "entered", Show: bytes}, {Name: "left", Show: bytes}, {Name: "gap", Show: showSigned(apitypes.MeasureBytes)}}}
			for _, r := range x.Routers {
				t.Rows = append(t.Rows, []any{r.Router.Name, r.Entered, r.Left, r.Entered - r.Left})
			}
			t.Notes = slices.Concat([]string{balanceWords(x, bytes)}, asked{view: "counted", zone: a.tz}.notes(x.Info))
			return a.Print(x, t)
		},
	}
	p.flags(c, "24h")
	return c
}

func balanceWords(x apitypes.Balance, bytes func(any) string) string {
	if x.Entered == nil || x.Left == nil || x.Gap == nil {
		return "What entered and left in all is not known."
	}
	return "In all: " + bytes(*x.Entered) + " entered, " + bytes(*x.Left) + " left. The gap is " + showSignedShare(*x.Gap) + " of what entered."
}

func showSignedShare(share float64) string {
	if share < 0 {
		return "-" + format.Percent(-share)
	}
	return format.Percent(share)
}
