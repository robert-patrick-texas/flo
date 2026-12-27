//go:build load

package load

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/tests/rig"
)

// searched counts the searches of one kind.
type searched struct {
	times []float64 // seconds of those that ended with an answer
	cut   int       // those that a limit of flo ended
}

// TestPT07Search is PT-07. Searches through the records of all days, one after the other and several at once, during the 100,000 records a
// second of PT-03. The collector loses nothing. The searches read the history, and flod writes into another database of the same
// server: they share its processors, its memory and its disk.
func TestPT07Search(t *testing.T) {
	n := newNetwork(t)
	h := past(t, n)
	q := h.questions(n, options(t, ""))
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	var mu sync.Mutex
	count := map[string]*searched{"Largest services": {}, "Conversations on port 445": {}}
	var work sync.WaitGroup
	for range max(1, size(t, "SEARCHES", 2)) {
		work.Go(func() {
			for ctx.Err() == nil {
				for name, search := range searches(h) {
					began := time.Now()
					err := search(ctx, q)
					took := time.Since(began).Seconds()
					mu.Lock()
					p, limited := err.(apitypes.Problem)
					switch s := count[name]; {
					case ctx.Err() != nil: // the flows are over, and nobody waits for this one
					case err == nil:
						s.times = append(s.times, took)
					case limited:
						if s.cut++; s.cut == 1 {
							t.Logf("%s after %.1f s: %s", name, took, p.Title)
						}
					default:
						t.Errorf("%s: %v", name, err)
						stop()
					}
					mu.Unlock()
				}
			}
		})
	}
	dir := t.TempDir()
	r := send(t, dir, steady(t, dir, seconds(t)))
	stop()
	work.Wait()

	out := &table{Title: fmt.Sprintf("PT-07: searches through %d days and %s records, during the load", h.days, word(h.stored)),
		Columns: []string{"Search", "Answered", "Ended by a limit of flo", "Half, s", "95 of 100, s", "Highest, s"}}
	all := 0
	for name, s := range count {
		all += len(s.times) + s.cut
		out.add(name, len(s.times), s.cut, share(s.times, 50), share(s.times, 95), share(s.times, 100))
	}
	say(t, out)
	if all == 0 {
		t.Error("no search ended during the load: this run proves nothing")
	}
	l := r.result(t, fmt.Sprintf("PT-07: %s records a second for %d s, during the searches", word(rate(t)), seconds(t)), rate(t), r.truth.To)
	if l.lost > 0 {
		t.Errorf("the searches cost %d records", l.lost)
	}
}

// asked counts the times that searches was called.
var asked atomic.Int64

// searches are questions that only the records can answer, and that no index makes shorter. Each time the period is a millisecond shorter:
// flo would give the answer of the same question again, and read nothing.
func searches(h *history) map[string]func(context.Context, *query.Querier) error {
	all := model.TimeRange{From: h.to.AddDate(0, 0, -h.days).Add(time.Duration(asked.Add(1)) * time.Millisecond), To: h.to}
	return map[string]func(context.Context, *query.Querier) error{
		"Largest services": func(ctx context.Context, q *query.Querier) error {
			_, err := q.Query(ctx, rig.Viewer, model.Query{Kind: "ranking", View: "counted", Measure: "bytes", GroupBy: []string{"service"}, Limit: 20, Time: all})
			return err
		},
		"Conversations on port 445": func(ctx context.Context, q *query.Querier) error {
			_, err := q.Conversations(ctx, rig.Viewer, model.ConversationQuery{View: "counted", Order: "largest", Limit: 50, Time: all, Selection: []model.Term{{Field: "port", Values: []string{"445"}}}})
			return err
		},
	}
}
