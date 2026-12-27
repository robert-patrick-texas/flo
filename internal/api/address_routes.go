package api

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

func init() { add((*Server).addressRoutes) }

// Imports is what internal/imports does for flo-api. flo-worker checks each file, and flo-api takes it in and applies it.
type Imports interface {
	Create(context.Context, audit.Actor, apitypes.ImportInput) (*apitypes.Import, error)
	Get(ctx context.Context, who audit.Actor, id int64) (*apitypes.Import, error)
	List(ctx context.Context, who audit.Actor, kind, cursor string, limit int) (*apitypes.ImportList, error)
	Apply(ctx context.Context, who audit.Actor, id int64, choice apitypes.ImportChoice) (*apitypes.Import, error)
	RollBack(ctx context.Context, who audit.Actor, id int64) (*apitypes.Import, error)
}

func (s *Server) addressRoutes() handlers {
	st, h := s.Settings, handlers{}
	crud(h, "RangeEntry", "RangeEntries", st.Entries, kind[apitypes.RangeEntry]{by: filters(numbers("source"), flags("overrule"))})
	crud(h, "PublishedServer", "PublishedServers", st.Servers, kind[apitypes.PublishedServer]{})
	crud(h, "Source", "Sources", st.Sources, kind[apitypes.Source]{skip: "get"})
	h["listConflicts"] = func(c *call) (any, error) { return listSet(c, st.Conflicts, flags("accepted")) }
	h["settleConflict"] = func(c *call) (any, error) {
		in, err := read[apitypes.ConflictChoice](c)
		if err != nil {
			return nil, err
		}
		return nil, st.Settle(c.ctx(), c.actor(), c.id(), in.Use)
	}
	h["getRanking"] = func(c *call) (any, error) { return st.Ranking(c.ctx(), c.actor()) }
	h["setRanking"] = func(c *call) (any, error) {
		in, err := read[apitypes.Ranking](c)
		if err != nil {
			return nil, err
		}
		in.Revision = c.number("revision")
		return c.changed(st.SetRanking(c.ctx(), c.actor(), in, c.dry()))
	}
	h["runSource"] = s.runSource
	h["listRanges"], h["getCsv"] = s.listRanges, s.getCSV
	if s.Imports == nil {
		return h
	}
	h["listImports"] = func(c *call) (any, error) {
		return s.Imports.List(c.ctx(), c.actor(), c.text("kind"), c.text("cursor"), int(c.number("limit")))
	}
	h["createImport"] = func(c *call) (any, error) {
		in, err := read[apitypes.ImportInput](c)
		if err != nil {
			return nil, err
		}
		return s.Imports.Create(c.ctx(), c.actor(), in)
	}
	h["getImport"] = func(c *call) (any, error) { return s.Imports.Get(c.ctx(), c.actor(), c.id()) }
	h["applyImport"] = func(c *call) (any, error) {
		in, err := read[apitypes.ImportChoice](c)
		if err != nil {
			return nil, err
		}
		return s.Imports.Apply(c.ctx(), c.actor(), c.id(), in)
	}
	h["rollBackImport"] = func(c *call) (any, error) { return s.Imports.RollBack(c.ctx(), c.actor(), c.id()) }
	return h
}

// runSource reads a source now, and not only when its time comes.
func (s *Server) runSource(c *call) (any, error) {
	var name, kind, address string
	err := s.DB.QueryRow(c.ctx(), "SELECT name, kind, address FROM source WHERE id = $1 AND deleted_at IS NULL", c.id()).Scan(&name, &kind, &address)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apitypes.NotFound("source")
	}
	if err != nil {
		return nil, err
	}
	if kind == "csv" || address == "" {
		return nil, apitypes.NotPossible("The source "+name+" has no address, so flo cannot read it.", "Give it an address, or import a file.")
	}
	key := strconv.FormatInt(c.id(), 10) // as for the run that flo-worker begins by itself
	if c.yes("hold") {
		key += " hold" // that one would publish
	}
	return s.enqueue(c, "read-source", map[string]any{"source": c.id(), "hold": c.yes("hold")}, key)
}

// chosen gives the merged ranges in force that match the filters and that this person sees, in the order of their addresses.
func (s *Server) chosen(c *call) ([]*model.Range, error) {
	now := s.Settings.Current()
	var within netip.Prefix
	if text := c.text("within"); text != "" {
		var err error
		if within, err = netip.ParsePrefix(text); err != nil {
			return nil, apitypes.Invalid("This is not a range.", "Write one such as 192.0.2.0/24.", apitypes.FieldProblem{Field: "within", Message: "is not a range"})
		}
		within = within.Masked()
	}
	if c.text("state") == "disabled" {
		return nil, nil // nobody can disable a merged range: it is what the sources say
	}
	of, quiet, err := map[netip.Prefix]bool(nil), map[uint32]bool(nil), error(nil)
	if id := c.number("source"); id != 0 {
		if of, err = s.saidBy(c.ctx(), id); err != nil {
			return nil, err
		}
	}
	if c.yes("quiet") {
		if quiet, err = s.quiet(c, now); err != nil {
			return nil, err
		}
	}
	find := strings.ToLower(c.text("find"))
	is := func(name string, id uint32) bool { return c.text(name) == "" || c.number(name) == int64(id) }
	out := []*model.Range{}
	for i := range now.Ranges {
		r := &now.Ranges[i]
		if r.Ended != nil || c.reader() && r.WatchOnly || !is("site", r.Site) || !is("organization", r.Organization) || !is("label", r.Label) ||
			within.IsValid() && !ranges.Holds(within, r.Prefix) || of != nil && !of[r.Prefix] || quiet != nil && !quiet[r.Number] {
			continue
		}
		if find != "" && !strings.Contains(strings.ToLower(s.rangeText(r)), find) {
			continue
		}
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b *model.Range) int {
		if n := a.Prefix.Addr().Compare(b.Prefix.Addr()); n != 0 {
			return n
		}
		return a.Prefix.Bits() - b.Prefix.Bits()
	})
	return out, nil
}

// rangeText is where a search in the list of ranges looks.
func (s *Server) rangeText(r *model.Range) string {
	q := s.Questions
	text := r.Prefix.String() + " " + q.Ref("site", r.Site).Name + " " + r.Function
	if r.Organization != 0 {
		x := q.Ref("organization", r.Organization)
		text += " " + x.Name + " " + x.Detail
	}
	if r.Label != 0 {
		text += " " + q.Ref("label", r.Label).Name
	}
	return text
}

func (s *Server) saidBy(ctx context.Context, source int64) (map[netip.Prefix]bool, error) {
	rows, err := s.DB.Query(ctx, "SELECT prefix FROM range_entry WHERE source_id = $1", source)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowTo[netip.Prefix])
	out := map[netip.Prefix]bool{}
	for _, p := range list {
		out[p] = true
	}
	return out, err
}

// quiet gives the ranges without traffic in all the kept summaries: none of theirs, and none of a range inside.
func (s *Server) quiet(c *call, now *model.Settings) (map[uint32]bool, error) {
	seen, err := rowsOf[struct{ N uint32 }](c.ctx(), s, c.who.Viewer, "SELECT DISTINCT arrayJoin([src_range, dst_range]) AS N FROM range_pair_1h", &query.Args{})
	if err != nil {
		return nil, err
	}
	up, out := s.belongs(now, "range"), map[uint32]bool{}
	for i := range now.Ranges {
		out[now.Ranges[i].Number] = true
	}
	for _, r := range seen {
		for _, id := range up[r.N] {
			delete(out, id)
		}
	}
	return out, nil
}

func (s *Server) listRanges(c *call) (any, error) {
	list, err := s.chosen(c)
	if err != nil {
		return nil, err
	}
	some, err := page(c, list)
	if err != nil {
		return nil, err
	}
	prefixes := make([]netip.Prefix, len(some.Items))
	for i, r := range some.Items {
		prefixes[i] = r.Prefix
	}
	said, err := s.Settings.Around(c.ctx(), prefixes)
	if err != nil {
		return nil, err
	}
	if c.who.Role != model.Admin {
		said = ranges.Unmasked(said)
	}
	if c.reader() {
		said = ranges.Unwatched(said)
	}
	from, err := s.Settings.RebuiltFrom(c.ctx())
	if err != nil {
		return nil, err
	}
	amounts, _ := s.amounts(c.ctx(), c.who.Viewer, "range")
	oldest := s.oldest(c)
	now := s.Settings.Current()
	out := &listOf[apitypes.Range]{Items: []apitypes.Range{}, Next: some.Next, Total: some.Total}
	for _, r := range some.Items {
		x := s.rangeRow(r, c.reader())
		x.BytesDay = known(amounts, int64(r.Number))
		x.Rebuilt = !oldest.IsZero() && (r.Since.Before(oldest) || !from[r.Number].IsZero() && !from[r.Number].After(oldest))
		around := slices.DeleteFunc(slices.Clone(said), func(x model.SourceRange) bool { return !ranges.Holds(x.Prefix, r.Prefix) })
		for _, f := range ranges.Explain(around, now, r.Prefix.Addr()) {
			if name := strings.TrimPrefix(f.Field, "tag:"); f.Won && x.Sources[name] == "" {
				x.Sources[name] = f.Source
			}
		}
		out.Items = append(out.Items, x)
	}
	return out, nil
}

func (s *Server) rangeRow(r *model.Range, reader bool) apitypes.Range {
	class := r.Class
	if reader {
		class = class.ForReader()
	}
	x := apitypes.Range{Prefix: r.Prefix.String(), Number: int64(r.Number), Since: r.Since, Site: s.Questions.Ref("site", r.Site), Scope: r.Scope.String(), Class: class.String(), Function: r.Function, Tags: map[string]string{}, Sources: map[string]string{}}
	for k, v := range r.Tags {
		x.Tags[k] = v
	}
	if r.Organization != 0 {
		x.Organization = s.Questions.Ref("organization", r.Organization)
	}
	if r.Label != 0 {
		x.Label = s.Questions.Ref("label", r.Label)
	}
	return x
}

// oldest is the oldest row of the summary by ranges. The zero time: not known.
func (s *Server) oldest(c *call) time.Time {
	rows, err := rowsOf[struct{ At int64 }](c.ctx(), s, c.who.Viewer, "SELECT toUnixTimestamp(min(time)) AS At FROM range_pair_1h", &query.Args{})
	if err != nil || len(rows) != 1 {
		s.figures.failed(fmt.Errorf("the oldest summary is not known: %w", err))
		return time.Time{}
	}
	return unix(rows[0].At)
}
