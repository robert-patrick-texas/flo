package cli

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/connect"
)

func init() { register(groupDefine, newFirewall) }

func newFirewall(a *App) *cobra.Command {
	c := &cobra.Command{
		Use:   "firewall",
		Short: "Take the NAT rules out of a firewall configuration",
	}
	c.AddCommand(firewallExtract(a))
	return c
}

// firewallExtract works alone: it reads no options of flo and asks no server, so the people of the firewall can run it on
// a computer of their own.
func firewallExtract(a *App) *cobra.Command {
	return &cobra.Command{
		Use:   "extract CONFIG.xml",
		Short: "Keep only the NAT rules, with the addresses and services that they name",
		Long: "flo learns from the NAT rules which servers are published, and which addresses users get on the Internet.\n" +
			"A whole configuration holds passwords, keys and security rules, so flo takes only the output of this command.\n\n" +
			"Run it where the configuration is. It sends nothing. First look at the table, then write the file with -o json.\n" +
			"It reads the XML configuration of a Palo Alto firewall or of Panorama. Where Panorama manages the firewall, some\n" +
			"rules exist only there: give the effective configuration.",
		Example: "  flo firewall extract running-config.xml\n  flo firewall extract running-config.xml -o json > firewall.json\n  flo import palo-alto firewall.json --plan",
		Args: func(c *cobra.Command, args []string) error {
			if len(args) != 1 {
				return usage("give the file of the configuration\nTo see how: %s --help", c.CommandPath())
			}
			return nil
		},
		RunE: func(_ *cobra.Command, args []string) error {
			f, err := os.Open(args[0])
			if err != nil {
				return err
			}
			defer f.Close()
			x, err := connect.ExtractPaloAlto(f, time.Now())
			if err != nil {
				return err
			}
			return a.Print(x, firewallTable(x))
		},
	}
}

func firewallTable(x *connect.Extract) Table {
	t := Table{Columns: []Column{{Name: "firewall"}, {Name: "rule"}, {Name: "source", Show: short}, {Name: "destination", Show: short}, {Name: "services", Show: short},
		{Name: "source_to", Show: short}, {Name: "destination_to", Show: short}, {Name: "port_to"}}}
	for _, r := range x.Rules {
		var port any
		if r.PortTo != 0 {
			port = int(r.PortTo)
		}
		row := []any{r.Firewall, r.Name}
		for _, list := range [][]string{r.Source, r.Destination, r.Services, r.SourceTo, r.DestinationTo} {
			row = append(row, strings.Join(list, " "))
		}
		t.Rows = append(t.Rows, append(row, port))
	}
	found, notes := x.Suggest()
	t.Notes = append(notes, fmt.Sprintf("flo would suggest %d published ports and %d ranges from these %d rules. A person approves them at the import.", len(found.Servers), len(found.Ranges), len(x.Rules)),
		"This is all that leaves the configuration. To write the file for flo, add -o json.")
	return t
}

// short shows the first of many addresses. The other forms of the output have them all.
func short(cell any) string {
	list := strings.Fields(cell.(string))
	if len(list) > 3 {
		return fmt.Sprintf("%s and %d more", strings.Join(list[:2], ", "), len(list)-2)
	}
	return strings.Join(list, ", ")
}
