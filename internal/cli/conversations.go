package cli

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
)

func init() { register(groupAsk, newConversations) }

func newConversations(a *App) *cobra.Command {
	var s scope
	var limit int
	var file string
	var oneWay bool
	order := "largest"
	c := &cobra.Command{
		Use:   "conversations",
		Short: "List who talked to whom",
		Long: "List conversations, with both directions in one row and the routers that saw each one.\n" +
			"A direction with - was not seen: its router does not send flows, or is not in the selection.",
		Example: "  flo conversations --host 192.0.2.111 --last 24h\n  flo conversations --search \"192.0.2.111 <-> 198.51.100.14\"\n" +
			"  flo conversations --site S01 --search \">1GB\" --order longest\n  flo conversations --router s01-wan-r01 --one-way",
		Args: cobra.NoArgs,
	}
	s.flags(a, c)
	atMost(c, &limit, "limit", "conversations", 50, maxListed)
	oneOf(c, &order, "order", "the `order` of the conversations (default largest)", "largest", "longest", "newest")
	c.Flags().BoolVar(&oneWay, "one-way", false, "only those of which one direction was seen")
	exportFlag(c, &file)
	c.RunE = func(c *cobra.Command, _ []string) error {
		in, err := s.read(c.Context(), a)
		if err != nil {
			return err
		}
		q := apitypes.ConversationQuery{Selection: in.Selection, Time: in.Time, Direction: apitypes.ConversationQueryDirection(in.Direction), View: apitypes.ConversationQueryView(in.view),
			Order: apitypes.ConversationQueryOrder(order), OneWay: oneWay}
		if file != "" {
			return a.export(c, file, apitypes.ExportRequest{Conversations: q})
		}
		page, err := conversationsOf(c.Context(), a, q, limit)
		if err != nil {
			return err
		}
		return a.Print(page, conversationTable(page, in))
	}
	return c
}

// conversationsOf reads page after page. Each page names the routers to add for its own rows.
func conversationsOf(ctx context.Context, a *App, q apitypes.ConversationQuery, limit int) (apitypes.ConversationPage, error) {
	var last apitypes.ConversationPage
	var routers []apitypes.Ref
	items, err := inPages(limit, 500, func(most int, cursor string) (_ []apitypes.Conversation, _ string, err error) {
		q.Limit, q.Cursor = int64(most), cursor
		last, err = do[apitypes.ConversationPage](ctx, a, http.MethodPost, "/conversations", q)
		for _, r := range last.AddRouter {
			if !slices.Contains(routers, r) {
				routers = append(routers, r)
			}
		}
		return last.Items, last.Next, err
	})
	last.Items, last.AddRouter = distinct(items, &last.Info, func(x apitypes.Conversation) [5]any {
		return [5]any{x.Near.Address, x.Near.Port, x.Far.Address, x.Far.Port, x.Protocol}
	}), routers
	return last, err
}

func conversationTable(p apitypes.ConversationPage, in asked) Table {
	at := showTime(in.zone)
	bytes := showAs(apitypes.MeasureBytes)
	// The names are those of a file of --export (internal/query/exportlists.go): a script reads both.
	t := Table{Columns: []Column{{Name: "start", Show: at}, {Name: "end", Show: at, Data: true}, {Name: "seconds"},
		{Name: "near_address", Title: "NEAR"}, {Name: "near_port", Title: "PORT"}, {Name: "near_name", Data: true}, {Name: "near_site", Title: "SITE"},
		{Name: "far_address", Title: "FAR"}, {Name: "far_port", Title: "PORT"}, {Name: "far_name", Data: true}, {Name: "far_site", Title: "SITE"},
		{Name: "protocol"}, {Name: "category", Title: "APP"}, {Name: "initiator", Title: "STARTED BY"}, {Name: "bytes_in", Title: "IN", Show: bytes}, {Name: "bytes_out", Title: "OUT", Show: bytes},
		{Name: "packets_in", Data: true}, {Name: "packets_out", Data: true}, {Name: "seen_by"}}, Notes: more(len(p.Items), p.Next)}
	for _, x := range p.Items {
		t.Rows = append(t.Rows, []any{x.Start, x.End, seconds(x.Start, x.End), x.Near.Address, x.Near.Port, x.Near.Name, x.Near.Site.Name, x.Far.Address, x.Far.Port, x.Far.Name, x.Far.Site.Name,
			x.ProtocolName, x.Category.Name, string(x.Initiator), known(x.BytesIn), known(x.BytesOut), known(x.PacketsIn), known(x.PacketsOut), seenBy(x.SeenBy)})
	}
	if p.OneWay > 0 {
		t.Notes = append(t.Notes, format.Plural(p.OneWay, "conversation")+" of all that match: only one direction was seen.")
	}
	if len(p.AddRouter) > 0 {
		t.Notes = append(t.Notes, "To see the other direction, select these routers too: "+refNames(p.AddRouter)+".")
	}
	t.Notes = append(t.Notes, in.notes(p.Info)...)
	return t
}

// seenBy names each router once, in the order of the path.
func seenBy(list []apitypes.SeenBy) string {
	var names []string
	have := map[string]bool{}
	for _, s := range list {
		if !have[s.Router.Name] {
			have[s.Router.Name] = true
			names = append(names, s.Router.Name)
		}
	}
	return strings.Join(names, ", ")
}
