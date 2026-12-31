package query

import (
	"bufio"
	"cmp"
	"context"
	"encoding/csv"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/safetext"
)

// exportTime is how long an export may read. It runs in the background, so it gets more than a page.
const exportTime = 10 * time.Minute

// The most rows of a ranking and of conversations: flo holds them in memory, about 1 KB for each row of a ranking. Records
// go straight to the file.
const (
	maxRankedRows = 250_000
	maxTalkRows   = 1_000_000
)

// errStop ends an export at its limit. The file says so.
var errStop = errors.New("the limit of an export")

// sheet writes rows as CSV, or as JSON with the question around them, and stops at the limits.
type sheet struct {
	w       *bufio.Writer
	written int64
	csv     *csv.Writer // nil: JSON
	rows    int64
	limits  Limits
	stopped bool
	note    string // what a person must know of the rows, beside the limit
	watched map[string]bool
}

// saw keeps the watched and threat ranges that a row names.
func (s *sheet) saw(ends ...apitypes.FlowEnd) {
	for _, e := range ends {
		if e.Class == "threat" || e.Class == "watched" {
			s.watched[e.Range.Name] = true
		}
	}
}

func (s *sheet) Write(p []byte) (int, error) {
	n, err := s.w.Write(p)
	s.written += int64(n)
	return n, err
}

// begin writes what stands before the rows. The question is in the JSON only: a CSV has nothing but its table.
func (s *sheet) begin(names []string, question any, info model.Info, units string) error {
	if s.csv != nil {
		return s.csv.Write(names)
	}
	head, err := json.Marshal(map[string]any{"question": question, "from": info.From, "to": info.To, "coverage": info.Coverage, "resolution": info.Resolution, "units": units}, json.Deterministic(true))
	if err == nil {
		_, err = fmt.Fprintf(s, "%s,\"rows\":[", strings.TrimSuffix(string(head), "}"))
	}
	return err
}

// add writes one row: cells for CSV, v for JSON.
func (s *sheet) add(cells []string, v any) error {
	if s.rows >= s.limits.ExportRows || s.written >= s.limits.ExportSize {
		s.stopped = true
		return errStop
	}
	s.rows++
	if s.csv != nil {
		if err := s.csv.Write(cells); err != nil {
			return err
		}
		if s.rows%1000 == 0 {
			s.csv.Flush() // so that written is near the truth
		}
		return s.csv.Error()
	}
	if s.rows > 1 {
		if _, err := s.Write([]byte(",\n")); err != nil {
			return err
		}
	}
	return json.MarshalWrite(s, v)
}

// end writes what stands after the rows, and says when the export stopped at a limit.
func (s *sheet) end(err error) (int64, error) {
	if err != nil && !errors.Is(err, errStop) {
		return s.rows, err
	}
	stopped := ""
	if s.stopped {
		stopped = fmt.Sprintf("The export stopped at its limit after %d rows. There are more.", s.rows)
	}
	if s.csv != nil {
		for _, note := range []string{stopped, s.note} {
			if note != "" {
				_ = s.csv.Write([]string{note}) // Error below has it
			}
		}
		s.csv.Flush()
		return s.rows, errors.Join(s.csv.Error(), s.w.Flush())
	}
	_, err = fmt.Fprintf(s, "],\"stopped\":%s,\"note\":%s}\n", strconv.Quote(stopped), strconv.Quote(s.note))
	return s.rows, errors.Join(err, s.w.Flush())
}

// Export writes all rows that match, for one of the three questions. watched has the watched and threat ranges that they name, for the
// audit.
func (q *Querier) Export(ctx context.Context, v model.Viewer, in apitypes.ExportRequest, w io.Writer) (rows int64, watched []string, err error) {
	s := &sheet{w: bufio.NewWriterSize(w, 1<<16), limits: q.o.Limits(), watched: map[string]bool{}}
	rows, err = q.export(ctx, v, in, s)
	return rows, slices.Sorted(maps.Keys(s.watched)), err
}

func (q *Querier) export(ctx context.Context, v model.Viewer, in apitypes.ExportRequest, s *sheet) (int64, error) {
	switch in.Format {
	case apitypes.ExportRequestFormatCsv:
		s.csv = csv.NewWriter(s)
	case apitypes.ExportRequestFormatJson:
	default:
		return 0, apitypes.Invalid("The format is not known.", "Use csv or json.")
	}
	asked := 0
	for _, there := range []bool{in.Query.View != "", in.Flows.View != "", in.Conversations.Time != model.TimeRange{}} {
		if there {
			asked++
		}
	}
	if asked != 1 {
		return 0, apitypes.Invalid("An export needs one question.", "Give one of query, flows and conversations.")
	}
	switch {
	case in.Query.View != "":
		return q.exportQuery(ctx, v, in.Query, s)
	case in.Flows.View != "":
		return q.exportFlows(ctx, v, in.Flows, s)
	}
	return q.exportTalks(ctx, v, in.Conversations, s)
}

func amountText(p *float64) string {
	if p == nil {
		return "" // no data, and not 0
	}
	return strconv.FormatFloat(*p, 'f', -1, 64)
}

func (q *Querier) exportQuery(ctx context.Context, v model.Viewer, in model.Query, s *sheet) (int64, error) {
	most := int(min(s.limits.ExportRows, maxRankedRows))
	asked := in
	in.Limit = int64(most)
	if in.Kind == apitypes.QueryKindCross || in.Kind == apitypes.QueryKindSeries {
		in.Limit = min(cmp.Or(asked.Limit, 10), 500)
	}
	a, err := q.query(ctx, v, in, max(most, 500), exportTime)
	if err != nil {
		return 0, err
	}
	for _, name := range q.Shown(ctx, v, a) {
		s.watched[name] = true
	}
	names := []string{}
	for _, c := range a.Columns {
		names = append(names, c+"_id", c)
	}
	if in.Kind == apitypes.QueryKindSeries {
		names = append([]string{"time"}, names...)
	}
	names = append(names, "in", "out")
	series := in.Kind == apitypes.QueryKindSeries
	switch {
	case in.Compare.With == "":
	case series:
		s.note = "These points are of the first period only. Export a ranking to compare two periods."
	default:
		names = append(names, "before_in", "before_out")
	}
	if err := s.begin(names, asked, a.Info, string(a.Measure)); err != nil {
		return 0, err
	}
	rows := a.Rows
	if len(a.Columns) == 0 {
		rows = []model.Row{a.Total}
	}
	if rest := a.Rest; series && rest.Count > 0 {
		if rest.Row.PointsIn == nil { // rows that cannot be added up
			s.note = strings.TrimSpace(fmt.Sprintf("Rows that the chart leaves out: %d. Raise its limit to see more. ", rest.Count) + s.note)
		} else {
			rest.Row.Key = slices.Repeat([]apitypes.Key{otherKey}, len(a.Columns))
			rows = append(slices.Clip(rows), rest.Row)
		}
	}
	for _, r := range rows {
		if err := s.lines(a, r, series, in.Compare.With != ""); err != nil {
			return s.end(err)
		}
	}
	if !series && len(a.Columns) > 0 {
		s.leftOut(a)
	}
	if a.BothEnds {
		s.note = strings.TrimSpace(s.note + " Each row has all of its own traffic, so what two of them exchange is in both rows.")
	}
	s.stopped = a.Rest.Count > 0 && len(a.Rows) == most
	return s.end(nil)
}

// leftOut notes the traffic that no row has, such as that of outside hosts in a ranking of enterprise hosts.
func (s *sheet) leftOut(a *model.Answer) {
	var parts []string
	for i, n := range []*float64{a.Rest.Row.In, a.Rest.Row.Out} {
		if n != nil && *n > 0 {
			parts = append(parts, amountText(n)+[]string{" in", " out"}[i])
		}
	}
	if len(parts) > 0 {
		s.note = "In no row of this file: " + strings.Join(parts, " and ") + " (" + string(a.Measure) + ")."
	}
}

// lines writes one row of an answer, or one for each point of it.
func (s *sheet) lines(a *model.Answer, r model.Row, series, compare bool) error {
	var keys []string
	for _, k := range r.Key {
		keys = append(keys, safetext.Cell(k.Id), safetext.Cell(k.Name))
	}
	if series {
		for i := range r.PointsIn {
			at := a.PointAt(i)
			cells := append(append([]string{at.Format(time.RFC3339)}, keys...), amountText(r.PointsIn[i]), amountText(r.PointsOut[i]))
			if err := s.add(cells, map[string]any{"time": at, "key": r.Key, "in": r.PointsIn[i], "out": r.PointsOut[i]}); err != nil {
				return err
			}
		}
		return nil
	}
	cells := append(keys, amountText(r.In), amountText(r.Out))
	if compare {
		cells = append(cells, amountText(r.BeforeIn), amountText(r.BeforeOut))
	}
	return s.add(cells, r)
}

var endNames = []string{"address", "port", "name", "site", "range", "scope", "class", "as_number", "as_name"}

func endCells(e apitypes.FlowEnd) []string {
	return []string{e.Address, strconv.FormatInt(e.Port, 10), safetext.Cell(e.Name), safetext.Cell(e.Site.Name), safetext.Cell(e.Range.Name), e.Scope, e.Class, strconv.FormatInt(e.AsNumber, 10), safetext.Cell(e.AsName)}
}

func prefixed(p string, names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = p + n
	}
	return out
}
