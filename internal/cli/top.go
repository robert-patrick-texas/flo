package cli

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func init() {
	register(groupAsk, newTop)
	register(groupAsk, newCompare)
}

// things are the usual words for the fields of a ranking. Any field of contract/query.md that can stand in group_by works too.
var things = []struct{ word, field string }{
	{"apps", "app"}, {"hosts", "near.host"}, {"sites", "near.site"}, {"regions", "near.region"}, {"organizations", "near.organization"}, {"labels", "near.label"},
	{"ranges", "near.range"}, {"conversations", "conversation"}, {"services", "service"}, {"protocols", "protocol"}, {"destinations", "far.host"}, {"groups", "group"},
	{"providers", "far.provider"}, {"networks", "far.as"}, {"tags", "tag"}, {"dscp", "dscp"}, {"routers", "router"}, {"interfaces", "interface"},
	{"circuits", "circuit"}, {"carriers", "carrier"}, {"hours", "hour"}, {"weekdays", "weekday"}, {"data-centers", centers},
}

// centers is the data center on the way. The hubs themselves say it, so it needs the view of their interfaces, and a site beside it.
const centers = "data_center"

// ofRouters are the fields that only the records of a chosen router fill. The router that counts the traffic into a site
// stands in a data center, so a ranking of all circuits by counted traffic would leave most of it out.
var ofRouters = []string{"interface", "circuit", "carrier", "role"}

func thingWords() []string {
	var out []string
	for _, t := range things {
		out = append(out, t.word)
	}
	return out
}

// columnsOf reads "sites,apps" or "near.site,app".
func columnsOf(typed string) ([]string, error) {
	var out []string
	for word := range strings.SplitSeq(typed, ",") {
		field := word
		if i := slices.IndexFunc(things, func(t struct{ word, field string }) bool { return t.word == word }); i >= 0 {
			field = things[i].field
		}
		if _, f, ok := model.FindField(field); !ok || !f.Group {
			return nil, usage("flo has no ranking of %q. It has: %s", word, strings.Join(thingWords(), ", "))
		}
		if slices.ContainsFunc(out, func(f string) bool { return columnName(f) == columnName(field) }) {
			return nil, usage("%s is there twice: name each column once", word)
		}
		out = append(out, field)
	}
	if slices.Contains(out, centers) && !slices.Contains(out, "near.site") {
		out = append([]string{"near.site"}, out...)
	}
	if len(out) > 4 {
		return nil, usage("a ranking has 4 columns at most")
	}
	return out, nil
}

// ranking is the question of top and compare. The two differ only in what stands there when nothing is typed.
type ranking struct {
	scope
	limit                   int
	order, measure, against string
	minimum                 float64
	withFrom, withTo        string
	file                    string
}

var thingsHelp = "WHAT is one of: " + strings.Join(thingWords(), ", ") + ".\ndata-centers shows each site with the data center on its way."

func newTop(a *App) *cobra.Command {
	r := new(ranking)
	c := &cobra.Command{
		Use:   "top WHAT",
		Short: "Rank what uses the network",
		Long: "Show the hosts, applications, sites or other things with the most traffic. Join two with a comma to rank pairs.\n\n" + thingsHelp +
			"\nA field of the API works too, such as far.site.",
		Example: "  flo top hosts --site S01 --last 1h\n  flo top apps --site S01 --last 1h --with yesterday\n  flo top sites,apps --period today --limit 20\n" +
			"  flo top circuits --router s01-wan-r01 --measure bits_per_second\n  flo top hosts --app backup --last 7d --export hosts.csv",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: cobra.FixedCompletions(thingWords(), cobra.ShellCompDirectiveNoFileComp),
	}
	r.flags(a, c, "both")
	c.RunE = func(c *cobra.Command, args []string) error { return r.run(c, a, args[0]) }
	return c
}

func newCompare(a *App) *cobra.Command {
	r := new(ranking)
	c := &cobra.Command{
		Use:   "compare WHAT",
		Short: "Show what changed between two periods",
		Long:  "Compare a period with another one of the same length, and rank by the largest change.\n\n" + thingsHelp,
		Example: "  flo compare apps --site S01 --last 1h --with yesterday\n  flo compare hosts --circuit \"S01 main\" --from 10:00 --to 11:00 --with previous\n" +
			"  flo compare sites --from 2026-12-14 --to 2026-12-15 --with-from 2026-12-07 --with-to 2026-12-08",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: cobra.FixedCompletions(thingWords(), cobra.ShellCompDirectiveNoFileComp),
	}
	r.flags(a, c, "change")
	r.against = "yesterday"
	c.RunE = func(c *cobra.Command, args []string) error { return r.run(c, a, args[0]) }
	return c
}

// others are the periods to compare with, in the words that people use.
var others = map[string]apitypes.CompareWith{"previous": apitypes.CompareWithPrevious, "yesterday": apitypes.CompareWithDayBefore, "last-week": apitypes.CompareWithWeekBefore}

func (r *ranking) flags(a *App, c *cobra.Command, order string) {
	r.scope.flags(a, c)
	atMost(c, &r.limit, "limit", "rows", 10, 500)
	r.order = order
	oneOf(c, &r.order, "order", "the `order` of the rows (default "+order+")", "both", "in", "out", "change", "grew", "change_percent", "name")
	r.measure = "bytes"
	oneOf(c, &r.measure, "measure", "the `measure` (default bytes)", "bytes", "bits_per_second", "packets", "packets_per_second", "flows", "hosts")
	oneOf(c, &r.against, "with", "compare with this `period`: the one just before, or the same time a day or a week before", "previous", "yesterday", "last-week")
	c.Flags().StringVar(&r.withFrom, "with-from", "", "start `time` of the other period, in place of --with")
	c.Flags().StringVar(&r.withTo, "with-to", "", "end `time` of the other period, not included")
	c.Flags().Func("minimum", "leave out rows below this many `bytes` in both periods, such as 1GB", func(s string) (err error) {
		r.minimum, err = bytesOf(s)
		return err
	})
	exportFlag(c, &r.file)
}

func (r *ranking) run(c *cobra.Command, a *App, what string) error {
	columns, err := columnsOf(what)
	if err != nil {
		return err
	}
	if slices.Contains(columns, "hour") && !c.Flags().Changed("limit") {
		r.limit = 24 * 7 // a day has more hours than a usual list has rows
	}
	q := apitypes.Query{Kind: apitypes.QueryKindRanking, GroupBy: columns, Limit: int64(r.limit), Order: apitypes.QueryOrder(r.order), Measure: apitypes.Measure(r.measure), Minimum: r.minimum}
	compares := r.against != "" || r.withFrom != ""
	switch {
	case c.Flags().Changed("with") && (r.withFrom != "" || r.withTo != ""):
		return usage("give --with, or --with-from and --with-to")
	case (r.withFrom == "") != (r.withTo == ""):
		return usage("give both --with-from and --with-to")
	case !compares && slices.Contains([]string{"change", "grew", "change_percent"}, r.order):
		return usage("give --with too: the order %s is about two periods", r.order)
	case !compares && c.Flags().Changed("minimum"):
		return usage("give --with too: --minimum is about two periods")
	case compares && r.measure == "hosts" && r.direction == "both":
		return usage("give --direction in or --direction out to compare numbers of hosts: a host can be in both, so they are never added")
	}
	in, err := r.read(c.Context(), a)
	if err != nil {
		return err
	}
	if q.Compare, err = r.other(c, a, in); err != nil {
		return err
	}
	if slices.Contains(columns, centers) && r.view == "counted" {
		in.view = "interface"
	}
	if slices.ContainsFunc(columns, func(f string) bool { return slices.Contains(ofRouters, f) }) && !in.namesRouter() {
		return usage("name a router for this ranking, such as --router s01-wan-r01, or give --search role:wan. Without one, most of the traffic into the sites would be missing")
	}
	q.Selection, q.Time, q.Direction, q.View = in.Selection, in.Time, apitypes.QueryDirection(in.Direction), apitypes.QueryView(in.view)
	if r.file != "" {
		return a.export(c, r.file, apitypes.ExportRequest{Query: q})
	}
	answer, err := do[apitypes.Answer](c.Context(), a, http.MethodPost, "/query", q)
	if err != nil {
		return err
	}
	return a.Print(answer, rankTable(answer, q, in, a.people()))
}

// other gives the period to compare with. It must be as long as the first one: else the change is only that of the length.
func (r *ranking) other(c *cobra.Command, a *App, in asked) (apitypes.Compare, error) {
	if r.withFrom == "" {
		return apitypes.Compare{With: others[r.against]}, nil
	}
	p := period{from: r.withFrom, to: r.withTo}
	t, from, to, err := p.read(c.Context(), a)
	if err != nil {
		return apitypes.Compare{}, err
	}
	if !sameLength(in.ends, [2]time.Time{from, to}, in.zone) {
		long := in.ends[1].Sub(in.ends[0])
		return apitypes.Compare{}, usage("the two periods must have the same length. The first has %s, and the other one %s. To compare with as much: --with-to %s",
			span(long.Round(time.Second)), span(to.Sub(from).Round(time.Second)), from.Add(long).In(in.zone).Format("2006-01-02T15:04:05"))
	}
	return apitypes.Compare{With: apitypes.CompareWithPeriod, Period: t}, nil
}

// figures gives the cells of the numbers of a row, and their columns.
type figures struct {
	q       apitypes.Query
	compare bool
}

func (f figures) columns() []Column {
	show := showAs(f.q.Measure)
	var out []Column
	switch f.q.Direction {
	case apitypes.QueryDirectionIn:
		out = []Column{{Name: "in", Show: show}}
	case apitypes.QueryDirectionOut:
		out = []Column{{Name: "out", Show: show}}
	default:
		out = []Column{{Name: "in", Show: show}, {Name: "out", Show: show}}
		if f.q.Measure != apitypes.MeasureHosts {
			out = append(out, Column{Name: "both", Show: show})
		}
	}
	if f.compare {
		out = append(out, Column{Name: "before", Show: show}, Column{Name: "change", Show: showSigned(f.q.Measure)}, Column{Name: "change_percent", Title: "CHANGE %", Show: showChange})
	}
	return out
}

func showChange(v any) string {
	if text, ok := v.(string); ok {
		return text
	}
	p := number(v) / 100
	if p < 0 {
		return "-" + format.Percent(-p)
	}
	return sign(p) + format.Percent(p)
}

func (f figures) cells(r apitypes.Row, people bool) []any {
	now, before := f.both(r.In, r.Out), f.both(r.BeforeIn, r.BeforeOut)
	var out []any
	switch f.q.Direction {
	case apitypes.QueryDirectionIn:
		out = []any{known(r.In)}
	case apitypes.QueryDirectionOut:
		out = []any{known(r.Out)}
	default:
		out = []any{known(r.In), known(r.Out)}
		if f.q.Measure != apitypes.MeasureHosts {
			out = append(out, known(now))
		}
	}
	if !f.compare {
		return out
	}
	out = append(out, known(before))
	switch {
	case now == nil || before == nil:
		return append(out, nil, nil)
	case *before > 0:
		return append(out, *now-*before, (*now-*before) / *before * 100)
	case *now > 0 && people:
		return append(out, *now, "new")
	}
	return append(out, *now-*before, nil)
}

// both adds in and out. It is not known when one of them is not, and different hosts are never added: one can stand on both sides.
func (f figures) both(in, out *float64) *float64 {
	switch {
	case f.q.Direction == apitypes.QueryDirectionIn:
		return in
	case f.q.Direction == apitypes.QueryDirectionOut:
		return out
	case in == nil || out == nil || f.q.Measure == apitypes.MeasureHosts:
		return nil
	}
	return new(*in + *out)
}

func rankTable(answer apitypes.Answer, q apitypes.Query, in asked, people bool) Table {
	f := figures{q, q.Compare.With != ""}
	var t Table
	for i, field := range q.GroupBy {
		t.Columns = append(t.Columns, keyColumns(field, i, answer.Rows)...)
	}
	keys := len(t.Columns)
	t.Columns = append(t.Columns, f.columns()...)
	for _, r := range answer.Rows {
		var row []any
		for i, field := range q.GroupBy {
			row = append(row, keyCells(field, r.Key[i], people)...)
		}
		t.Rows = append(t.Rows, append(row, f.cells(r, people)...))
	}
	last := func(name string, r apitypes.Row) {
		cells := f.cells(r, people)
		if people {
			row := make([]any, keys, keys+len(cells))
			for i := range row {
				row[i] = ""
			}
			row[0] = name
			t.Rows = append(t.Rows, append(row, cells...))
			return
		}
		var said []string
		for i, c := range f.columns() {
			said = append(said, c.cell(cells[i])+" "+strings.ReplaceAll(c.Name, "_", " "))
		}
		t.Notes = append(t.Notes, name+": "+strings.Join(said, ", "))
	}
	if answer.Rest.Count > 0 {
		last("All others ("+format.Count(float64(answer.Rest.Count))+")", answer.Rest.Row)
	}
	last("Total", answer.Total)
	t.Notes = append(t.Notes, rankNotes(answer, q, in)...)
	return t
}

func rankNotes(answer apitypes.Answer, q apitypes.Query, in asked) []string {
	out := in.notes(answer.Info)
	if c := answer.Info.Coverage; c.Status == apitypes.CoverageStatusNone && len(answer.Rows) > 0 { // no counting router reported, and flows came
		out[slices.Index(out, format.Covered(c)+".")] = "These amounts are a part of the traffic, and nobody knows how large a part."
	}
	if answer.Rest.Count == 0 && int64(len(answer.Rows)) >= q.Limit && slices.ContainsFunc(q.GroupBy, func(f string) bool { return f == "hour" || f == "weekday" }) {
		out = append(out, "There can be more rows, and flo-api cannot add them up. Give a larger --limit.") // a rate has no rest here
	}
	if slices.Contains(q.GroupBy, centers) {
		out = append(out, "Traffic that crosses two data centers stands in both rows, so the total is that of the rows.")
	}
	if len(in.Selection) == 0 && in.view == "counted" && q.Measure != apitypes.MeasureHosts && slices.ContainsFunc(q.GroupBy, func(f string) bool { return strings.HasPrefix(f, "near.") }) {
		out = append(out, "Traffic between two sites stands at the field site, or at its sender where both are of one kind. Choose one, such as --site S02, to see all that it received.")
	}
	if slices.Contains(q.GroupBy, "tag") {
		out = append(out, "A flow can have several tags, so the rows can add up to more than the total.")
	}
	if slices.Contains(q.GroupBy, "router") && in.view == "counted" {
		out = append(out, "Each flow stands in the row of the router that counted it. Traffic into a site is counted where it enters, often in a data center.")
	}
	if q.Measure == apitypes.MeasureHosts {
		out = append(out, "These are different hosts at the other end. Never add two of these numbers.")
	}
	if q.Compare.With == "" {
		return out
	}
	b := answer.Before
	at := showTime(in.zone)
	out = append(out, fmt.Sprintf("Before: from %s to %s. %s.", at(b.From), at(b.To), format.Covered(b.Coverage)))
	out = append(out, coverageNotes(b.Coverage, in.zone)[1:]...)
	if format.Unsure(answer.Info.Coverage, b.Coverage) {
		out = append(out, "The changes are not sure: less than 99% of one of the two periods is covered, or nobody knows how much.")
	}
	return out
}

// keyColumns are the columns of one field, with the names that a file of --export gives them. A host has its address and then its
// name; anything else has its name, and its ID for programs.
func keyColumns(field string, place int, rows []apitypes.Row) []Column {
	title := Column{Name: columnName(field)}.title()
	if byAddress(field) {
		return []Column{{Name: field + "_id", Title: title}, {Name: field, Title: title + " NAME"}}
	}
	detail := slices.ContainsFunc(rows, func(r apitypes.Row) bool { return r.Key[place].Detail != "" })
	return []Column{{Name: field, Title: title}, {Name: field + "_detail", Title: title + " DETAIL", Data: !detail}, {Name: field + "_id", Data: true}}
}

func columnName(field string) string {
	return strings.ReplaceAll(strings.TrimPrefix(field, "near."), ".", "_")
}

func byAddress(field string) bool {
	_, f, _ := model.FindField(field)
	return f.Name == "host" || f.Name == "conversation"
}

func keyCells(field string, k apitypes.Key, people bool) []any {
	if !byAddress(field) {
		return []any{k.Name, k.Detail, k.Id}
	}
	if k.Name == k.Id && people { // it has no name
		return []any{k.Id, ""}
	}
	return []any{k.Id, k.Name}
}
