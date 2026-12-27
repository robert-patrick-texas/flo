package discover

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestEach(t *testing.T) {
	list := make([]target, 10)
	for i := range list {
		list[i].ID = int64(i + 1)
	}
	synctest.Test(t, func(t *testing.T) {
		var now, most atomic.Int32
		second := func(ctx context.Context, x target) int64 {
			most.Store(max(most.Load(), now.Add(1)))
			defer now.Add(-1)
			select {
			case <-time.After(time.Second):
			case <-ctx.Done():
			}
			return x.ID
		}
		start, sum := time.Now(), int64(0)
		for id := range each(t.Context(), list, 4, second) {
			sum += id
		}
		if took := time.Since(start); sum != 55 || most.Load() != 4 || took != 3*time.Second {
			t.Errorf("the sum is %d, %d at once, in %v; want each of 10 once, 4 at once, in 3 seconds", sum, most.Load(), took)
		}

		start = time.Now()
		for range each(t.Context(), list, 4, second) {
			break
		}
		if took := time.Since(start); took != time.Second || now.Load() != 0 {
			t.Errorf("the reader left after 1 second, and flo went on for %v with %d questions", took, now.Load())
		}

		ctx, stop := context.WithTimeout(t.Context(), 1500*time.Millisecond)
		defer stop()
		n := 0
		for range each(ctx, list, 4, second) {
			n++
		}
		if n != len(list) {
			t.Errorf("the time ran out, and %d of %d routers have a result", n, len(list))
		}
	})
}
