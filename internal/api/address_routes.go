package api

import (
	"context"
	"errors"
	"fmt"
	"maps"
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
	File(ctx context.Context, who audit.Actor, id int64) (name string, content []byte, err error)
	List(ctx context.Context, who audit.Actor, kind, cursor string, limit int) (*apitypes.ImportList, error)
	Apply(ctx context.Context, who audit.Actor, id int64, choice apitypes.ImportChoice) (*apitypes.Import, error)
	RollBack(ctx context.Context, who audit.Actor, id int64) (*apitypes.Import, error)
}

func (s *Server) addressRoutes() handlers {
	st, h := s.Settings, handlers{}
	crud(h, "RangeEntry", "RangeEntries", st.Entries, kind[apitypes.RangeEntry]{by: filters(numbers("source"), flags("overrule"))})
	crud(h, "PublishedServer", "PublishedServers", st.PublishedServers, kind[apitypes.PublishedServer]{skip: "create update delete"}) // a public address changes with its server
	crud(h, "Source", "Sources", st.Sources, kind[apitypes.Source]{skip: "get"})
	h["listConflicts"] = func(c *call) (any, error) {
		return listKind(c, st.Conflicts, kind[apitypes.Conflict]{}, filterOf(c, flags("accepted")))
	}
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
	h["getImportFile"] = func(c *call) (any, error) {
		name, content, err := s.Imports.File(c.ctx(), c.actor(), c.id())
		if err != nil {
			return nil, err
		}
		return s.file(c, "application/octet-stream", name, content)
	}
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
	if kind == "csv" || address == "" && kind != "provider" { // flo knows where a provider publishes its list
		return nil, apitypes.NotPossible("The source "+name+" has no address, so flo cannot read it.", "Give it an address, or import a file.")
	}
	key := strconv.FormatInt(c.id(), 10) // as for the run that flo-worker begins by itself
	if c.yes("hold") {
		key += " hold" // that one would publish
	}
	return s.enqueue(c, "read-source", "Read "+name, map[string]any{"source": c.id(), "hold": c.yes("hold")}, key)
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
	near, isRange := ranges.Typed(find)
	is := func(name string, id uint32) bool { return c.text(name) == "" || c.number(name) == int64(id) }
	out := []*model.Range{}
	for i := range now.Ranges {
		r := &now.Ranges[i]
		if r.Ended != nil || c.reader() && r.WatchOnly || !is("site", r.Site) || !is("organization", r.Organization) || !is("label", r.Label) ||
			within.IsValid() && !ranges.Holds(within, r.Prefix) || of != nil && !of[r.Prefix] || quiet != nil && !quiet[r.Number] {
			continue
		}
		if find != "" && !(isRange && near.Overlaps(r.Prefix)) && !strings.Contains(strings.ToLower(s.rangeText(r)), find) {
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

// quiet gives the ranges without traffic in all the kept summaries: none of theirs, and none of a range inside. The older flows
// of a new range carry the number of the range around it. So while that one had traffic, nobody knows whether the new one had.
func (s *Server) quiet(c *call, now *model.Settings) (map[uint32]bool, error) {
	seen, err := query.Rows[struct{ N uint32 }](c.ctx(), s.Questions, c.who.Viewer, "SELECT DISTINCT arrayJoin([src_range, dst_range]) AS N FROM range_pair_1h", &query.Args{})
	if err != nil {
		return nil, err
	}
	whole, err := s.numbered(c)
	if err != nil {
		return nil, err
	}
	up, out, had := s.belongs(now, "range"), map[uint32]bool{}, map[uint32]bool{}
	for _, r := range seen {
		had[r.N] = true
	}
	at := map[uint32]*model.Range{}
	for i := range now.Ranges {
		at[now.Ranges[i].Number] = &now.Ranges[i]
	}
	for number, r := range at {
		out[number] = len(seen) > 0 // else nothing was kept, and nothing is known
		for r != nil && !whole(r) {
			if had[r.Parent] {
				out[number] = false
			}
			r = at[r.Parent]
		}
	}
	for id := range had {
		for _, id := range up[id] {
			delete(out, id)
		}
	}
	return out, nil
}

// numbered says of a range whether all the kept summaries carry its number: it is older than they are, or they were made again
// since. False too while the oldest is not known.
func (s *Server) numbered(c *call) (func(*model.Range) bool, error) {
	from, err := s.Settings.RebuiltFrom(c.ctx())
	if err != nil {
		return nil, err
	}
	oldest := s.oldest(c)
	return func(r *model.Range) bool {
		return !oldest.IsZero() && (r.Since.Before(oldest) || !from[r.Number].IsZero() && !from[r.Number].After(oldest))
	}, nil
}

func (s *Server) listRanges(c *call) (any, error) {
	list, err := s.chosen(c)
	if err != nil {
		return nil, err
	}
	amounts, _ := s.amounts(c.ctx(), c.who.Viewer, "range")
	if err := s.inOrder(c, list, amounts); err != nil {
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
	whole, err := s.numbered(c)
	if err != nil {
		return nil, err
	}
	watched := 0
	for _, r := range some.Items {
		if r.Class.Restricted() {
			watched++
		}
	}
	if watched > 0 && !c.reader() {
		if err := s.sawWatched(c.ctx(), c.actor(), "the list of ranges", watched); err != nil {
			return nil, err
		}
	}
	now := s.Settings.Current()
	out := &listOf[apitypes.Range]{Items: []apitypes.Range{}, Next: some.Next, Total: some.Total}
	for _, r := range some.Items {
		x := s.rangeRow(r, c.reader())
		x.BytesDay = known(amounts, int64(r.Number))
		x.Rebuilt = whole(r)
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

// inOrder sorts ranges by the column that the request names. They come in the order of their addresses, and equal ones stay in it.
func (s *Server) inOrder(c *call, list []*model.Range, amounts map[uint32]float64) error {
	column, down := strings.CutPrefix(c.text("order"), "-")
	text := func(r *model.Range) string { return "" }
	switch column {
	case "":
		return nil
	case "prefix":
		if down {
			slices.Reverse(list)
		}
		return nil
	case "bytes_day":
		sortBy(list, func(r *model.Range) *float64 { return known(amounts, int64(r.Number)) }, down)
		return nil
	case "site":
		text = func(r *model.Range) string { return s.Questions.Ref("site", r.Site).Name }
	case "organization":
		text = func(r *model.Range) string {
			if r.Organization == 0 {
				return ""
			}
			return s.Questions.Ref("organization", r.Organization).Name
		}
	case "class":
		text = func(r *model.Range) string { return shownClass(r, c.reader()) + " " + r.Scope.String() }
	}
	texts := map[string]bool{}
	for _, r := range list {
		texts[text(r)] = true
	}
	places, err := s.places(c.ctx(), texts)
	if err != nil {
		return err
	}
	sortBy(list, func(r *model.Range) *float64 { return places[text(r)] }, down)
	return nil
}

// places says how a few texts follow one another: Go has no collation of its own, so PostgreSQL sorts them. An empty text has no place.
func (s *Server) places(ctx context.Context, texts map[string]bool) (map[string]*float64, error) {
	places := make(map[string]*float64, len(texts))
	delete(texts, "") // not known
	rows, err := s.DB.Query(ctx, "SELECT t, dense_rank() OVER (ORDER BY t COLLATE flo_natural)::float8 FROM unnest($1::text[]) t", slices.Collect(maps.Keys(texts)))
	if err != nil {
		return nil, err
	}
	var name string
	var at float64
	_, err = pgx.ForEachRow(rows, []any{&name, &at}, func() error { places[name] = new(at); return nil })
	return places, err
}

// shownClass is the class as this person may see it: a read-only account learns of no watched range, not even by its place in the list.
func shownClass(r *model.Range, reader bool) string {
	if reader {
		return r.Class.ForReader().String()
	}
	return r.Class.String()
}

func (s *Server) rangeRow(r *model.Range, reader bool) apitypes.Range {
	x := apitypes.Range{Prefix: r.Prefix.String(), Number: int64(r.Number), Since: r.Since, Site: s.Questions.Ref("site", r.Site), Scope: r.Scope.String(), Class: shownClass(r, reader), Function: r.Function, Tags: map[string]string{}, Sources: map[string]string{}}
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

// sawWatched notes in the audit that a person read watched and threat ranges outside their own list.
func (s *Server) sawWatched(ctx context.Context, who audit.Actor, where string, n int) error {
	return audit.Write(ctx, s.DB, audit.Entry{Who: who, Action: audit.Viewed, Kind: "watch", Name: fmt.Sprintf("%s, with %d of them", where, n)})
}

// oldest is the oldest row of the summary by ranges. The zero time: not known.
func (s *Server) oldest(c *call) time.Time {
	if !s.figures.ready(c.ctx()) {
		return time.Time{}
	}
	rows, err := query.Rows[struct{ At int64 }](c.ctx(), s.Questions, c.who.Viewer, "SELECT toUnixTimestamp(min(time)) AS At FROM range_pair_1h", &query.Args{})
	if err != nil || len(rows) != 1 {
		s.figures.failed(fmt.Errorf("the oldest summary is not known: %w", err))
		return time.Time{}
	}
	return unix(rows[0].At)
}
