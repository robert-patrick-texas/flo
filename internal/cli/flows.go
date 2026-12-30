package cli

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func init() { register(groupAsk, newFlows) }

// maxListed is the most rows that a list holds in memory. --export has no such limit.
const maxListed = 10_000

func newFlows(a *App) *cobra.Command {
	var s scope
	var limit int
	var file string
	order := "newest"
	c := &cobra.Command{
		Use:   "flows",
		Short: "List stored flow records",
		Long:  "List flow records one by one, as the routers sent them. Each one says whether it counts, and which application it is.",
		Example: "  flo flows --host 192.0.2.25 --last 15m --output json\n  flo flows --site S01 --port 445 --order largest --limit 20\n" +
			"  flo flows --router s01-wan-r01 --view all --last 5m\n  flo flows --site S01 --search \">100MB\"\n  flo flows --app backup --period yesterday --export backup.csv",
		Args: cobra.NoArgs,
	}
	s.flags(a, c, "all")
	atMost(c, &limit, "limit", "records", 100, maxListed)
	oneOf(c, &order, "order", "the `order` of the records (default newest)", "newest", "oldest", "largest", "longest")
	exportFlag(c, &file)
	c.AddCommand(flowsRemove(a))
	c.RunE = func(c *cobra.Command, _ []string) error {
		in, err := s.read(c.Context(), a)
		if err != nil {
			return err
		}
		q := apitypes.FlowQuery{Selection: in.Selection, Time: in.Time, Direction: apitypes.FlowQueryDirection(in.Direction), View: apitypes.FlowQueryView(in.view), Order: apitypes.FlowQueryOrder(order)}
		if file != "" {
			return a.export(c, file, apitypes.ExportRequest{Flows: q})
		}
		page, err := flowsOf(c.Context(), a, q, limit)
		if err != nil {
			return err
		}
		return a.Print(page, flowTable(page, in))
	}
	return c
}

// flowsOf reads page after page. The first page fixes the period, and the cursor keeps it.
func flowsOf(ctx context.Context, a *App, q apitypes.FlowQuery, limit int) (apitypes.FlowPage, error) {
	var last apitypes.FlowPage
	items, err := inPages(limit, 1000, func(most int, cursor string) (_ []apitypes.FlowRecord, _ string, err error) {
		q.Limit, q.Cursor = int64(most), cursor
		last, err = do[apitypes.FlowPage](ctx, a, http.MethodPost, "/flows", q)
		return last.Items, last.Next, err
	})
	last.Items = items
	return last, err
}

func flowTable(p apitypes.FlowPage, in asked) Table {
	at := showTime(in.zone)
	bytes, packets := showAs(apitypes.MeasureBytes), showAs(apitypes.MeasurePackets)
	// The names are those of a file of --export (internal/query/exportlists.go): a script reads both.
	t := Table{Columns: []Column{{Name: "start", Show: at}, {Name: "end", Show: at, Data: true}, {Name: "seconds"},
		{Name: "src_address", Title: "SOURCE"}, {Name: "src_port", Title: "PORT"}, {Name: "src_name", Data: true}, {Name: "src_site", Title: "SITE"},
		{Name: "dst_address", Title: "DESTINATION"}, {Name: "dst_port", Title: "PORT"}, {Name: "dst_name", Data: true}, {Name: "dst_site", Title: "SITE"},
		{Name: "protocol"}, {Name: "bytes", Show: bytes}, {Name: "packets", Show: packets}, {Name: "category", Title: "APP"}, {Name: "router"}, {Name: "mark"},
		{Name: "in_interface", Data: true}, {Name: "out_interface", Data: true}, {Name: "in_role", Data: true}, {Name: "next_hop", Data: true}, {Name: "tcp_flags", Data: true},
		{Name: "dscp", Data: true}, {Name: "vrf", Data: true}, {Name: "initiator", Data: true}, {Name: "tags", Data: true}, {Name: "router_app", Data: true}, {Name: "why_mark", Data: true}, {Name: "why_category", Data: true}},
		Notes: append(more(len(p.Items), p.Next), in.notes(p.Info)...)}
	if len(p.Items) == 0 && slices.ContainsFunc(in.Selection, func(x model.Term) bool { return x.Op == apitypes.TermOpOver }) {
		t.Notes = append(t.Notes, "A size or a duration is that of one record here, and a router reports a long conversation in many. For whole conversations: flo conversations")
	}
	for _, r := range p.Items {
		t.Rows = append(t.Rows, []any{r.Start, r.End, seconds(r.Start, r.End), r.Src.Address, r.Src.Port, r.Src.Name, r.Src.Site.Name, r.Dst.Address, r.Dst.Port, r.Dst.Name, r.Dst.Site.Name,
			r.ProtocolName, r.Bytes, r.Packets, r.Category.Name, r.Router.Name, string(r.Mark), r.InInterface.Name, r.OutInterface.Name, r.InRole, r.NextHop, r.TcpFlags,
			r.Dscp, r.Vrf, string(r.Initiator), refNames(r.Tags), r.RouterApp, r.WhyMark, r.WhyCategory})
	}
	return t
}

// more says what a list leaves out.
func more(rows int, next string) []string {
	switch {
	case rows == 0:
		return []string{"Nothing matches."}
	case next == "":
		return nil
	}
	return []string{"There are more. Give a larger --limit, or write all of them to a file with --export."}
}

func refNames(refs []apitypes.Ref) string {
	var names []string
	for _, r := range refs {
		names = append(names, r.Name)
	}
	return strings.Join(names, ", ")
}

// seconds is the length of a flow or a conversation.
func seconds(from, to time.Time) float64 {
	return float64(to.Sub(from).Round(time.Millisecond).Milliseconds()) / 1000 // Seconds() adds two parts, and gives 1.7269999999999999
}
