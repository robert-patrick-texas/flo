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

	"github.com/robert-patrick-texas/flo/internal/front"
	"github.com/robert-patrick-texas/flo/internal/mockapi"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:8480", "address and port")
	web := flag.String("web", "", "folder of the built web pages")
	below := flag.String("below", "", "a path, such as /flo: the mock answers there too, as behind a proxy that takes it off")
	flag.Parse()
	api, err := mockapi.New()
	if err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/api/", api)
	if *web != "" {
		mux.HandleFunc("/", pages(*web, ""))
	}
	if *below != "" {
		inner := http.NewServeMux()
		inner.Handle("/api/", api)
		inner.HandleFunc("/", pages(*web, *below))
		mux.Handle(*below+"/", http.StripPrefix(*below, inner))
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
func pages(dir, below string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		file := filepath.Join(dir, filepath.FromSlash(path.Clean("/"+r.URL.Path)))
		if info, err := os.Stat(file); err != nil || info.IsDir() {
			file = filepath.Join(dir, "index.html")
		}
		if page, err := os.ReadFile(file); err == nil && below != "" && filepath.Base(file) == "index.html" {
			page = front.Below(page, below)
			w.Header().Set("Content-Security-Policy", front.Policy(front.Hashes(page)))
			_, _ = w.Write(page)
			return
		}
		http.ServeFile(w, r, file)
	}
}
