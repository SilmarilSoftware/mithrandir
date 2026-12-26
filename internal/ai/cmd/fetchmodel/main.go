// Command fetchmodel downloads the builtin embedding model's files into a
// directory and checks each against its pinned sha256 (make model, and the
// Dockerfile). It does nothing when the directory already matches.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/ai/builtinmodel"
)

func main() {
	dir := flag.String("dir", "models/granite-embedding-small-english-r2", "directory to write the model files to")
	flag.Parse()
	if err := run(*dir); err != nil {
		fmt.Fprintln(os.Stderr, "fetchmodel:", err)
		os.Exit(1)
	}
	fmt.Println("builtin model files in", *dir, "match their pinned sha256")
}

func run(dir string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	return retry(func() error {
		return builtinmodel.Fetch(ctx, http.DefaultClient, builtinmodel.Source, dir, builtinmodel.Files())
	}, time.Sleep)
}

// retry runs fetch up to five times, waiting longer after each failure:
// Hugging Face refuses a shared address now and then (429), and one refusal
// should not fail a build or a nightly run. A file that fails its pin is
// final. Files already fetched are kept.
func retry(fetch func() error, sleep func(time.Duration)) error {
	const tries = 5
	for i := 1; ; i++ {
		err := fetch()
		if err == nil || i == tries || errors.Is(err, builtinmodel.ErrMismatch) {
			return err
		}
		wait := time.Duration(i) * 15 * time.Second
		fmt.Fprintf(os.Stderr, "fetchmodel: %v; trying again in %s\n", err, wait)
		sleep(wait)
	}
}
