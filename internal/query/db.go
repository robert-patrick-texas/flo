package query

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"runtime"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// leastCores is what a statement gets when many run at once.
const leastCores = 4

// settings give the limits of one SQL query: time, memory, rows read and cores. The time is what ctx has left. The
// database refuses a query that would read too much before it starts. So the user of clickhouse.read_user needs the right to
// change settings: readonly = 2, or no readonly at all and only GRANT SELECT.
func (q *Querier) settings(ctx context.Context) []ch.Setting {
	l := q.o.Limits()
	left := l.Timeout
	if end, ok := ctx.Deadline(); ok {
		left = time.Until(end)
	}
	cores := l.Cores
	if cores == 0 {
		cores = max(1, runtime.NumCPU()/2)
	}
	// Statements that run at once share the cores: with all of them for each one, they wait for each other, and all take more time.
	cores = max(min(cores, leastCores), 2*cores/max(2, int(q.busy.Load())))
	return []ch.Setting{
		ch.SettingInt("max_execution_time", max(1, int(left.Seconds()+1))),
		{Key: "max_memory_usage", Value: itoa(l.Memory), Important: true},
		{Key: "max_rows_to_read", Value: itoa(l.ReadRecords), Important: true},
		ch.SettingInt("max_threads", cores),
		ch.SettingInt("max_query_size", 1<<20), // these two: for maxPieces ranges, in both directions
		ch.SettingInt("max_ast_elements", 200_000),
	}
}

// run sends one SELECT to the database. each is called for every block of the result. ask is the way to it.
//
// A restart of the database leaves dead connections in the pool. Each one costs a try, and is gone then.
func (q *Querier) run(ctx context.Context, sql string, a *args, result proto.Results, each func(rows int) error) error {
	q.busy.Add(1)
	defer q.busy.Add(-1)
	begin := time.Now()
	for tries := q.o.Pool.Stat().MaxResources(); ; tries-- {
		heard := false // the database said something: it works on the question
		err := q.do(ctx, ch.Query{Body: a.sql(sql), Parameters: a.list, Settings: q.settings(ctx), Result: result,
			OnProgress: func(context.Context, proto.Progress) error { heard = true; return nil },
			OnResult: func(_ context.Context, b proto.Block) error {
				heard = true
				if b.Rows == 0 {
					return nil
				}
				return each(b.Rows)
			}})
		switch {
		case err == nil || heard:
			return err
		case errors.Is(ctx.Err(), context.DeadlineExceeded) && time.Since(begin) > time.Second:
			return away
		case ctx.Err() != nil || tries <= 0 || !lost(err):
			return err
		}
	}
}

// do runs a query on a connection of the pool. A lost connection is closed here: the client does not always notice that it
// is dead, and the pool would give it out again. So is one whose result was not read to its end, because each found a fault: the next
// question would read the rest of it.
func (q *Querier) do(ctx context.Context, x ch.Query) error {
	c, err := q.o.Pool.Acquire(ctx)
	if err != nil {
		return err
	}
	var said *ch.Exception
	if err = c.Do(ctx, x); err != nil && !errors.As(err, &said) {
		_ = c.Close()
		return err
	}
	c.Release()
	return err
}

var away = apitypes.Problem{Code: "database_away", Status: http.StatusServiceUnavailable, Title: "The flow database does not answer.", Next: "New flows wait in the spool while it has room. Try again in a minute. On the server: sudo flo doctor says what is wrong."}

// lost says that a connection ended which was there before. One that cannot be made is another matter.
func lost(err error) bool {
	var op *net.OpError
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, ch.ErrClosed) || errors.As(err, &op) && op.Op != "dial"
}

// Unavailable says why an answer is missing, and what to do, where the rest of a page can stand without it: too many records, or a busy
// database. "": it cannot.
func Unavailable(ctx context.Context, err error) string {
	p, ok := errors.AsType[apitypes.Problem](err)
	if !ok || ctx.Err() != nil || p.Status != http.StatusUnprocessableEntity && p.Status != http.StatusServiceUnavailable && p.Status != http.StatusTooManyRequests {
		return ""
	}
	return p.Title + " " + p.Next
}

// problemOf turns an error of the database into words. An error that is a Problem stays, and one that the caller made
// by leaving stays too.
func problemOf(ctx context.Context, err error) error {
	var p apitypes.Problem
	var file *fs.PathError // of an export. Its cause, such as a full disk, would pass for a fault of the network
	if err == nil || errors.As(err, &p) || errors.Is(err, context.Canceled) || errors.As(err, &file) {
		return err
	}
	smaller := "Choose a shorter period, or select less."
	var e *ch.Exception
	switch {
	case errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil, errors.As(err, &e) && e.IsCode(proto.ErrTimeoutExceeded):
		return apitypes.Problem{Code: "too_slow", Status: http.StatusServiceUnavailable, Title: "The answer took too long, so flo stopped.", Next: smaller}
	case errors.As(err, &e) && e.IsCode(proto.ErrQueryWasCancelled, proto.ErrAborted, proto.ErrTooManySimultaneousQueries):
		return away // it stops, or is full: both pass
	case errors.As(err, &e) && (e.IsCode(proto.ErrTooBigAst, proto.ErrTooDeepAst) || strings.Contains(e.Message, "tree is too big") || strings.Contains(e.Message, "Max query size exceeded")):
		return apitypes.NotPossible("The selection is too long for one question.", "Take out some of its parts.")
	case errors.As(err, &e) && e.IsCode(proto.ErrMemoryLimitExceeded):
		return apitypes.NotPossible("The answer needs more memory than one question may use.", smaller)
	case errors.As(err, &e) && e.IsCode(proto.ErrTooManyRows):
		return apitypes.NotPossible("The answer would read too many flows.", smaller)
	case errors.As(err, &e) && e.IsCode(proto.ErrReadonly):
		return fmt.Errorf("the user of clickhouse.read_user may not set the limits of a query: give it readonly = 2: %w", err)
	}
	var network net.Error
	if errors.As(err, &e) || !(errors.As(err, &network) || lost(err)) {
		return err // a fault in the SQL of this package
	}
	return away
}

// strangers says that traffic between two outside addresses is in a stretch of time. In the summary such a row has the site
// outside at its enterprise end.
func (q *Querier) strangers(ctx context.Context, view apitypes.QueryView, s stretch) (bool, error) {
	mark := model.Counted
	if view == apitypes.QueryViewOutside {
		mark = model.Outside
	}
	a := &args{}
	var one proto.ColUInt8
	found := false
	err := q.ask(ctx, "SELECT toUInt8(1) AS one FROM outside_1h WHERE time >= "+a.seconds(s.from.Unix()/3600*3600)+" AND time < "+a.seconds(s.to.Unix()+1)+" AND mark = "+itoa(mark)+" AND site = "+itoa(model.SiteOutside)+" LIMIT 1",
		a, proto.Results{{Name: "one", Data: &one}}, func(int) error { found = true; return nil })
	return found, err
}
