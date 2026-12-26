// Flod receives flows from routers, counts them and stores them.
//
//	flod                      collects. systemd starts it so
//	flod read FILE            says what is in a capture file, and stores nothing
//	flod read -to ADDR FILE   sends the packets of a capture file to another collector
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/service"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "read" {
		if err := readCapture(os.Args[2:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "flod read:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		fmt.Fprintf(os.Stderr, "flod: there is no command %q. flod read FILE says what is in a capture file, and flod alone collects\n", os.Args[1])
		os.Exit(2)
	}
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "flod                collects flows. systemd starts it so\nflod read FILE      says what is in a capture file. flod read -help has more\n\nOptions of flod:")
		flag.PrintDefaults()
	}
	socket := flag.String("control", control.Socket, "socket for the commands on this server")
	service.Main("flod", func(ctx context.Context, env *service.Env) error {
		return collect(ctx, env, *socket, newParts)
	})
}
