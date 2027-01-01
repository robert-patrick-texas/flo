package cli

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func init() { register(groupAsk, newExplain) }

func newExplain(a *App) *cobra.Command {
	var port, at string
	c := &cobra.Command{
		Use:   "explain [ADDRESS]",
		Short: "Say why flo treats an address or an interface as it does",
		Long: "For an address: its site, range, class and names, and the source of each value. For an interface: its role, and what it counts.\n" +
			"JSON Lines and CSV hold the sources of an address, one in a row. A host name in place of the address works too.",
		Example: "  flo explain 192.0.2.73\n  flo explain --interface s01-wan-r01:Te0/0/0 --at 10:05",
		Args:    cobra.MaximumNArgs(1),
	}
	c.Flags().StringVar(&port, "interface", "", "`ROUTER:NAME` of an interface, in place of an address")
	offer(c, "interface", suggestions(a, "interface"))
	c.Flags().StringVar(&at, "at", "", "`time` to look at the interface, such as "+timeForm+" (default now)")
	c.RunE = func(c *cobra.Command, args []string) error {
		switch {
		case (port == "") == (len(args) == 0):
			return usage("give an address, or --interface")
		case port == "" && at != "":
			return usage("--at is only for --interface")
		case port != "":
			return a.explainInterface(c, port, at)
		}
		return a.explainAddress(c, args[0])
	}
	return c
}

func (a *App) explainAddress(c *cobra.Command, text string) error {
	text, err := a.address(c.Context(), text)
	if err != nil {
		return err
	}
	zone, err := a.zone(c.Context())
	if err != nil {
		return err
	}
	x, err := do[apitypes.AddressExplained](c.Context(), a, http.MethodGet, "/explain/address/"+url.PathEscape(text), nil)
	if err != nil {
		return err
	}
	if a.people() {
		if err := a.show(aboutAddress(x, zone)); err != nil {
			return err
		}
	}
	facts := Table{Columns: []Column{{Name: "field"}, {Name: "value"}, {Name: "range"}, {Name: "source"}, {Name: "used", Show: showYesNo}, {Name: "why"}}, Notes: x.Notes}
	for _, f := range x.Facts {
		facts.Rows = append(facts.Rows, []any{f.Field, f.Value, f.Prefix, f.Source, f.Won, f.Why})
	}
	if a.people() {
		if len(facts.Rows) == 0 {
			facts = Table{Notes: append([]string{"No source says anything about it."}, x.Notes...)}
		}
		if _, err := a.Out.Write([]byte("\n")); err != nil {
			return err
		}
	}
	return a.Print(x, facts)
}

func aboutAddress(x apitypes.AddressExplained, zone *time.Location) Table {
	when := showTime(zone)
	t := Table{Upright: true, Rows: [][]any{nil}}
	add := func(name string, v any) {
		if v == "" {
			return
		}
		t.Columns, t.Rows[0] = append(t.Columns, Column{Name: name, Show: func(v any) string {
			if _, isTime := v.(time.Time); isTime {
				return when(v)
			}
			return plain(v)
		}}), append(t.Rows[0], v)
	}
	add("address", x.Address)
	add("name", x.Name)
	add("same_name", strings.Join(x.Also, ", "))
	add("site", strings.TrimSpace(x.Site.Name+" "+x.Site.Detail))
	add("range", x.Range.Name)
	add("inside", strings.Join(x.Ranges[min(1, len(x.Ranges)):], ", "))
	add("scope", x.Scope)
	add("class", x.Class)
	add("organization", x.Organization.Name)
	add("label", x.Label.Name)
	add("provider", x.Provider.Name)
	add("groups", refNames(x.Groups))
	if x.AsNumber != 0 {
		add("as", strings.TrimSpace("AS"+strconv.FormatInt(x.AsNumber, 10)+" "+x.AsName))
	}
	if !x.FirstSeen.IsZero() {
		add("first_seen", x.FirstSeen)
		add("last_seen", x.LastSeen)
	}
	return t
}

func (a *App) explainInterface(c *cobra.Command, name, at string) error {
	zone, err := a.zone(c.Context())
	if err != nil {
		return err
	}
	query := ""
	if at != "" {
		t, ok := model.ReadMoment(at, a.clock(), zone)
		if !ok {
			return noTime(at)
		}
		query = "?" + url.Values{"at": {t.Format(time.RFC3339)}}.Encode()
	}
	port, err := a.interfaceOf(c.Context(), name)
	if err != nil {
		return err
	}
	x, err := do[apitypes.InterfaceExplained](c.Context(), a, http.MethodGet, "/explain/interface/"+strconv.FormatInt(port.Id, 10)+query, nil)
	if err != nil {
		return err
	}
	return a.Print(x, Table{Upright: true,
		Columns: []Column{{Name: "router"}, {Name: "interface"}, {Name: "at", Show: showTime(zone)}, {Name: "index"}, {Name: "role"}, {Name: "counts"}, {Name: "source", Title: "NAMED BY"}, {Name: "counted_share", Title: "COUNTED", Show: showPercent}},
		Rows:    [][]any{{x.Router.Name, x.Interface.Name, x.At, x.Index, x.Role, x.Counts, x.Source, known(x.CountedShare)}},
	})
}
