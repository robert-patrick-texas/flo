package query

import (
	"context"
	"net/http"
	"slices"
	"sync"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// maxWaiting is how many questions of one account wait in line before flo refuses more.
const maxWaiting = 50

// gate lets a number of questions run at once, and a smaller number for each account. The others wait in the order in
// which they came. A question whose account is at its limit does not hold up those of others behind it.
type gate struct {
	mu      sync.Mutex
	running map[string]int
	all     int
	line    []*waiter
}

type waiter struct {
	key        string
	atOnce     int
	perAccount int
	go_        chan struct{} // closed when it may run
}

// enter waits for a place. leave gives it back, and is called once.
func (g *gate) enter(ctx context.Context, key string, atOnce, perAccount int) (leave func(), err error) {
	g.mu.Lock()
	if g.running == nil {
		g.running = map[string]int{}
	}
	waiting := 0
	for _, w := range g.line {
		if w.key == key {
			waiting++
		}
	}
	if waiting >= maxWaiting {
		g.mu.Unlock()
		return nil, apitypes.Problem{Code: "too_many", Status: http.StatusTooManyRequests, Title: "Too many questions of yours wait in line.", Next: "Wait for some to end, then try again."}
	}
	w := &waiter{key: key, atOnce: atOnce, perAccount: perAccount, go_: make(chan struct{})}
	g.line = append(g.line, w)
	g.next()
	g.mu.Unlock()
	select {
	case <-w.go_:
		return func() { g.leave(key) }, nil
	case <-ctx.Done():
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if i := slices.Index(g.line, w); i >= 0 {
		g.line = slices.Delete(g.line, i, i+1)
		return nil, busy(ctx)
	}
	// It got its place at the same moment.
	return func() { g.leave(key) }, nil
}

func busy(ctx context.Context) error {
	if context.Cause(ctx) == context.Canceled {
		return context.Canceled
	}
	return apitypes.Problem{Code: "busy", Status: http.StatusServiceUnavailable, Title: "The flow database is busy with other questions.", Next: "Try again in a minute."}
}

func (g *gate) leave(key string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.all--
	if g.running[key]--; g.running[key] == 0 {
		delete(g.running, key)
	}
	g.next()
}

// next starts those at the front of the line that may run. The caller holds mu.
func (g *gate) next() {
	g.line = slices.DeleteFunc(g.line, func(w *waiter) bool {
		if g.all >= w.atOnce || g.running[w.key] >= w.perAccount {
			return false
		}
		g.all++
		g.running[w.key]++
		close(w.go_)
		return true
	})
}
