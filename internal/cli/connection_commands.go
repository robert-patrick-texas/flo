package cli

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
)

func init() { register(groupAsk, newConnections) }

// The words of the page VPN and partners.
var (
	kindWords = map[apitypes.ConnectionKind]string{"vpn": "people on a VPN", "zero-trust": "zero trust", "partner": "partner"}
	fitWords  = map[apitypes.ConnectionComparedFit]string{"fits": "they fit", "less": "less outside", "more": "more outside", "not-apart": "not to be told apart", "not-measured": "not measured", "not-counted": "not counted yet"}
)

func newConnections(a *App) *cobra.Command {
	c := &cobra.Command{Use: "connections", Short: "VPNs and partners: does the encrypted outside carry the inside?", Args: cobra.NoArgs,
		Long: "List each VPN, zero trust service and partner. Beside its encrypted traffic outside the firewall stands what comes out of it inside. Those to look at come first.\n" +
			"The two are the same traffic, so nobody adds them up. An admin adds connections on the page VPN and partners, or with flo import connections FILE.",
		Example: "  flo connections\n  flo connections --last 7d -o csv\n  flo connections show \"VPN East\""}
	p := new(period)
	p.flags(c, "24h")
	c.RunE = func(c *cobra.Command, _ []string) error {
		x, zone, err := a.compared(c.Context(), p, 0)
		if err != nil {
			return err
		}
		rate := showAs(apitypes.MeasureBitsPerSecond)
		t := Table{Columns: []Column{{Name: "connection"}, {Name: "kind"}, {Name: "outside", Show: rate}, {Name: "inside", Show: rate}, {Name: "fit"}, {Name: "says"}, {Name: "addresses", Show: showCount},
			{Name: "outside_in", Data: true}, {Name: "outside_out", Data: true}, {Name: "inside_in", Data: true}, {Name: "inside_out", Data: true}, {Name: "added", Data: true}, {Name: "next", Data: true}, {Name: "id", Data: true}}}
		for _, i := range x.Items {
			t.Rows = append(t.Rows, []any{i.Connection.Name, kindWords[i.Kind], rateOf(i.Outside, x.Info), rateOf(i.Inside, x.Info), fitWords[i.Fit], saysOf(i), known(i.Addresses),
				known(i.Outside.In), known(i.Outside.Out), known(i.Inside.In), known(i.Inside.Out), known(i.Added), i.Next, i.Connection.Id})
		}
		if len(x.Items) == 0 {
			t.Notes = append(t.Notes, "flo knows no VPN and no partner. An admin adds them on the page VPN and partners.")
		} else {
			t.Notes = append(t.Notes, "Outside is the encrypted traffic, and inside is what comes out of it. Never add the two.")
		}
		return a.Print(x, t.withNotes(comparedNotes(x, zone)))
	}
	c.AddCommand(connectionShow(a))
	return c
}

func (t Table) withNotes(more []string) Table {
	t.Notes = append(t.Notes, more...)
	return t
}

// compared asks the question of the page. connection is 0 for all of them.
func (a *App) compared(ctx context.Context, p *period, connection int64) (x apitypes.ConnectionsCompared, zone *time.Location, err error) {
	when, _, _, err := p.read(ctx, a)
	if err != nil {
		return x, nil, err
	}
	if zone, err = a.zone(ctx); err != nil {
		return x, nil, err
	}
	x, err = do[apitypes.ConnectionsCompared](ctx, a, http.MethodPost, "/connections/compare", apitypes.ConnectionsCompare{Time: when, Connection: connection})
	return x, zone, err
}

// rateOf is the mean of both directions in bits a second. nil: not known.
func rateOf(w apitypes.BothWays, i apitypes.Info) any {
	seconds := i.To.Sub(i.From).Seconds()
	if w.In == nil || w.Out == nil || seconds <= 0 {
		return nil
	}
	return (*w.In + *w.Out) * 8 / seconds
}

// saysOf is what flo says of a connection in one cell, with what it sees in the tunnels.
func saysOf(x apitypes.ConnectionCompared) string {
	parts := []string{x.Text}
	for _, f := range x.Findings {
		parts = append(parts, f.Text)
	}
	return strings.Join(parts, " ")
}

func comparedNotes(x apitypes.ConnectionsCompared, zone *time.Location) (notes []string) {
	if x.Counting {
		notes = append(notes, "flo counts the stored days by tunnel. Until that is done, the outside is not known.")
	}
	notes = append(notes, between(x.Info.From, x.Info.To, zone)+".")
	return append(notes, coverageNotes(x.Info.Coverage, zone)...)
}

func connectionShow(a *App) *cobra.Command {
	c := &cobra.Command{Use: "show NAME", Short: "One of them with its tunnels", Args: cobra.ExactArgs(1),
		Long:    "Show the tunnels of a VPN, a zero trust service or a partner. Each has its place, its use, its share in and out, and when it last carried something.",
		Example: "  flo connections show \"Example partner\" --last 7d"}
	p := new(period)
	p.flags(c, "24h")
	c.RunE = func(c *cobra.Command, args []string) error {
		one, err := byName(c.Context(), a, "/connections", nil, "connection", args[0], func(x apitypes.Connection) []string { return []string{x.Name} })
		if err != nil {
			return err
		}
		x, zone, err := a.compared(c.Context(), p, one.Id)
		if err != nil {
			return err
		}
		t := Table{Columns: []Column{{Name: "tunnel", Title: "ENDS AT"}, {Name: "outside"}, {Name: "other_end"}, {Name: "use"}, {Name: "bytes", Show: showAs(apitypes.MeasureBytes)}, {Name: "share_in", Title: "OF IN", Show: showPercent}, {Name: "share_out", Title: "OF OUT", Show: showPercent}, {Name: "last", Show: showTime(zone)}, {Name: "id", Data: true}}}
		for _, i := range x.Items {
			for n, y := range i.Tunnels {
				if n >= len(one.Tunnels) {
					break // somebody changed it in between
				}
				of := one.Tunnels[n]
				var bytes any
				if y.Outside.In != nil && y.Outside.Out != nil {
					bytes = *y.Outside.In + *y.Outside.Out
				}
				t.Rows = append(t.Rows, []any{word(of.EndsAt.Name), strings.Join(of.Outside, " "), otherEndOf(of), string(of.Use), bytes, known(y.ShareIn), known(y.ShareOut), known(y.Last), strconv.FormatInt(y.Tunnel, 10)})
			}
			inside := strings.Join(one.Inside, ", ")
			if one.Site.Name != "" {
				inside = one.Site.Name + ", " + inside
			}
			t.Notes = append(t.Notes, one.Name+", "+kindWords[one.Kind]+". Inside: "+strings.TrimSuffix(inside, ", ")+".", sentence(fitWords[i.Fit])+". "+strings.TrimSpace(i.Text+" "+i.Next))
			for _, f := range i.Findings {
				t.Notes = append(t.Notes, strings.TrimSpace(f.Text+" "+f.Next))
			}
			if one.Hides && i.Addresses != nil {
				t.Notes = append(t.Notes, "It hides the people behind "+format.Plural(*i.Addresses, "address")+".")
			}
		}
		return a.Print(x, t.withNotes(comparedNotes(x, zone)))
	}
	return c
}

func otherEndOf(t apitypes.Tunnel) string {
	list := t.OtherEnd
	if t.Provider.Name != "" {
		list = append(list[:len(list):len(list)], t.Provider.Name)
	}
	if len(list) == 0 {
		return "anybody"
	}
	return format.Some(list, 2)
}

func sentence(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
