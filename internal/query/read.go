package query

import (
	"context"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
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
	return q.Gate(ctx, v, func(ctx context.Context) error { return q.ask(ctx, sql, &a.a, result, each) })
}

// Newest is the newest data that can be searched. The zero time: there is none yet. It costs next to nothing, so it needs no
// place in the line.
func (q *Querier) Newest(ctx context.Context) (time.Time, error) {
	ctx, stop := context.WithTimeout(ctx, newestTime)
	defer stop()
	k, err := q.horizon(ctx)
	if err != nil {
		return time.Time{}, problemOf(ctx, err)
	}
	if k.newest == 0 {
		return time.Time{}, nil
	}
	return time.UnixMilli(k.newest).UTC(), nil
}

const newestTime = 5 * time.Second

// Ref names a thing of the settings in force, such as a site by its number. kind is a field, such as router.
func (q *Querier) Ref(kind string, id uint32) apitypes.Ref { return q.current().ref(kind, id) }

// InterfaceAt gives the interface that an index of a router meant at a time in ms. nil: the settings know none.
func (q *Querier) InterfaceAt(router, index uint32, at int64) *model.Interface {
	return q.current().interfaceAt(router, index, at)
}

// RouterShare is model.RouterCoverage in SQL, for the rows of router_1m of one router and minute.
const RouterShare = routerShare
