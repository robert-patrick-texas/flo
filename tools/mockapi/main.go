// Mockapi serves the mock API, and the built web pages when -web names their folder. The browser tests and
// the people who work on the pages use it: go run ./tools/mockapi, then npm --prefix web run dev.
package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"time"

	"github.com/robert-patrick-texas/flo/internal/mockapi"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:8480", "address and port")
	web := flag.String("web", "", "folder of the built web pages")
	flag.Parse()
	api, err := mockapi.New()
	if err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/api/", api)
	if *web != "" {
		mux.HandleFunc("/", pages(*web))
	}
	l, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("the mock API answers on http://%s\n", l.Addr())
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.Serve(l))
}

// pages serves a file of the build, or index.html for the address of a page.
func pages(dir string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		file := filepath.Join(dir, filepath.FromSlash(path.Clean("/"+r.URL.Path)))
		if info, err := os.Stat(file); err != nil || info.IsDir() {
			file = filepath.Join(dir, "index.html")
		}
		http.ServeFile(w, r, file)
	}
}
