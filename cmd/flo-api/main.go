// Flo-api answers the web pages, the command line and other programs.
package main

import (
	"context"

	"github.com/robert-patrick-texas/flo/internal/service"
)

func main() { service.Main("flo-api", run) }

// run does nothing yet but wait for the end: the lane api build it.
func run(ctx context.Context, env *service.Env) error {
	env.Ready()
	<-ctx.Done()
	return nil
}
