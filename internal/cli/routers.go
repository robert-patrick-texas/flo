package cli

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
)

func init() { register(groupAsk, newRouters) }

func newRouters(a *App) *cobra.Command {
	c := &cobra.Command{
		Use:   "routers",
		Short: "Routers that send flows, and how well they do",
		Long:  "List the routers, see what each one sends, and accept a new one. To add many, use flo import routers.",
	}
	c.AddCommand(routersList(a), routersHealth(a), routersFaults(a), routersReport(a), routersEvents(a), routersInterfaces(a), routersBalance(a), routersAccept(a), routersIgnore(a), routersDiscover(a))
	return c
}

func routersList(a *App) *cobra.Command {
	var site, find string
	var waiting, ignored, disabled bool
	c := &cobra.Command{
		Use:     "list",
		Short:   "List the routers, or the senders that wait",
		Example: "  flo routers list --site S01\n  flo routers list --waiting",
		Args:    cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			if waiting || ignored {
				if site != "" || find != "" || disabled {
					return usage("--waiting and --ignored go with no other option: flo knows no more than the address of such a sender")
				}
				return a.listSenders(c, ignored)
			}
			q := url.Values{}
			if disabled {
				q.Set("state", "disabled")
			}
			found, err := a.routersOf(c, q, site, find)
			if err != nil {
				return err
			}
			t := Table{Columns: []Column{{Name: "router"}, {Name: "site"}, {Name: "address"}, {Name: "position"}, {Name: "state"}, {Name: "interfaces"}, {Name: "without_role"}, {Name: "interfaces_from", Title: "NAMED BY"}, {Name: "enabled", Data: true}, {Name: "source", Data: true}, {Name: "id", Data: true}}}
			for _, r := range found.Items {
				t.Rows = append(t.Rows, []any{r.Name, r.Site.Name, r.Address, r.Position, string(r.Health.State), r.Interfaces, r.WithoutRole, string(r.InterfacesFrom), r.Enabled, r.Source, r.Id})
			}
			t.Notes = []string{format.Plural(int64(len(found.Items)), "router") + "."}
			return a.Print(found, t)
		},
	}
	f := c.Flags()
	f.StringVar(&site, "site", "", "only this `site`, by code")
	offer(c, "site", suggestions(a, "site"))
	f.StringVar(&find, "find", "", "only names that hold this `text`")
	f.BoolVar(&disabled, "disabled", false, "the disabled ones")
	f.BoolVar(&waiting, "waiting", false, "addresses that send and are no router of flo")
	f.BoolVar(&ignored, "ignored", false, "senders that somebody chose to ignore")
	return c
}

func (a *App) routersOf(c *cobra.Command, q url.Values, site, find string) (list[apitypes.Router], error) {
	if site != "" {
		s, err := a.site(c.Context(), site)
		if err != nil {
			return list[apitypes.Router]{}, err
		}
		q.Set("site", strconv.FormatInt(s.Id, 10))
	}
	if find != "" {
		q.Set("find", find)
	}
	return pages[apitypes.Router](c.Context(), a, "/routers", q, everything)
}

func (a *App) listSenders(c *cobra.Command, ignored bool) error {
	zone, err := a.zone(c.Context())
	if err != nil {
		return err
	}
	s, err := do[apitypes.SenderList](c.Context(), a, http.MethodGet, "/senders?ignored="+strconv.FormatBool(ignored), nil)
	if err != nil {
		return err
	}
	at := showTime(zone)
	t := Table{Columns: []Column{{Name: "address"}, {Name: "domain"}, {Name: "format"}, {Name: "packets_per_second", Title: "PACKETS/S", Show: showRate}, {Name: "first", Show: at}, {Name: "last", Show: at}, {Name: "known_as"}, {Name: "gone", Title: "PERHAPS"}}}
	for _, x := range s.Items {
		t.Rows = append(t.Rows, []any{x.Address, x.Domain, string(x.Format), x.PacketsPerSecond, x.First, x.Last, x.Propose.Name, x.Gone.Name})
	}
	if len(s.Items) > 0 && !ignored {
		t.Notes = []string{"flo drops their flows. To take one: flo routers accept ADDRESS --name NAME --site SITE", "PERHAPS names a router that went silent when this sender began."}
	}
	if len(s.Items) == 0 {
		t.Notes = []string{"There is none."}
	}
	return a.Print(s, t)
}

func routersHealth(a *App) *cobra.Command {
	var site, find string
	var trouble bool
	c := &cobra.Command{
		Use:     "health",
		Short:   "Show what each router sends, and its faults",
		Example: "  flo routers health\n  flo routers health --trouble\n  flo routers health --site S01 -o csv",
		Args:    cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			q := url.Values{}
			if trouble {
				q.Set("trouble", "true")
			}
			found, err := a.routersOf(c, q, site, find)
			if err != nil {
				return err
			}
			zone, err := a.zone(c.Context())
			if err != nil {
				return err
			}
			return a.Print(found, healthTable(found.Items, zone, trouble))
		},
	}
	c.Flags().StringVar(&site, "site", "", "only this `site`, by code")
	offer(c, "site", suggestions(a, "site"))
	c.Flags().StringVar(&find, "find", "", "only names that hold this `text`")
	c.Flags().BoolVar(&trouble, "trouble", false, "only routers with a fault")
	return c
}

func healthTable(routers []apitypes.Router, zone *time.Location, trouble bool) Table {
	at := showTime(zone)
	t := Table{Columns: []Column{{Name: "router"}, {Name: "site"}, {Name: "state"}, {Name: "last", Title: "LAST PACKET", Show: at}, {Name: "records_per_second", Title: "RECORDS/S", Show: showCount},
		{Name: "average", Title: "DAY", Show: showCount}, {Name: "peak", Show: showCount}, {Name: "low", Show: showCount, Data: true}, {Name: "peak_at", Data: true}, {Name: "lost", Show: showPercent}, {Name: "clock_ms", Title: "CLOCK MS", Show: showCount}, {Name: "faults"}}}
	states := map[apitypes.RouterHealthState]int64{}
	for _, r := range routers {
		h := r.Health
		states[h.State]++
		row := []any{r.Name, r.Site.Name, string(h.State), known(h.Last), h.RecordsPerSecond, h.Average, h.Peak, h.Low, moment(h.PeakAt), h.Lost, h.ClockMs, strings.Join(h.Faults, "; ")}
		if h.State != apitypes.RouterHealthStateReporting { // of a silent router nobody knows what it would have sent
			row[9] = nil
		}
		if h.State == apitypes.RouterHealthStateUnknown { // the API gives 0 for what it does not know
			for i := 4; i < len(row)-1; i++ {
				row[i] = nil
			}
		}
		t.Rows = append(t.Rows, row)
	}
	if trouble && len(routers) == 0 {
		t.Notes = []string{"No router has a fault."}
		return t
	}
	unknown := ""
	if n := states[apitypes.RouterHealthStateUnknown]; n > 0 {
		unknown = " What " + format.Plural(n, "router") + " sent is not known now."
	}
	t.Notes = []string{format.Plural(int64(len(routers)), "router") + ": " + format.Count(float64(states[apitypes.RouterHealthStateReporting])) + " reporting, " + format.Count(float64(states[apitypes.RouterHealthStateSilent])) + " silent, " +
		format.Count(float64(states[apitypes.RouterHealthStateNever])) + " never heard." + unknown, "RECORDS/S is of the past 5 minutes, DAY the mean and PEAK the busiest 10 seconds of the past day, LOST of the past hour."}
	return t
}
