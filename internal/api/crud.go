package api

import (
	"cmp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/pgjson"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// kind is what the routes of one kind of thing have beside the usual: more filters, and figures that the settings do not hold.
type kind[Out any] struct {
	by   filter                            // filters of the list, by the names of the contract
	fill func(*call, []*Out) error         // what stands beside the settings. It leaves null what it does not know
	list func(*call) (*listOf[Out], error) // a list of another form, or nil for the usual one
	keep map[string]func(*Out) bool        // a parameter that chooses by what fill wrote: it gives what stays when the parameter is true
	sort map[string]func(*Out) *float64    // columns that fill wrote, to sort by. nil: not known
	open func(*call) (*Out, error)         // reads one, in place of Get
	skip string                            // operations that the kind does not have, such as "create delete"
}

// crud gives the usual five routes of a kind. op is the end of their operationIds, such as Label, and plural that of the list.
func crud[In, Out any](h handlers, op, plural string, set *settings.Set[In, Out], k kind[Out]) {
	dress := func(c *call, out *Out, err error) (any, error) {
		if err == nil && k.fill != nil {
			err = k.fill(c, []*Out{out})
		}
		if err != nil {
			return nil, err
		}
		return out, nil
	}
	h["list"+plural] = func(c *call) (any, error) {
		if k.list != nil {
			if l, err := k.list(c); l != nil || err != nil {
				return l, err
			}
		}
		return listKind(c, set, k, filterOf(c, k.by))
	}
	h["get"+op] = func(c *call) (any, error) {
		if k.open != nil {
			out, err := k.open(c)
			return dress(c, out, err)
		}
		out, err := set.Get(c.ctx(), c.actor(), c.id())
		return dress(c, out, err)
	}
	changes(h, op, set, dress)
	for _, word := range strings.Fields(k.skip) {
		delete(h, word+op)
	}
}

// changes gives the routes that create, change and delete one. A dry run answers with the effect.
func changes[In, Out any](h handlers, op string, set *settings.Set[In, Out], dress func(*call, *Out, error) (any, error)) {
	answer := func(c *call, out *Out, p *settings.Preview, err error) (any, error) {
		if err == nil && c.dry() {
			return c.effect(p), nil
		}
		return dress(c, out, err)
	}
	h["create"+op] = func(c *call) (any, error) {
		in, err := read[In](c)
		if err != nil {
			return nil, err
		}
		out, p, err := set.Create(c.ctx(), c.actor(), in, c.dry())
		return answer(c, out, p, err)
	}
	h["update"+op] = func(c *call) (any, error) {
		in, err := read[In](c)
		if err != nil {
			return nil, err
		}
		out, p, err := set.Update(c.ctx(), c.actor(), c.id(), c.number("revision"), in, c.dry())
		return answer(c, out, p, err)
	}
	h["delete"+op] = func(c *call) (any, error) {
		return nil, set.Delete(c.ctx(), c.actor(), c.id(), c.number("revision"))
	}
}

func filterOf(c *call, by filter) settings.Filter {
	f := settings.Filter{Find: c.text("find"), State: c.text("state"), Order: c.text("order"), Cursor: c.text("cursor"), Limit: int(c.number("limit"))}
	if by != nil {
		f.By = by(c)
	}
	return f
}

// all reads every page of a list.
func all[In, Out any](c *call, set *settings.Set[In, Out], f settings.Filter) ([]Out, error) {
	out := []Out{}
	for f.Cursor, f.Limit = "", 1000; ; {
		p, err := set.List(c.ctx(), c.actor(), f)
		if err != nil {
			return nil, err
		}
		if out = append(out, p.Items...); p.Next == "" {
			return out, nil
		}
		f.Cursor, f.Logged = p.Next, true // the audit has this look
	}
}

const maxSorted = 5000

// listKind gives a page of a list. When figures choose or sort it, flo-api reads the whole list: the settings database does not have them.
func listKind[In, Out any](c *call, set *settings.Set[In, Out], k kind[Out], f settings.Filter) (*listOf[Out], error) {
	column, down := strings.CutPrefix(f.Order, "-")
	value := k.sort[column]
	if value != nil {
		f.Order, f.Most = "", maxSorted
	}
	var keep func(*Out) bool
	for name, is := range k.keep {
		if c.yes(name) {
			keep = is
		}
	}
	fill := func(items []Out) error {
		if k.fill == nil {
			return nil
		}
		return k.fill(c, pointers(items))
	}
	if value == nil && keep == nil {
		p, err := set.List(c.ctx(), c.actor(), f)
		if err != nil {
			return nil, err
		}
		return &listOf[Out]{p.Items, p.Next, p.Total}, fill(p.Items)
	}
	items, err := all(c, set, f)
	if err != nil {
		return nil, err
	}
	if err := fill(items); err != nil {
		return nil, err
	}
	if keep != nil {
		items = slices.DeleteFunc(items, func(x Out) bool { return !keep(&x) })
	}
	if value != nil {
		sortBy(items, func(x Out) *float64 { return value(&x) }, down)
	}
	return page(c, items)
}

// sortBy sorts by a number, and leaves rows with the same one as they are. What is not known stands last, whichever way it goes.
func sortBy[T any](list []T, value func(T) *float64, down bool) {
	type row struct {
		of      T
		by      float64
		unknown int
	}
	rows := make([]row, len(list))
	for i, x := range list {
		rows[i] = row{of: x, unknown: 1}
		if v := value(x); v != nil {
			rows[i].by, rows[i].unknown = *v, 0
		}
		if down {
			rows[i].by = -rows[i].by
		}
	}
	slices.SortStableFunc(rows, func(a, b row) int { return cmp.Or(a.unknown-b.unknown, cmp.Compare(a.by, b.by)) })
	for i := range rows {
		list[i] = rows[i].of
	}
}

func pointers[T any](list []T) []*T {
	out := make([]*T, len(list))
	for i := range list {
		out[i] = &list[i]
	}
	return out
}

type filter = func(*call) map[string]any

// given reads the filters of a list, and leaves out those that nobody gave.
func given[T any](names []string, read func(*call, string) T) filter {
	return func(c *call) map[string]any {
		by := map[string]any{}
		for _, name := range names {
			if c.text(name) != "" {
				by[name] = read(c, name)
			}
		}
		return by
	}
}

func numbers(names ...string) filter { return given(names, (*call).number) }
func texts(names ...string) filter   { return given(names, (*call).text) }
func flags(names ...string) filter   { return given(names, (*call).yes) }

func filters(parts ...filter) filter {
	return func(c *call) map[string]any {
		by := map[string]any{}
		for _, p := range parts {
			for name, v := range p(c) {
				by[name] = v
			}
		}
		return by
	}
}

// listRows reads a whole list whose rows PostgreSQL gives as JSON.
func listRows[T any](c *call, db *pgxpool.Pool, sql string, args ...any) (*listOf[T], error) {
	rows, err := db.Query(c.ctx(), sql, args...)
	if err != nil {
		return nil, err
	}
	items, err := pgx.AppendRows([]T{}, rows, pgjson.Row[T])
	return &listOf[T]{Items: items, Total: int64(len(items))}, err
}

// effect answers a dry run: what the change does, and how much stored traffic it touches.
func (c *call) effect(p *settings.Preview) *apitypes.Effect {
	bytes, share := c.s.touched(c.ctx(), c.who.Viewer, p) // it can add a warning
	e := p.Effect
	e.BytesDay, e.ShareDay = bytes, share
	return &e
}
