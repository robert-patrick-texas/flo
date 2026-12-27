package api

import (
	"context"
	"sync"
	"time"
)

// kept holds an answer for a while. Whoever asks in the meantime gets it, and those who ask at the same moment wait for one
// answer. A fault is not kept.
type kept[T any] struct {
	keep  time.Duration
	mu    sync.Mutex
	at    time.Time
	value T
}

func (k *kept[T]) try(ctx context.Context, now time.Time, read func(context.Context) (T, error)) (T, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.at.IsZero() && now.Sub(k.at) < k.keep {
		return k.value, nil
	}
	// One reader who goes away must not take the answer from the others.
	v, err := read(context.WithoutCancel(ctx))
	if err == nil {
		k.value, k.at = v, now
	}
	return v, err
}

func (k *kept[T]) get(ctx context.Context, now time.Time, read func(context.Context) (T, error)) T {
	v, _ := k.try(ctx, now, read)
	return v
}
