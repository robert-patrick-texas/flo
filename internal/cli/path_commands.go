package cli

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
)

func init() { register(groupAsk, newPath) }

func newPath(a *App) *cobra.Command {
	s := scope{values: make([]string, len(selectors))}
	c := &cobra.Command{
		Use:   "path [NEAR FAR]",
		Short: "Show which routers carried the traffic between two ends, each way",
		Long: "Show the routers that saw the traffic between two sites or two hosts, each way in its order. It also shows when a route changed.\n" +
			"The word outside stands for all that is outside the enterprise. Without two ends, flo lists the pairs of sites whose two\n" +
			"directions took different routers.",
		Example: "  flo path S01 DC1 --last 24h\n  flo path 192.0.2.111 198.51.100.14 --port 443\n  flo path S01 outside --search app:backup\n  flo path --last 1h",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 0 && len(args) != 2 {
				return usage("give two ends, such as: flo path S01 DC1. Or none, for the pairs of sites whose two ways differ")
			}
			return nil
		},
		ValidArgsFunction: suggestions(a, "site"),
	}
	c.Flags().StringVar(&s.search, "search", "", "`text` as in the search box, such as \"app:backup -port:445\"")
	for i, x := range selectors {
		if x.flag == "port" {
			c.Flags().StringVar(&s.values[i], x.flag, "", x.about)
		}
	}
	s.period.flags(c, "1h")
	c.RunE = func(c *cobra.Command, args []string) error {
		in, err := s.read(c.Context(), a)
		if err != nil {
			return err
		}
		if len(args) == 0 {
			d, err := do[apitypes.PathDifferences](c.Context(), a, http.MethodPost, "/path/differences", in.Focus)
			if err != nil {
				return err
			}
			return a.Print(d, differenceTable(d, in))
		}
		q := apitypes.PathQuery{Selection: in.Selection, Time: in.Time}
		if q.Near, err = pathEnd(c.Context(), a, args[0]); err != nil {
			return err
		}
		if q.Far, err = pathEnd(c.Context(), a, args[1]); err != nil {
			return err
		}
		var p pathAnswers
		if p.PathAnswer, err = do[apitypes.PathAnswer](c.Context(), a, http.MethodPost, "/path", q); err != nil {
			return err
		}
		p.Gateways, err = byGateway(c.Context(), a, q, p.PathAnswer)
		return cmp.Or(a.Print(p, pathTable(p, in, args[0], args[1])), err) // the whole way is worth reading without the second answer
	}
	return c
}

// pathAnswers are both answers about a path, as --output json prints them.
type pathAnswers struct {
	apitypes.PathAnswer
	Gateways *apitypes.PathGateways `json:"gateways,omitempty"` // nil: there is nothing more to ask, or no answer came
}

// byGateway asks for the same way once for each gateway, where there can be several. It names the minutes of the first answer: "the last hour"
// is another one by now, and the gateways would not add up to the way.
func byGateway(ctx context.Context, a *App, q apitypes.PathQuery, p apitypes.PathAnswer) (*apitypes.PathGateways, error) {
	if !p.ByGateway {
		return nil, nil
	}
	q.Time = apitypes.TimeRange{From: p.Info.From, To: p.Info.To}
	g, err := do[apitypes.PathGateways](ctx, a, http.MethodPost, "/path/gateways", q)
	switch {
	case err == nil:
		return &g, nil
	case ctx.Err() != nil: // who stopped it knows what is missing
		return nil, err
	}
	return nil, fmt.Errorf("the way by each gateway is missing: %w", err)
}

// pathEnd turns a typed end into the form of the API: a host as it is, or site/ID.
func pathEnd(ctx context.Context, a *App, typed string) (string, error) {
	if _, err := netip.ParseAddr(typed); err == nil {
		return typed, nil
	}
	if strings.EqualFold(typed, "outside") {
		return "site/1", nil
	}
	parsed, err := do[apitypes.Parsed](ctx, a, http.MethodPost, "/search/parse", apitypes.SearchText{Text: quoted(typed)})
	if err != nil {
		return "", err
	}
	if err := mistakesIn(quoted(typed), parsed.Mistakes); err != nil {
		return "", err
	}
	if len(parsed.Terms) == 1 && len(parsed.Terms[0].Values) == 1 {
		switch t := parsed.Terms[0]; t.Field {
		case "site":
			return "site/" + t.Values[0], nil
		case "host", "address":
			return typed, nil
		}
	}
	return "", usage("%s is not a site or a host. Give two of those, such as S01 and 192.0.2.25", typed)
}

// pathTable gives hops that stand beside each other the same place.
func pathTable(p pathAnswers, in asked, near, far string) Table {
	bytes := showAs(apitypes.MeasureBytes)
	var gates apitypes.PathGateways
	if p.Gateways != nil {
		gates = *p.Gateways
	}
	t := Table{Columns: []Column{{Name: "way"}, {Name: "gateway", Data: len(gates.Out)+len(gates.In) == 0}, {Name: "place"}, {Name: "router"}, {Name: "site"}, {Name: "in_interface", Title: "FROM"}, {Name: "out_interface", Title: "TO"},
		{Name: "bytes", Show: bytes}, {Name: "share", Show: showPercent}, {Name: "sure", Show: showYesNo}}}
	for _, w := range []struct {
		name, title string
		way         apitypes.PathWay
		by          []apitypes.PathGateway
	}{{"out", "Way out, " + near + " to " + far, p.Out, gates.Out}, {"in", "Way in, " + far + " to " + near, p.In, gates.In}} {
		by := w.by
		if len(by) == 0 {
			by = []apitypes.PathGateway{{Hops: plainHops(w.way.Hops)}}
		}
		var shares []string
		for _, g := range by {
			place := 0
			for _, h := range g.Hops {
				if !h.Beside {
					place++
				}
				t.Rows = append(t.Rows, []any{w.name, g.Gateway.Name, place, h.Router.Name, h.Site.Name, h.InInterface.Name, h.OutInterface.Name, h.Bytes, h.Share, h.Sure})
			}
			shares = append(shares, g.Gateway.Name+" "+format.Percent(g.Share))
		}
		t.Notes = append(t.Notes, w.title+": "+w.way.Inferred)
		if len(by) > 1 {
			t.Notes = append(t.Notes, "By gateway: "+strings.Join(shares, ", ")+". Each one is a way of its own above.")
		}
	}
	switch {
	case p.Differ == nil:
		t.Notes = append(t.Notes, "Whether the two ways use different routers is not known.")
	case *p.Differ:
		t.Notes = append(t.Notes, "The two ways use different routers, for all of the traffic or for a large part."+onlyThere("out", p.Out)+onlyThere("in", p.In))
	default:
		t.Notes = append(t.Notes, "The two ways use the same routers for most of the traffic.")
	}
	if p.SettlesSeconds > 0 {
		t.Notes = append(t.Notes, "A change of the route shows here when the new one lasts "+age(p.SettlesSeconds)+".")
	}
	at := showTime(in.zone)
	for _, x := range p.Changes {
		t.Notes = append(t.Notes, fmt.Sprintf("The way %s changed at %s, from %s to %s.", x.Direction, at(x.At), refNames(x.From), refNames(x.To)))
	}
	t.Notes = append(t.Notes, "This is what each router saw. Never add up the amounts of several routers.")
	return withNotes(t, in, p.Info)
}

// plainHops are the routers of the whole way in the form of those of a gateway.
func plainHops(list []apitypes.Hop) (out []apitypes.GatewayHop) {
	for _, h := range list {
		out = append(out, apitypes.GatewayHop{Router: h.Router, Site: h.Site, InInterface: h.InInterface, OutInterface: h.OutInterface, Bytes: h.Bytes, Share: h.Share, Sure: h.Sure, Beside: h.Beside})
	}
	return out
}

// onlyThere names the routers that the other way does not pass, and then those of which it has little.
func onlyThere(name string, w apitypes.PathWay) (out string) {
	for _, x := range []struct {
		word   string
		little bool
	}{{"Only", false}, {"Mostly", true}} {
		var refs []apitypes.Ref
		for _, h := range w.Hops {
			if h.Only && h.Little == x.little && !slices.Contains(refs, h.Router) {
				refs = append(refs, h.Router)
			}
		}
		if len(refs) > 0 {
			out += " " + x.word + " on the way " + name + ": " + refNames(refs) + "."
		}
	}
	return out
}

func differenceTable(d apitypes.PathDifferences, in asked) Table {
	t := Table{Columns: []Column{{Name: "near"}, {Name: "far"}, {Name: "out"}, {Name: "in"}, {Name: "bytes", Show: showAs(apitypes.MeasureBytes)}, {Name: "out_little", Title: "A LITTLE OUT"}, {Name: "in_little", Title: "A LITTLE IN"}}}
	for _, x := range d.Items {
		t.Rows = append(t.Rows, []any{x.Near.Name, x.Far.Name, refNames(x.Out), refNames(x.In), x.Bytes, refNames(x.OutLittle), refNames(x.InLittle)})
	}
	return withNotes(t.orNone("No two sites are known to use different routers for their two ways."), in, d.Info)
}

// orNone puts words first when a list has no rows. The notes about the period and the coverage do not say that it is empty.
func (t Table) orNone(words string) Table {
	if len(t.Rows) == 0 {
		t.Notes = append([]string{words}, t.Notes...)
	}
	return t
}

func withNotes(t Table, in asked, i apitypes.Info) Table {
	t.Notes = append(t.Notes, in.notes(i)...)
	return t
}
