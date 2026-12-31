package cli

import (
	"errors"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

func init() { register(groupDefine, newServers) }

const entryForm = "Write an address as on the page Servers, and after it a protocol and ports if you want: \"192.0.2.20 tcp 443 8000-8100\". For one that the Internet may reach at the same address, add \"public\". " +
	"For one with another address outside, add that: \"192.0.2.20 tcp 8443 public at 203.0.113.80 443\"."

func newServers(a *App) *cobra.Command {
	c := &cobra.Command{
		Use:   "servers",
		Short: "Name servers, and say which addresses and ports they have",
		Long: "A server is a name for addresses and ports inside the enterprise, such as Payroll. flo then shows its traffic by that name. The page Servers has the same list, and flo import servers takes a file.\n" +
			"Who uses one address: flo server ADDRESS.",
	}
	c.AddCommand(serversList(a), serversShow(a), serversAdd(a), serversChange(a), serversEnd(a), serversDelete(a))
	return c
}

func (a *App) namedServer(c *cobra.Command, name string) (apitypes.EnterpriseServer, error) {
	names := func(s apitypes.EnterpriseServer) []string { return []string{s.Name, s.Slug} }
	x, err := byName(c.Context(), a, "/enterprise-servers", nil, "server", name, names)
	if err != nil { // one that has ended is in a list of its own
		if ended, no := byName(c.Context(), a, "/enterprise-servers", url.Values{"ended": {"true"}}, "server", name, names); no == nil {
			return ended, nil
		}
	}
	return x, err
}

func serverPath(x apitypes.EnterpriseServer) string {
	return "/enterprise-servers/" + strconv.FormatInt(x.Id, 10)
}

func serversList(a *App) *cobra.Command {
	var find, site, public string
	var ended bool
	c := &cobra.Command{
		Use: "list", Short: "List the servers", Example: "  flo servers list --site DC1\n  flo servers list --public finding", Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			q := url.Values{}
			for name, value := range map[string]string{"find": find, "public": public} {
				if value != "" {
					q.Set(name, value)
				}
			}
			if ended {
				q.Set("ended", "true")
			}
			if site != "" {
				s, err := a.site(c.Context(), site)
				if err != nil {
					return err
				}
				q.Set("site", strconv.FormatInt(s.Id, 10))
			}
			chosen := len(q) > 0
			all, err := pages[apitypes.EnterpriseServer](c.Context(), a, "/enterprise-servers", q, everything)
			if err != nil {
				return err
			}
			t := Table{Columns: []Column{{Name: "server"}, {Name: "addresses", Title: "INSIDE"}, {Name: "public"}, {Name: "sites"}, {Name: "organization"}, {Name: "bytes_day", Title: "PAST DAY", Show: showBytes}, {Name: "source"},
				{Name: "reached", Title: "REACHED, NOT PUBLIC", Show: showCount}, {Name: "counting", Data: true}, {Name: "slug", Data: true}, {Name: "note", Data: true}, {Name: "id", Data: true}}}
			found := false
			for _, x := range all.Items {
				t.Rows = append(t.Rows, serverRow(x))
				found = found || x.Reached != nil && *x.Reached > 0
			}
			if found {
				t.Notes = append(t.Notes, "Clients on the Internet reached a server that is not marked as public. Look at the firewall, or say that it is public.")
			}
			if slices.ContainsFunc(all.Items, func(x apitypes.EnterpriseServer) bool { return x.Counting }) {
				t.Notes = append(t.Notes, recounts)
			}
			none := "No server is in use. To add one: flo servers add."
			if chosen {
				none = "No server is like that."
			}
			if !ended {
				none += " To see those that have ended: flo servers list --ended"
			}
			return a.Print(all, t.orNone(none))
		},
	}
	c.Flags().StringVar(&find, "find", "", "only those with this `text` in a name, or in what flo knows of an address")
	c.Flags().StringVar(&site, "site", "", "only those with an address at this `site`, by code")
	offer(c, "site", suggestions(a, "site"))
	oneOf(c, &public, "public", "only those that the Internet may reach (`yes`), may not (no), or reached all the same (finding)", "yes", "no", "finding")
	c.Flags().BoolVar(&ended, "ended", false, "those that have ended")
	return c
}

const recounts = "A server changed, and flo counts the stored days again. Until then an amount can be that of before."

// serverRow is a server in one line.
func serverRow(x apitypes.EnterpriseServer) []any {
	var inside, public []string
	sites := map[string]bool{}
	organization := ""
	for i, e := range x.Entries {
		if text := settings.PartText(settings.Typed(e)); !slices.Contains(inside, text) {
			inside = append(inside, text)
		}
		switch e.Public {
		case "same":
			public = append(public, e.Range)
		case "other":
			public = append(public, endpoint(e.PublicAddress, e.PublicPort))
		}
		sites[e.Site.Name] = true
		if i == 0 {
			organization = e.Organization.Name
		}
	}
	return []any{x.Name, format.Some(inside, 2), word(format.Some(public, 2)), word(strings.Join(slices.Sorted(maps.Keys(sites)), ", ")), word(organization), known(x.BytesDay), x.Source, known(x.Reached), x.Counting, x.Slug, x.Note, x.Id}
}

func serversShow(a *App) *cobra.Command {
	return &cobra.Command{
		Use: "show SERVER", Short: "Show a server with its addresses", Long: "Show each address of a server, and what flo knows of it: that comes from the address ranges and the names of hosts.",
		Example: "  flo servers show Payroll", Args: cobra.ExactArgs(1), ValidArgsFunction: suggestions(a, "server"),
		RunE: func(c *cobra.Command, args []string) error {
			x, err := a.namedServer(c, args[0])
			if err != nil {
				return err
			}
			return a.showServer(c, x)
		},
	}
}

func (a *App) showServer(c *cobra.Command, x apitypes.EnterpriseServer) error {
	zone, err := a.zone(c.Context())
	if err != nil {
		return err
	}
	at := showTime(zone)
	t := Table{Columns: []Column{{Name: "address"}, {Name: "public"}, {Name: "site"}, {Name: "organization"}, {Name: "label"}, {Name: "function"}, {Name: "tags"}, {Name: "host_name"}, {Name: "source"}}}
	for _, e := range x.Entries {
		public := string(e.Public)
		if e.Public == "other" {
			public = "at " + endpoint(e.PublicAddress, e.PublicPort)
		} else if e.Public == "same" {
			public = "at this address"
		}
		var tags []string
		for _, k := range slices.Sorted(maps.Keys(e.Tags)) {
			tags = append(tags, k+"="+e.Tags[k])
		}
		t.Rows = append(t.Rows, []any{settings.PartText(settings.Typed(e)), public, e.Site.Name, word(e.Organization.Name), word(e.Label.Name), word(e.Function), word(strings.Join(tags, " ")), word(e.HostName), e.Source})
	}
	about := x.Name + ". In a search: server:" + x.Slug
	if x.Note != "" {
		about += ". " + x.Note
	}
	t.Notes = append(t.Notes, about)
	if !x.From.IsZero() {
		t.Notes = append(t.Notes, "It holds from "+at(x.From)+" on.")
	}
	if !x.To.IsZero() {
		t.Notes = append(t.Notes, "It ends at "+at(x.To)+".")
	}
	switch {
	case x.CountedSince == nil:
		t.Notes = append(t.Notes, "Its traffic is not counted yet.")
	case x.BytesDay != nil:
		t.Notes = append(t.Notes, "Traffic of the past day: "+showBytes(*x.BytesDay)+". It is counted since "+at(*x.CountedSince)+".")
	}
	if x.Reached != nil && *x.Reached > 0 {
		t.Notes = append(t.Notes, format.Plural(*x.Reached, "client")+" on the Internet reached an address of it that is not marked as public.")
	}
	if x.Counting {
		t.Notes = append(t.Notes, recounts)
	}
	return a.Print(x, t.orNone("It has no address."))
}

// readsEntry gives what an option for addresses does with each one that a person types.
func readsEntry(to *[]apitypes.ServerEntryInput) func(string) error {
	return func(text string) error {
		e, err := settings.ReadEntry(text)
		if err != nil {
			return err
		}
		if _, wrong := settings.ServerEntries([]apitypes.ServerEntryInput{e}); len(wrong) > 0 {
			return errors.New(wrong[0].Message)
		}
		*to = append(*to, e)
		return nil
	}
}

// saveServer adds or changes a server, or shows only what that would do.
func (a *App) saveServer(c *cobra.Command, method, path string, in apitypes.EnterpriseServerInput, dry bool) error {
	if dry {
		if strings.Contains(path, "?") {
			path += "&dry_run=true"
		} else {
			path += "?dry_run=true"
		}
		effect, err := do[apitypes.Effect](c.Context(), a, method, path, in)
		if err != nil {
			return err
		}
		return a.Print(effect, Table{Columns: []Column{{Name: "server"}, {Name: "addresses"}}, Rows: [][]any{{in.Name, len(in.Entries)}}, Notes: append(effectNotes(effect), "Nothing is changed.")})
	}
	x, err := do[apitypes.EnterpriseServer](c.Context(), a, method, path, in)
	if err != nil {
		return err
	}
	return a.showServer(c, x)
}

// moment reads a time that a person types. "" is the zero time.
func (a *App) moment(c *cobra.Command, text string) (time.Time, error) {
	if text == "" {
		return time.Time{}, nil
	}
	zone, err := a.zone(c.Context())
	if err != nil {
		return time.Time{}, err
	}
	at, ok := model.ReadMoment(text, a.clock(), zone)
	if !ok {
		return at, noTime(text)
	}
	return at, nil
}

func serversAdd(a *App) *cobra.Command {
	in := apitypes.EnterpriseServerInput{}
	var since string
	var dry bool
	c := &cobra.Command{
		Use: "add NAME", Short: "Add a server", Long: "Add a server with its addresses. " + entryForm + "\n\nflo then counts the days again that still have flow records, so the server has them too.",
		Example: "  flo servers add Payroll --address \"192.0.2.20 tcp 443\" --address \"2001:db8:1::20 tcp 443 public\"\n  flo servers add \"Partner portal\" --address \"192.0.2.215 tcp 8443 public at 203.0.113.80 443\" --dry-run",
		Args:    cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			if len(in.Entries) == 0 {
				return usage("give --address, once for each address or range")
			}
			in.Name = args[0]
			var err error
			if in.From, err = a.moment(c, since); err != nil {
				return err
			}
			return a.saveServer(c, http.MethodPost, "/enterprise-servers", in, dry)
		},
	}
	c.Flags().Func("address", "an `address` or a range, with ports if you want. It can stand several times", readsEntry(&in.Entries))
	c.Flags().StringVar(&in.Note, "note", "", "a `text` about it")
	c.Flags().StringVar(&since, "since", "", "the `time` from which on it has these addresses (default always)")
	c.Flags().BoolVar(&dry, "dry-run", false, "only show what would happen")
	return c
}

// written gives a server as it is saved.
func written(x apitypes.EnterpriseServer) apitypes.EnterpriseServerInput {
	in := apitypes.EnterpriseServerInput{Name: x.Name, Note: x.Note, From: x.From, To: x.To, Entries: []apitypes.ServerEntryInput{}}
	for _, e := range x.Entries {
		in.Entries = append(in.Entries, settings.Typed(e))
	}
	return in
}

func serversChange(a *App) *cobra.Command {
	var more []apitypes.ServerEntryInput
	var remove []string
	var name, note, since string
	var dry bool
	c := &cobra.Command{
		Use: "change SERVER", Short: "Change the name, the note or the addresses of a server", Long: "Change what the options name, and nothing else. " + entryForm + "\n\nA public address that goes is ended, so older flows keep it.",
		Example: "  flo servers change Payroll --add \"192.0.2.21 tcp 443\" --remove 192.0.2.20\n  flo servers change Payroll --name \"Payroll system\"",
		Args:    cobra.ExactArgs(1), ValidArgsFunction: suggestions(a, "server"),
		RunE: func(c *cobra.Command, args []string) error {
			if c.Flags().NFlag() == 0 || !slices.ContainsFunc([]string{"add", "remove", "name", "note", "since"}, c.Flags().Changed) {
				return usage("say what to change: --add, --remove, --name, --note or --since")
			}
			x, err := a.namedServer(c, args[0])
			if err != nil {
				return err
			}
			in := written(x)
			for _, text := range remove {
				had := len(in.Entries)
				in.Entries = slices.DeleteFunc(in.Entries, func(e apitypes.ServerEntryInput) bool {
					return e.Range == text || settings.PartText(e) == text || settings.EntryText(e) == text
				})
				if len(in.Entries) == had {
					return usage("%s has no address %q. To see them: flo servers show %q", x.Name, text, x.Name)
				}
			}
			in.Entries = append(in.Entries, more...)
			if name != "" {
				in.Name = name
			}
			if note != "" {
				in.Note = note
			}
			if since != "" {
				if in.From, err = a.moment(c, since); err != nil {
					return err
				}
			}
			return a.saveServer(c, http.MethodPut, serverPath(x)+"?revision="+strconv.FormatInt(x.Revision, 10), in, dry)
		},
	}
	c.Flags().Func("add", "one more `address` or range, with ports if you want. It can stand several times", readsEntry(&more))
	c.Flags().Func("remove", "an `address` that goes, as flo servers show writes it, or without its ports for all of them. It can stand several times", func(text string) error {
		if text = strings.Join(strings.Fields(text), " "); text == "" {
			return errors.New("is empty: write an address, such as 192.0.2.20")
		}
		remove = append(remove, text)
		return nil
	})
	c.Flags().StringVar(&name, "name", "", "another `name`")
	c.Flags().StringVar(&note, "note", "", "another `text` about it")
	c.Flags().StringVar(&since, "since", "", "the `time` from which on it has these addresses")
	c.Flags().BoolVar(&dry, "dry-run", false, "only show what would happen")
	return c
}

func serversEnd(a *App) *cobra.Command {
	var at string
	var undo bool
	c := &cobra.Command{
		Use: "end SERVER", Short: "End a server, and keep its older traffic under its name", Long: "End a server now or at a time. Its public addresses end with it. Flows from before keep its name.",
		Example: "  flo servers end Payroll\n  flo servers end Payroll --at 2026-12-31\n  flo servers end Payroll --undo", Args: cobra.ExactArgs(1), ValidArgsFunction: suggestions(a, "server"),
		RunE: func(c *cobra.Command, args []string) error {
			if undo && at != "" {
				return usage("give --at or --undo, and not both")
			}
			x, err := a.namedServer(c, args[0])
			if err != nil {
				return err
			}
			in := written(x)
			if in.To, err = a.moment(c, at); err != nil {
				return err
			}
			if at == "" && !undo {
				in.To = a.clock()
			}
			return a.saveServer(c, http.MethodPut, serverPath(x)+"?revision="+strconv.FormatInt(x.Revision, 10), in, false)
		},
	}
	c.Flags().StringVar(&at, "at", "", "the `time` (default now)")
	c.Flags().BoolVar(&undo, "undo", false, "let it go on")
	return c
}

func serversDelete(a *App) *cobra.Command {
	var yes bool
	c := &cobra.Command{
		Use: "delete SERVER", Short: "Delete a server for good", Long: "Delete a server for good. Its traffic has no name then. To keep that, use flo servers end.",
		Example: "  flo servers delete Payroll", Args: cobra.ExactArgs(1), ValidArgsFunction: suggestions(a, "server"),
		RunE: func(c *cobra.Command, args []string) error {
			if err := a.canAsk(yes, ""); err != nil {
				return err
			}
			x, err := a.namedServer(c, args[0])
			if err != nil {
				return err
			}
			if err := a.agree(c.Context(), yes, "Delete the server "+x.Name+" with all its addresses for good?"); err != nil {
				return err
			}
			if err := send(c.Context(), a, http.MethodDelete, serverPath(x)+"?revision="+strconv.FormatInt(x.Revision, 10), nil); err != nil {
				return err
			}
			return a.Say("The server " + x.Name + " is deleted.")
		},
	}
	yesFlag(c, &yes)
	return c
}
