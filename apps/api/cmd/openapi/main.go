// Command openapi prints the site API's OpenAPI document. `make generate` writes
// it to apps/api/openapi/site.yaml, and CI fails when the two differ.
package main

import (
	"log"
	"os"

	"kun-galgame-patch-api/internal/app"
)

func main() {
	doc, err := app.OpenAPI().YAML()
	if err != nil {
		log.Fatal(err)
	}
	if _, err := os.Stdout.Write(doc); err != nil {
		log.Fatal(err)
	}
}
