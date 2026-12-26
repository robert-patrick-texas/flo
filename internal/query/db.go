package query

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"runtime"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Settings give the limits of one SQL query: time, memory, rows read and cores. The time is what ctx has left. The
// database refuses a query that would read too much before it starts. So the user of clickhouse.read_user needs the right to
// change settings: readonly = 2, or no readonly at all and only GRANT SELECT.
func (q *Querier) Settings(ctx context.Context) []ch.Setting {
	l := q.o.Limits()
	left := l.Timeout
	if end, ok := ctx.Deadline(); ok {
		left = time.Until(end)
	}
	cores := l.Cores
	if cores == 0 {
		cores = max(1, runtime.NumCPU()/2)
	}
	return []ch.Setting{
		ch.SettingInt("max_execution_time", max(1, int(left.Seconds()+1))),
		{Key: "max_memory_usage", Value: itoa(l.Memory), Important: true},
		{Key: "max_rows_to_read", Value: itoa(l.ReadRecords), Important: true},
		ch.SettingInt("max_threads", cores),
	}
}

// ask runs one SELECT. each is called for every block of the result.
func (q *Querier) ask(ctx context.Context, sql string, a *args, result proto.Results, each func(rows int) error) error {
	return q.o.Pool.Do(ctx, ch.Query{Body: sql, Parameters: a.list, Settings: q.Settings(ctx), Result: result,
		OnResult: func(_ context.Context, b proto.Block) error {
			if b.Rows == 0 {
				return nil
			}
			return each(b.Rows)
		}})
}

// problemOf turns an error of the database into words. An error that is a Problem stays, and one that the caller made
// by leaving stays too.
func problemOf(ctx context.Context, err error) error {
	var p apitypes.Problem
	if err == nil || errors.As(err, &p) || errors.Is(err, context.Canceled) {
		return err
	}
	smaller := "Choose a shorter period, or select less."
	var e *ch.Exception
	switch {
	case errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil, errors.As(err, &e) && e.IsCode(proto.ErrTimeoutExceeded):
		return apitypes.Problem{Code: "too_slow", Status: http.StatusServiceUnavailable, Title: "The answer took too long, so flo stopped.", Next: smaller}
	case errors.As(err, &e) && e.IsCode(proto.ErrMemoryLimitExceeded):
		return apitypes.NotPossible("The answer needs more memory than one question may use.", smaller)
	case errors.As(err, &e) && e.IsCode(proto.ErrTooManyRows):
		return apitypes.NotPossible("The answer would read too many flows.", smaller)
	case errors.As(err, &e) && e.IsCode(proto.ErrReadonly):
		return fmt.Errorf("the user of clickhouse.read_user may not set the limits of a query: give it readonly = 2: %w", err)
	}
	var away net.Error
	if errors.As(err, &e) || !(errors.As(err, &away) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, ch.ErrClosed)) {
		return err // a fault in the SQL of this package, or of the file that an export writes
	}
	return apitypes.Problem{Code: "database_away", Status: http.StatusServiceUnavailable, Title: "The flow database does not answer.", Next: "Flows are safe in the spool. Try again in a minute."}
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
