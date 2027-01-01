package cli

import (
	"net/http"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
)

// talkerRows are the words for the rows of flo top talkers, and the field of each.
var talkerRows = map[string]struct {
	by    apitypes.TopTalkersQueryBy
	field string
}{"hosts": {apitypes.TopTalkersQueryByHost, "near.host"}, "sites": {apitypes.TopTalkersQueryBySite, "near.site"}, "apps": {apitypes.TopTalkersQueryByApp, "app"}}

// newTopTalkers is a command of flo top.
func newTopTalkers(a *App) *cobra.Command {
	var s scope
	by, limit := "hosts", 0
	c := &cobra.Command{Use: "talkers", Short: "Show who talks the most, in eight short lists", Args: cobra.NoArgs,
		Long: "Show who has the most traffic, who received and who sent the most, and who grew the most. Also show who has the most packets, connections, clients and destinations.\n\n" +
			"A connection is one pair of addresses and ports with its protocol. The clients of a row are the hosts that began one to it. Its destinations are the hosts to which it began one. For an application they are the hosts that began one with it, and those at the other end.",
		Example: "  flo top talkers --last 1h\n  flo top talkers --site S01 --last 24h\n  flo top talkers --by sites --period today --limit 20"}
	s.flags(a, c)
	_ = c.Flags().MarkHidden("view") // refused below
	oneOf(c, &by, "by", "what a `row` is (default hosts)", "hosts", "sites", "apps")
	atMost(c, &limit, "limit", "rows", 10, 50)
	c.RunE = func(c *cobra.Command, _ []string) error {
		if c.Flags().Changed("view") {
			return usage("flo top talkers has no --view: name a router to see what that router saw")
		}
		in, err := s.read(c.Context(), a)
		if err != nil {
			return err
		}
		out, err := do[apitypes.TopTalkers](c.Context(), a, http.MethodPost, "/top-talkers", apitypes.TopTalkersQuery{By: talkerRows[by].by, Limit: int64(limit), Selection: in.Selection, Search: in.Search,
			Time: in.Time, Direction: apitypes.TopTalkersQueryDirection(in.Direction)})
		if err != nil {
			return err
		}
		return a.Print(out, talkerTable(out, talkerRows[by].field, limit, in, a.people()))
	}
	return c
}

// talkerList is one of the eight, with its name and what its numbers are.
type talkerList struct {
	name    string
	measure apitypes.Measure
	apitypes.TalkerList
}

func talkerLists(t apitypes.TopTalkers) []talkerList {
	const bytes, number = apitypes.MeasureBytes, apitypes.MeasureHosts
	return []talkerList{{"volume", bytes, t.Volume}, {"received", bytes, t.Received}, {"sent", bytes, t.Sent}, {"packets", apitypes.MeasurePackets, t.Packets},
		{"connections", number, t.Connections}, {"clients", number, t.Clients}, {"destinations", number, t.Destinations}, {"grew", bytes, t.Grew}}
}

// talkerTable puts the lists below one another. For a person each number has its unit, and the name of a list stands at its first row.
func talkerTable(out apitypes.TopTalkers, field string, limit int, in asked, people bool) Table {
	var keys []apitypes.Row
	lists := talkerLists(out)
	for _, l := range lists {
		for _, r := range l.Rows {
			keys = append(keys, apitypes.Row{Key: []apitypes.Key{r.Key}})
		}
	}
	t := Table{Columns: append([]Column{{Name: "list"}}, keyColumns(field, 0, keys)...)}
	if field == "near.host" {
		t.Columns = append(t.Columns, Column{Name: "server"})
	}
	t.Columns = append(t.Columns, Column{Name: "value"}, Column{Name: "before"})
	for _, l := range lists {
		amount := func(v *float64) any {
			if v == nil || !people {
				return known(v)
			}
			return format.Amount(*v, l.measure)
		}
		for i, r := range l.Rows {
			name := l.name
			if people && i > 0 {
				name = ""
			}
			row := append([]any{name}, keyCells(field, r.Key, people)...)
			if field == "near.host" {
				row = append(row, r.Server.Name)
			}
			before := amount(r.Before)
			if people && l.name != "grew" {
				before = ""
			}
			t.Rows = append(t.Rows, append(row, amount(&r.Value), before))
		}
	}
	t.Notes = append(talkerNotes(out, lists, limit), in.notes(out.Info)...)
	return t
}

func talkerNotes(out apitypes.TopTalkers, lists []talkerList, limit int) (notes []string) {
	of := func(is func(talkerList) string) { // one note for all lists of which the same is true
		said := map[string][]string{}
		var order []string
		for _, l := range lists {
			text := is(l)
			if text != "" && said[text] == nil {
				order = append(order, text)
			}
			said[text] = append(said[text], l.name)
		}
		for _, text := range order {
			names := strings.Join(said[text], ", ")
			notes = append(notes, strings.ToUpper(names[:1])+names[1:]+": "+text)
		}
	}
	of(func(l talkerList) string {
		if len(l.Rows) == 0 && l.Note == "" {
			return "none."
		}
		return l.Note
	})
	of(func(l talkerList) string {
		if l.About {
			return "about, and not exact, because there are very many flow records."
		}
		return ""
	})
	if u := out.Clients.Unstarted; u != nil && *u > 0 {
		notes = append(notes, "Nobody knows who began "+format.Percent(*u)+" of the traffic. It counts for no clients and no destinations.")
	}
	if out.BothEnds {
		notes = append(notes, "Each row has all of its own traffic. What two of them exchange is in both rows, so the rows add up to more than the total.")
	}
	if limit < 50 && slices.ContainsFunc(lists, func(l talkerList) bool { return l.More }) {
		notes = append(notes, "There are more rows. For up to 50 in each list, give a larger --limit.")
	}
	return notes
}
