package cli

import (
	"net/http"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

func init() { register(groupAsk, newSecurity) }

func newSecurity(a *App) *cobra.Command {
	c := &cobra.Command{Use: "security", Short: "Threats and unusual traffic", Long: "The questions of the page Security: who had to do with a watched or threat range, and what looks unusual."}
	c.AddCommand(
		securityList(a, "contacts", "List contacts with watched and threat ranges, and whether the firewall stopped them",
			"Only operators and admins see this list. The verdict comes from which routers saw a contact: it is a sign, and no proof.", contactTable),
		fanOut(a),
		securityList(a, "new-destinations", "List networks that a host contacted for the first time", "flo compares with the stored flows of up to 30 days before the period.", newTable),
		securityList(a, "rare-ports", "List ports in use by 5 hosts or fewer", "A port counts when somebody answers on it. What nobody answers is a scan: see flo security fan-out.", portTable))
	return c
}

// securityList is a command that asks one question about a selection and prints the whole answer.
func securityList[T any](a *App, name, short, long string, table func(T, asked) Table) *cobra.Command {
	var s scope
	c := &cobra.Command{Use: name, Short: short, Long: long, Example: "  flo security " + name + " --last 24h\n  flo security " + name + " --site S01 --period yesterday", Args: cobra.NoArgs}
	s.flags(a, c)
	_ = c.Flags().MarkHidden("view") // securityScope refuses it
	c.RunE = func(c *cobra.Command, _ []string) error {
		in, err := securityScope(c, a, &s)
		if err != nil {
			return err
		}
		out, err := do[T](c.Context(), a, http.MethodPost, "/security/"+name, in.Focus)
		if err != nil {
			return err
		}
		return a.Print(out, table(out, in))
	}
	return c
}

// securityScope reads the selection. These questions have a view of their own: a router in the selection is one that saw the traffic.
func securityScope(c *cobra.Command, a *App, s *scope) (asked, error) {
	if c.Flags().Changed("view") {
		return asked{}, usage("flo security has no --view: it reads the records that each question needs")
	}
	in, err := s.read(c.Context(), a)
	in.view = "counted"
	return in, err
}

func fanOut(a *App) *cobra.Command {
	var s scope
	order := "hosts"
	c := &cobra.Command{Use: "fan-out", Short: "List hosts that contact many others, or send unusually much",
		Long:    "Each host stands there with one hour: the one with the most other hosts, or the one in which it sent the most above its usual value. A low share of answers is the sign of a scan.",
		Example: "  flo security fan-out --last 24h\n  flo security fan-out --site S01 --order bytes", Args: cobra.NoArgs}
	s.flags(a, c)
	_ = c.Flags().MarkHidden("view") // securityScope refuses it
	oneOf(c, &order, "order", "the `order` of the hosts (default hosts)", "hosts", "bytes")
	c.RunE = func(c *cobra.Command, _ []string) error {
		in, err := securityScope(c, a, &s)
		if err != nil {
			return err
		}
		out, err := do[apitypes.FanOuts](c.Context(), a, http.MethodPost, "/security/fan-out", apitypes.FanOutQuery{Selection: in.Selection, Search: in.Search, Time: in.Time,
			Direction: apitypes.FanOutQueryDirection(in.Direction), Order: apitypes.FanOutQueryOrder(order)})
		if err != nil {
			return err
		}
		return a.Print(out, fanTable(out, in))
	}
	return c
}

func contactTable(p apitypes.Contacts, in asked) Table {
	at := showTime(in.zone)
	t := Table{Columns: []Column{{Name: "verdict"}, {Name: "class"}, {Name: "range"}, {Name: "host"}, {Name: "host_name", Data: true}, {Name: "host_site", Title: "SITE"}, {Name: "direction"}, {Name: "far", Title: "ADDRESS"},
		{Name: "bytes", Show: showAs(apitypes.MeasureBytes)}, {Name: "flows"}, {Name: "first", Show: at, Data: true}, {Name: "last", Show: at}, {Name: "why"}, {Name: "reason", Data: true}, {Name: "owner", Data: true}}}
	for _, x := range p.Items {
		t.Rows = append(t.Rows, []any{string(x.Verdict), string(x.Watch.Class), x.Watch.Prefix, x.Host.Address, x.Host.Name, x.Host.Site.Name, string(x.Direction), x.Far.Address, x.Bytes, x.Flows, x.First, x.Last, x.Why, x.Watch.Reason, x.Watch.Owner})
	}
	switch {
	case p.Ranges == 0:
		t.Notes = []string{"No range is watched yet. Operators add them on the page Security."}
	case len(p.Items) == 0:
		t.Notes = []string{"No contact with a watched or threat range is known."}
	}
	t.Notes = append(t.Notes, in.notes(p.Info)...)
	return t
}

func fanTable(p apitypes.FanOuts, in asked) Table {
	bytes := showAs(apitypes.MeasureBytes)
	t := Table{Columns: []Column{{Name: "host"}, {Name: "name"}, {Name: "site"}, {Name: "at", Title: "HOUR", Show: showTime(in.zone)}, {Name: "hosts"}, {Name: "usual_hosts", Title: "USUAL"}, {Name: "ports"},
		{Name: "answered", Show: showShare}, {Name: "bytes", Title: "SENT", Show: bytes}, {Name: "usual_bytes", Title: "USUAL", Show: bytes}}}
	for _, x := range p.Items {
		t.Rows = append(t.Rows, []any{x.Host.Address, x.Host.Name, x.Host.Site.Name, x.At, x.Hosts, known(x.Usual), x.Ports, known(x.Answered), x.Bytes, known(x.UsualBytes)})
	}
	return withNotes(t.orNone("No host stands out."), in, p.Info)
}

func newTable(p apitypes.NewContacts, in asked) Table {
	at := showTime(in.zone)
	t := Table{Columns: []Column{{Name: "host"}, {Name: "name"}, {Name: "site"}, {Name: "network", Title: "NEW TO IT"}, {Name: "kind"}, {Name: "far", Title: "MOST WITH"}, {Name: "app"}, {Name: "bytes", Title: "SENT", Show: showAs(apitypes.MeasureBytes)},
		{Name: "first", Show: at}, {Name: "new_host", Show: showYesNo}}}
	for _, x := range p.Items {
		t.Rows = append(t.Rows, []any{x.Host.Address, x.Host.Name, x.Host.Site.Name, x.Network.Name, x.Network.Kind, x.Far.Address, x.Category.Name, x.Bytes, x.First, x.NewHost})
	}
	if p.ComparedFrom.Equal(p.Info.From) {
		t.Notes = []string{"flo has no older flows to compare with. Choose a period that begins later."}
	} else {
		t.Notes = []string{"Compared with the flows since " + at(p.ComparedFrom) + "."}
	}
	return withNotes(t.orNone("No host is known to have contacted a new network."), in, p.Info)
}

func portTable(p apitypes.RarePorts, in asked) Table {
	t := Table{Columns: []Column{{Name: "protocol"}, {Name: "port"}, {Name: "hosts"}, {Name: "client", Title: "MOST FROM"}, {Name: "client_name", Data: true}, {Name: "server", Title: "TO"}, {Name: "server_name", Data: true},
		{Name: "bytes", Show: showAs(apitypes.MeasureBytes)}, {Name: "first", Show: showTime(in.zone)}}}
	for _, x := range p.Items {
		t.Rows = append(t.Rows, []any{x.ProtocolName, x.Port, x.Hosts, x.Client.Address, x.Client.Name, x.Server.Address, x.Server.Name, x.Bytes, x.First})
	}
	return withNotes(t.orNone("No rare port is known."), in, p.Info)
}
