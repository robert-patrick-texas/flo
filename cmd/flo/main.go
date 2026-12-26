// Flo is the command line and the text interface.
package main

import (
	"os"

	"github.com/robert-patrick-texas/flo/internal/cli"
)

func main() { os.Exit(cli.Main(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }
