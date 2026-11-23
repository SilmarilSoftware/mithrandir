// Command openapi writes the API's OpenAPI document. `make gen` runs it to
// refresh api/openapi.json.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/SilmarilSoftware/mithrandir/internal/httpapi"
)

func main() {
	out := flag.String("o", "api/openapi.json", "output file")
	flag.Parse()
	b, err := httpapi.OpenAPIJSON()
	if err == nil {
		err = os.WriteFile(*out, b, 0o644) //nolint:gosec // a committed, public document
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "openapi:", err)
		os.Exit(1)
	}
}
