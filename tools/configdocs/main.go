// Configdocs writes docs/operations/configuration.md. Run it with `make config-docs`.
package main

import (
	"log"
	"os"

	"github.com/robert-patrick-texas/flo/internal/config"
)

func main() {
	if err := os.WriteFile("docs/operations/configuration.md", []byte(config.Markdown()), 0o644); err != nil {
		log.Fatal(err)
	}
}
