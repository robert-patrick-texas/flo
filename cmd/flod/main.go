// Flod receives flows from routers, counts them and stores them.
package main

import (
	"context"

	"github.com/robert-patrick-texas/flo/internal/service"
)

func main() { service.Main("flod", run) }

// run does nothing yet but wait for the end: the lanes receive, enrich and store build it.
func run(ctx context.Context, env *service.Env) error {
	env.Ready()
	<-ctx.Done()
	return nil
}
