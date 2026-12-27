package discover

import (
	"context"
	"iter"
	"sync"
)

// each asks the routers of a list, most of them at once, and gives what ask made of each as it comes. There is one for each
// router, also when ctx ends: ask then returns soon. A reader that stops early stops the questions.
func each[T any](ctx context.Context, list []target, most int, ask func(context.Context, target) T) iter.Seq[T] {
	return func(yield func(T) bool) {
		ctx, stop := context.WithCancel(ctx)
		out, room, left := make(chan T), make(chan struct{}, most), make(chan struct{})
		var all sync.WaitGroup
		defer all.Wait()
		defer stop()
		defer close(left)
		all.Go(func() {
			for _, t := range list {
				select {
				case room <- struct{}{}:
				case <-left:
					return
				}
				all.Go(func() {
					defer func() { <-room }()
					select {
					case out <- ask(ctx, t):
					case <-left:
					}
				})
			}
		})
		for range list {
			if !yield(<-out) {
				return
			}
		}
	}
}
