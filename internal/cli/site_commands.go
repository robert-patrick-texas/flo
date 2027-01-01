package cli

import (
	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

func init() { register(groupDefine, newSite) }

func newSite(a *App) *cobra.Command {
	c := &cobra.Command{
		Use:   "site",
		Short: "Sites, and whose firewall a DMZ or a VPN lies behind",
		Long: "A site can lie behind the firewall of another one, such as a DMZ or the people on a VPN. What it sends then counts only where it arrives from that firewall.\n" +
			"Say it on the web pages, or in the column behind of sites.csv. New flows count by it at once, and stored ones after flo site rebuild. That also gives them the site that their addresses have now.",
	}
	c.AddCommand(siteList(a), a.rebuild(correction{use: "rebuild SITE", kind: apitypes.RebuildKindSite, short: "Count the stored flows of a site again",
		example: "  flo site rebuild DMZ-EAST --from 2026-12-14 --to 2026-12-15 --reason \"It lies behind DC1\""}))
	return c
}

func siteList(a *App) *cobra.Command {
	return listOf(a, "site", "List the sites", "/sites", func(all []apitypes.Site) Table {
		t := Table{Columns: []Column{{Name: "site"}, {Name: "name"}, {Name: "kind"}, {Name: "region"}, {Name: "behind"}, {Name: "routers"}, {Name: "ranges"}, {Name: "enabled", Data: true}, {Name: "source", Data: true}, {Name: "id", Data: true}}}
		for _, x := range all {
			t.Rows = append(t.Rows, []any{x.Code, x.Name, string(x.Kind), x.Region.Name, refNames(x.Behind), x.Routers, x.Ranges, x.Enabled, x.Source, x.Id})
		}
		return t.orNone("There is none. To bring some: flo import sites")
	})
}
