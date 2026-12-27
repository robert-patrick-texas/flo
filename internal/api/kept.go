package api

import (
	"context"
	"errors"
	"sync"
	"time"
)

// kept holds an answer for a while. Whoever asks in the meantime gets it, and those who ask at the same moment wait for one
// answer. A fault is held for a shorter while: while the flow database hangs, not everybody waits for it one after the other.
type kept[T any] struct {
	keep time.Duration
	mu   sync.Mutex
	last *answer[T]
}

// answer is one read. at is the zero time and done is open while it goes on.
type answer[T any] struct {
	done  chan struct{}
	at    time.Time
	value T
	err   error
}

// faultKept is how long a fault stands for an answer.
const faultKept = 10 * time.Second

func (k *kept[T]) try(ctx context.Context, now time.Time, read func(context.Context) (T, error)) (T, error) {
	k.mu.Lock()
	x := k.last
	if x == nil || !x.at.IsZero() && now.Sub(x.at) >= k.lasts(x) {
		x = &answer[T]{done: make(chan struct{}), err: errors.New("the read broke")} // unless it says otherwise
		k.last = x
		k.mu.Unlock()
		defer func() {
			k.mu.Lock()
			x.at = now
			k.mu.Unlock()
			close(x.done)
		}()
		// One reader who goes away must not take the answer from the others.
		x.value, x.err = read(context.WithoutCancel(ctx))
		return x.value, x.err
	}
	k.mu.Unlock()
	select {
	case <-x.done:
		return x.value, x.err
	case <-ctx.Done():
		var none T
		return none, ctx.Err()
	}
}

func (k *kept[T]) lasts(x *answer[T]) time.Duration {
	if x.err != nil {
		return min(k.keep, faultKept)
	}
	return k.keep
}

func (k *kept[T]) get(ctx context.Context, now time.Time, read func(context.Context) (T, error)) T {
	v, _ := k.try(ctx, now, read)
	return v
}
