package query

import (
	"context"
	"sync"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/tally"
)

// Args collects the parameters of a SELECT for Read. Each method gives what to write in the SQL.
type Args struct{ a args }

func (a *Args) Number(n int64) string     { return a.a.number(n) }
func (a *Args) Numbers(n []uint32) string { return a.a.ids(n) }
func (a *Args) Text(s string) string      { return a.a.text(s) }
func (a *Args) Moment(t time.Time) string { return a.a.seconds(t.Unix()) }
func (a *Args) Texts(list []string) string {
	quoted := make([]string, len(list))
	for i, s := range list {
		quoted[i] = quote(s)
	}
	return a.a.array("String", quoted)
}

// Read runs one SELECT that another package wrote, with the limits and the line of every question: a page of Data quality, a
// list with figures of the past day. each is called for every block of the result. The error is a Problem where a person can
// act on it.
func (q *Querier) Read(ctx context.Context, v model.Viewer, sql string, a *Args, result proto.Results, each func(rows int) error) error {
	return q.gated(ctx, v, 0, func(ctx context.Context) error { return q.ask(ctx, sql, &a.a, result, each) })
}

// Rows is Read for a short list: see rowsBy.
func Rows[T any](ctx context.Context, q *Querier, v model.Viewer, sql string, a *Args) (out []T, err error) {
	err = q.gated(ctx, v, 0, func(ctx context.Context) (err error) { out, err = rowsBy[T](ctx, q, sql, &a.a); return err })
	return out, err
}

// Small is Rows for a small table such as removed_part. It costs next to nothing, so it needs no place in the line, and no look at the parts of
// all tables: that look takes ten times as long.
func Small[T any](ctx context.Context, q *Querier, sql string, a *Args) ([]T, error) {
	ctx, stop := context.WithTimeout(ctx, newestTime)
	defer stop()
	out, err := rowsBy[T](ctx, q, sql, &a.a)
	return out, problemOf(ctx, err)
}

// Counted says how far flo-worker counted Host pairs, or the tunnels. It goes past the memory of answers, and needs no place in the line.
func (q *Querier) Counted(ctx context.Context, what tally.What) (map[uint16]tally.State, error) {
	ctx, stop := context.WithTimeout(ctx, newestTime)
	defer stop()
	out, err := tally.Read(ctx, q.do, what)
	return out, problemOf(ctx, err)
}

// Newest is the newest data that can be searched. The zero time: there is none yet. It costs next to nothing, so it needs no
// place in the line.
func (q *Querier) Newest(ctx context.Context) (time.Time, error) {
	k, err := q.horizon(ctx)
	if err != nil {
		return time.Time{}, problemOf(ctx, err)
	}
	if k.newest == 0 {
		return time.Time{}, nil
	}
	return time.UnixMilli(k.newest).UTC(), nil
}

// Ref names a thing of the settings in force, such as a site by its number. kind is a field, such as router.
func (q *Querier) Ref(kind string, id uint32) apitypes.Ref {
	ix := q.current()
	if kind == "server" {
		if r, err := q.roster(context.Background()); err == nil { // without an answer it shows its number
			ix = ix.with(r)
		}
	}
	return ix.ref(kind, id)
}

// InterfaceID is SQL that gives the interface behind a column of flow such as in_if, for records from from to to. 0: the
// settings know none. It holds the moment of each record against the time in which the index meant the interface.
func (q *Querier) InterfaceID(a *Args, column string, from, to time.Time) string {
	b := &builder{q: &question{ix: q.current()}, a: &a.a, p: &period{from: from.UnixMilli(), to: to.UnixMilli()}}
	return b.lineAt(column)
}

// Interface gives an interface of the settings in force, or nil.
func (q *Querier) Interface(id uint32) *model.Interface { return q.current().interfaces[id] }

// KnownRange is SQL that gives the number of the range in a column of flow such as src_range. A range that nothing but the
// watch list names says nothing about its addresses, so the range around it stands in its place.
func (q *Querier) KnownRange(a *Args, column string) string {
	p := q.current().visible()
	if len(p.from) == 0 {
		return column
	}
	return "transform(" + column + ", " + a.a.ids(p.from) + ", " + a.a.ids(p.to) + ")"
}

// RouterShare is model.RouterCoverage in SQL, for the rows of router_1m of one router and minute.
const RouterShare = routerShare

// Together runs questions side by side. The first error ends the others.
func Together(ctx context.Context, work ...func(context.Context) error) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var all sync.WaitGroup
	var once sync.Once
	var first error
	for _, do := range work {
		all.Go(func() {
			if err := do(ctx); err != nil {
				once.Do(func() { first = err; stop() })
			}
		})
	}
	all.Wait()
	return first
}
