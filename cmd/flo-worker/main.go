// Flo-worker does the work that nobody waits for: imports, discovery, alerts, rebuilds.
package main

import (
	"context"

	"github.com/robert-patrick-texas/flo/internal/service"
)

func main() { service.Main("flo-worker", run) }

// run does nothing yet but wait for the end: the lane worker build it.
func run(ctx context.Context, env *service.Env) error {
	env.Ready()
	<-ctx.Done()
	return nil
}
