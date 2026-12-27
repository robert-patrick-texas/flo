package flogen

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// History fills an empty flow database with days of flows, for tests of the pages. It plays one hour, stores it once as
// it is, and lets the database repeat that hour: more often in the afternoon than at night. So the totals of all days are
// known, and a billion records take minutes. The summaries are made from the hour in the same way.
//
// Every address and range of the hour comes back in every hour. A new host or a slow growth is not in it.
type History struct {
	Pool    *chpool.Pool
	Run     *Run // of an hour. Prepare is done
	Days    int
	Records uint64    // about so many in all
	To      time.Time // a whole hour, UTC: the end of the last one

	Stored uint64 // records in the table flow, when Fill is done
}

// Check says whether the scenario and the time are good for a history. It asks no database.
func (h *History) Check() error {
	from := h.Run.Scenario.From
	switch {
	case h.Run.Scenario.Minutes != 60 || !from.Equal(from.Truncate(time.Hour)):
		return errors.New("history repeats an hour: it needs a scenario of 60 minutes that begins at a whole hour")
	case h.Days < 1 || h.Days > 400 || !h.To.Equal(h.To.Truncate(time.Hour)):
		return errors.New("history needs 1 to 400 days, and a whole hour as its end")
	case h.To.Add(-time.Duration(h.Days) * 24 * time.Hour).Before(published):
		return fmt.Errorf("history cannot begin before %s: the settings begin then", published.Format(time.DateOnly))
	}
	return nil
}

// Empty makes sure that the database holds no flows, and nothing of a history that was stopped. It changes nothing, and works
// before the tables are there.
func (h *History) Empty(ctx context.Context) error {
	n, err := chdb.Number(ctx, h.Pool, "SELECT toUInt64(ifNull(sum(total_rows), 0)) AS n FROM system.tables WHERE database = currentDatabase() AND name = 'flow'")
	if err != nil {
		return err
	}
	parts, err := chdb.Number(ctx, h.Pool, "SELECT count() AS n FROM system.tables WHERE database = currentDatabase() AND startsWith(name, 'flogen_hour')")
	switch {
	case err != nil:
		return err
	case parts > 0:
		return errors.New("a history was stopped half way in this flow database: drop the database, and run history again")
	case n > 0:
		return fmt.Errorf("the flow database holds %d flows already: history goes only into an empty one. Name another with --database", n)
	}
	return nil
}

// Repeats says how often the hour comes in each hour of the history, when the hour has so many records.
func (h *History) Repeats(hour uint64) []uint64 {
	n := h.Days * 24
	out := make([]uint64, n)
	mean := float64(h.Records) / float64(hour) / float64(n)
	for i := range out {
		clock := float64(h.To.Add(time.Duration(i-n) * time.Hour).Hour())
		out[i] = max(1, uint64(math.Round(mean*(1-0.7*math.Cos((clock-3)/24*2*math.Pi)))))
	}
	return out
}

// Fill writes the flows, the summaries and the health of the routers, and gives the truth of all days.
func (h *History) Fill(ctx context.Context, progress func(string)) (*model.Truth, error) {
	if err := h.Check(); err != nil {
		return nil, err
	}
	if err := h.Empty(ctx); err != nil {
		return nil, err
	}
	t, rows, err := h.load(ctx)
	if err != nil {
		return nil, err
	}
	times := h.Repeats(rows)
	for _, n := range times {
		h.Stored += n * rows
	}
	progress(fmt.Sprintf("the hour has %d records", rows))
	for _, sql := range h.hourSummaries() {
		if err := chdb.Exec(ctx, h.Pool, sql); err != nil {
			return nil, fmt.Errorf("a summary of the hour cannot be made: %w", err)
		}
	}
	for day := range h.Days {
		if err := h.day(ctx, day, times[day*24:(day+1)*24]); err != nil {
			return nil, err
		}
		progress(fmt.Sprintf("day %d of %d is stored", day+1, h.Days))
	}
	if err := h.health(ctx); err != nil {
		return nil, err
	}
	for _, name := range append([]string{""}, summaryNames()...) {
		if err := chdb.Exec(ctx, h.Pool, "DROP TABLE flogen_hour"+name); err != nil {
			return nil, err
		}
	}
	return h.scale(t, times), nil
}

// number is a column of the hour. Its value goes to the database as UInt64, and the insert into flow gives it its type.
type number struct {
	name string
	of   func(*model.Flow) uint64
}

var numbers = []number{
	{"router", func(f *model.Flow) uint64 { return uint64(f.Router) }}, {"domain", func(f *model.Flow) uint64 { return uint64(f.Domain) }},
	{"start_ms", func(f *model.Flow) uint64 { return uint64(f.Start) }}, {"end_ms", func(f *model.Flow) uint64 { return uint64(f.End) }},
	{"exported_ms", func(f *model.Flow) uint64 { return uint64(f.Exported) }}, {"received_ms", func(f *model.Flow) uint64 { return uint64(f.Received) }},
	{"src_port", func(f *model.Flow) uint64 { return uint64(f.SrcPort) }}, {"dst_port", func(f *model.Flow) uint64 { return uint64(f.DstPort) }},
	{"src_range", func(f *model.Flow) uint64 { return uint64(f.SrcFacts.Range) }}, {"dst_range", func(f *model.Flow) uint64 { return uint64(f.DstFacts.Range) }},
	{"src_site", func(f *model.Flow) uint64 { return uint64(f.SrcFacts.Site) }}, {"dst_site", func(f *model.Flow) uint64 { return uint64(f.DstFacts.Site) }},
	{"src_scope", func(f *model.Flow) uint64 { return uint64(f.SrcFacts.Scope) }}, {"dst_scope", func(f *model.Flow) uint64 { return uint64(f.DstFacts.Scope) }},
	{"src_class", func(f *model.Flow) uint64 { return uint64(f.SrcFacts.Class) }}, {"dst_class", func(f *model.Flow) uint64 { return uint64(f.DstFacts.Class) }},
	{"src_as", func(f *model.Flow) uint64 { return uint64(f.SrcFacts.AS) }}, {"dst_as", func(f *model.Flow) uint64 { return uint64(f.DstFacts.AS) }},
	{"ip_version", func(f *model.Flow) uint64 { return uint64(4 + 2*b2i(f.Src.Is6())) }}, {"protocol", func(f *model.Flow) uint64 { return uint64(f.Protocol) }},
	{"tcp_flags", func(f *model.Flow) uint64 { return uint64(f.TCPFlags) }}, {"dscp", func(f *model.Flow) uint64 { return uint64(f.DSCP) }},
	{"bytes", func(f *model.Flow) uint64 { return f.Bytes }}, {"packets", func(f *model.Flow) uint64 { return f.Packets }},
	{"in_if", func(f *model.Flow) uint64 { return uint64(f.InIf) }}, {"out_if", func(f *model.Flow) uint64 { return uint64(f.OutIf) }},
	{"in_role", func(f *model.Flow) uint64 { return uint64(f.InRole) }}, {"category", func(f *model.Flow) uint64 { return uint64(f.Category) }},
	{"rule", func(f *model.Flow) uint64 { return uint64(f.Rule) }}, {"initiator", func(f *model.Flow) uint64 { return uint64(f.Initiator) }},
	{"mark", func(f *model.Flow) uint64 { return uint64(f.Mark) }},
}

// load plays the hour into a table of its own.
func (h *History) load(ctx context.Context) (t *model.Truth, rows uint64, err error) {
	names := make([]string, len(numbers))
	for i, c := range numbers {
		names[i] = c.name + " UInt64 CODEC(ZSTD(1))"
	}
	if err := chdb.Exec(ctx, h.Pool, "CREATE TABLE flogen_hour ("+strings.Join(names, ", ")+", src_addr IPv6, dst_addr IPv6, next_hop IPv6) ENGINE = MergeTree ORDER BY tuple()"); err != nil {
		return nil, 0, err
	}
	cols, addr := make([]proto.ColUInt64, len(numbers)), [3]proto.ColIPv6{}
	var input proto.Input
	for i, c := range numbers {
		input = append(input, proto.InputColumn{Name: c.name, Data: &cols[i]})
	}
	for i, name := range []string{"src_addr", "dst_addr", "next_hop"} {
		input = append(input, proto.InputColumn{Name: name, Data: &addr[i]})
	}
	flush := func() error {
		if cols[0].Rows() == 0 {
			return nil
		}
		rows += uint64(cols[0].Rows())
		err := h.Pool.Do(ctx, ch.Query{Body: input.Into("flogen_hour"), Input: input})
		input.Reset()
		return err
	}
	h.Run.OnFlow = func(f *model.Flow) error {
		for i := range numbers {
			cols[i].Append(numbers[i].of(f))
		}
		addr[0].Append(f.Src.As16())
		addr[1].Append(f.Dst.As16())
		next := [16]byte{}
		if f.NextHop.IsValid() {
			next = f.NextHop.As16()
		}
		addr[2].Append(next)
		if cols[0].Rows() < 200_000 {
			return nil
		}
		return flush()
	}
	if t, err = h.Run.Play(ctx); err != nil {
		return nil, 0, err
	}
	return t, rows, flush()
}

// scale gives the truth of all repeats together.
func (h *History) scale(t *model.Truth, times []uint64) *model.Truth {
	all := uint64(0)
	for _, n := range times {
		all += n
	}
	by := func(a *model.Amount, n uint64) { a.Bytes, a.Packets, a.Flows = a.Bytes*n, a.Packets*n, a.Flows*n }
	by(&t.Total, all)
	by(&t.Outside, all)
	for _, m := range []map[string]model.Amount{t.SitePairs, t.Applications} {
		for k, v := range m {
			by(&v, all)
			m[k] = v
		}
	}
	for _, m := range []map[string]model.InOut{t.Sites, t.Interfaces, t.Organizations, t.Groups, t.Providers, t.Hosts} {
		for k, v := range m {
			by(&v.In, all)
			by(&v.Out, all)
			m[k] = v
		}
	}
	hour := t.Minutes
	begin := h.To.Add(-time.Duration(len(times)) * time.Hour)
	t.Minutes = make([]model.MinuteAmount, 0, len(hour)*len(times))
	for i, n := range times {
		for _, m := range hour {
			by(&m.Amount, n)
			m.Time = begin.Add(time.Duration(i)*time.Hour + m.Time.Sub(t.From))
			t.Minutes = append(t.Minutes, m)
		}
	}
	t.From, t.To, t.Sent = begin, h.To, nil // no packet was sent
	for i := range t.Expect {
		t.Expect[i].From, t.Expect[i].To = begin, h.To
	}
	return t
}
