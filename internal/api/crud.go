package api

import (
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/pgjson"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// kind is what the routes of one kind of thing have beside the usual: more filters, and figures that the settings do not hold.
type kind[Out any] struct {
	by   func(*call) map[string]any        // filters of the list, by the names of the contract
	fill func(*call, []*Out) error         // what stands beside the settings. It leaves null what it does not know
	list func(*call) (*listOf[Out], error) // a list of another form, or nil for the usual one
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
		l, err := listSet(c, set, k.by)
		if err != nil || k.fill == nil {
			return l, err
		}
		return l, k.fill(c, pointers(l.Items))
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

func listSet[In, Out any](c *call, set *settings.Set[In, Out], by func(*call) map[string]any) (*listOf[Out], error) {
	f := settings.Filter{Find: c.text("find"), State: c.text("state"), Cursor: c.text("cursor"), Limit: int(c.number("limit"))}
	if by != nil {
		f.By = by(c)
	}
	p, err := set.List(c.ctx(), c.actor(), f)
	if err != nil {
		return nil, err
	}
	return &listOf[Out]{p.Items, p.Next, p.Total}, nil
}

// all reads every page of a list, for a filter that the settings database cannot answer.
func all[In, Out any](c *call, set *settings.Set[In, Out], by func(*call) map[string]any) ([]Out, error) {
	out, f := []Out{}, settings.Filter{Find: c.text("find"), State: c.text("state"), Limit: 1000}
	if by != nil {
		f.By = by(c)
	}
	for {
		p, err := set.List(c.ctx(), c.actor(), f)
		if err != nil {
			return nil, err
		}
		if out = append(out, p.Items...); p.Next == "" {
			return out, nil
		}
		f.Cursor = p.Next
	}
}

func pointers[T any](list []T) []*T {
	out := make([]*T, len(list))
	for i := range list {
		out[i] = &list[i]
	}
	return out
}

// numbers gives the filters that are IDs, and leaves out those that nobody gave.
func numbers(names ...string) func(*call) map[string]any {
	return func(c *call) map[string]any {
		by := map[string]any{}
		for _, name := range names {
			if c.text(name) != "" {
				by[name] = c.number(name)
			}
		}
		return by
	}
}

// texts does the same for words, and flags for true and false.
func texts(names ...string) func(*call) map[string]any {
	return func(c *call) map[string]any {
		by := map[string]any{}
		for _, name := range names {
			if text := c.text(name); text != "" {
				by[name] = text
			}
		}
		return by
	}
}

func flags(names ...string) func(*call) map[string]any {
	return func(c *call) map[string]any {
		by := map[string]any{}
		for _, name := range names {
			if c.text(name) != "" {
				by[name] = c.yes(name)
			}
		}
		return by
	}
}

func filters(parts ...func(*call) map[string]any) func(*call) map[string]any {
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
