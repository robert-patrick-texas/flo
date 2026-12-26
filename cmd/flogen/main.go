// Flogen makes the flows of a made-up network, and writes the totals that flo must show for them.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/robert-patrick-texas/flo"
)

func main() {
	version := flag.Bool("version", false, "print the version")
	flag.Parse()
	if *version {
		fmt.Println(flo.VersionLine("flogen"))
		return
	}
	fmt.Fprintln(os.Stderr, "flogen: it makes nothing yet: the lane flogen builds it")
	os.Exit(1)
}
