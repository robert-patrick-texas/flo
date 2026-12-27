package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
)

func init() { register(groupAsk, newAlerts) }

func newAlerts(a *App) *cobra.Command {
	c := &cobra.Command{Use: "alerts", Short: "Alerts and their rules", Long: "List the alerts, mark one as seen, and list the rules. People make and change rules on the web pages."}
	c.AddCommand(alertsList(a), alertsSeen(a), alertsRules(a))
	return c
}

func alertsList(a *App) *cobra.Command {
	var p period
	var kind string
	var limit int
	state := "open"
	c := &cobra.Command{
		Use: "list", Short: "List the open alerts, or earlier ones", Example: "  flo alerts list\n  flo alerts list --state all --last 7d --kind circuit", Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			q := url.Values{"state": {state}}
			if kind != "" {
				q.Set("kind", kind)
			}
			zone, err := a.zone(c.Context())
			if err != nil {
				return err
			}
			if p != (period{}) {
				_, from, to, err := p.read(c.Context(), a)
				if err != nil {
					return err
				}
				q.Set("from", from.Format(time.RFC3339))
				q.Set("to", to.Format(time.RFC3339))
			}
			found, err := pages[apitypes.Alert](c.Context(), a, "/alerts", q, limit)
			if err != nil {
				return err
			}
			at := showTime(zone)
			t := Table{Columns: []Column{{Name: "alert"}, {Name: "opened_at", Title: "OPENED", Show: at}, {Name: "closed_at", Title: "CLOSED", Show: at}, {Name: "severity"}, {Name: "title"}, {Name: "why"}, {Name: "seen_by"}, {Name: "kind", Data: true}, {Name: "rule", Data: true}, {Name: "last_at", Data: true}, {Name: "page", Data: true}}, Notes: found.cut()}
			for _, x := range found.Items {
				t.Rows = append(t.Rows, []any{x.Id, x.OpenedAt, moment(x.ClosedAt), string(x.Severity), x.Title, x.Why, x.SeenBy, x.Kind, x.Rule.Name, moment(x.LastAt), x.Page})
			}
			if len(found.Items) == 0 {
				t.Notes = []string{map[string]string{"open": "No alert is open.", "closed": "There is no closed alert.", "all": "There is no alert."}[state]}
			}
			if state == "open" {
				rules, err := alertRules(c.Context(), a)
				if err != nil {
					return err
				}
				t.Notes = append(t.Notes, blind(rules.Items)...)
			}
			return a.Print(found, t)
		},
	}
	oneOf(c, &state, "state", "the `state` of the alerts (default open)", "open", "closed", "all")
	oneOf(c, &kind, "kind", "only this `kind` of rule", "traffic", "unusual", "circuit", "router", "contact", "fan-out")
	p.flags(c, "")
	atMost(c, &limit, "limit", "alerts", 100, maxListed)
	return c
}

func alertRules(ctx context.Context, a *App) (list[apitypes.AlertRule], error) {
	return pages[apitypes.AlertRule](ctx, a, "/alert-rules", url.Values{"state": {"all"}}, everything)
}

// blind says how many rules flo cannot judge. While there is one, no alert is no good news.
func blind(rules []apitypes.AlertRule) []string {
	on, blind := 0, 0
	for _, r := range rules {
		if r.Enabled {
			on++
			if r.Problem != "" {
				blind++
			}
		}
	}
	if blind == 0 {
		return nil
	}
	return []string{fmt.Sprintf("flo cannot judge %d of %s now, so it does not know whether something is wrong. The reason: flo alerts rules", blind, format.Plural(on, "rule"))}
}

func alertsSeen(a *App) *cobra.Command {
	return &cobra.Command{
		Use: "seen NUMBER", Short: "Mark an alert as seen, with your name", Example: "  flo alerts seen 81", Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			id, err := numberOf(args[0], "an alert", "flo alerts list")
			if err != nil {
				return err
			}
			if err := send(c.Context(), a, http.MethodPost, "/alerts/"+strconv.FormatInt(id, 10)+"/seen", nil); err != nil {
				return err
			}
			return a.Say("Alert " + args[0] + " is marked as seen. It stays open until its cause ends.")
		},
	}
}

func alertsRules(a *App) *cobra.Command {
	return &cobra.Command{
		Use: "rules", Short: "List the rules, and how often each one opens an alert", Example: "  flo alerts rules", Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			all, err := alertRules(c.Context(), a)
			if err != nil {
				return err
			}
			t := Table{Columns: []Column{{Name: "rule"}, {Name: "kind"}, {Name: "severity"}, {Name: "enabled", Show: showYesNo}, {Name: "open"}, {Name: "opened_week", Title: "PAST WEEK"}, {Name: "in_words", Title: "WHAT IT WATCHES"}, {Name: "problem", Data: true}, {Name: "id", Data: true}}}
			for _, x := range all.Items {
				t.Rows = append(t.Rows, []any{x.Name, string(x.Kind), string(x.Severity), x.Enabled, x.Open, x.OpenedWeek, x.InWords, x.Problem, x.Id})
				if x.Problem != "" && a.people() {
					t.Notes = append(t.Notes, x.Name+": "+x.Problem)
				}
			}
			return a.Print(all, t)
		},
	}
}
