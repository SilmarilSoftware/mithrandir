// Command fakellm serves the owned fake of a model server (the
// OpenAI-compatible API and Ollama's native API) from a JSON script, for
// end-to-end tests and local development.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/fakellm"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// run is the testable entry point. It serves until ctx is done and returns
// the process exit code.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("fakellm", flag.ContinueOnError)
	flags.SetOutput(stderr)
	addr := flags.String("addr", "127.0.0.1:11435", "listen address")
	scriptPath := flags.String("script", "testdata/fakellm/draft-silent-comedy.json", "script file")
	if err := flags.Parse(args); err != nil {
		return 2
	}

	script, err := fakellm.LoadFile(*scriptPath)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "fakellm:", err)
		return 1
	}
	ln, err := new(net.ListenConfig).Listen(ctx, "tcp", *addr)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "fakellm:", err)
		return 1
	}
	srv := &http.Server{Handler: fakellm.New(script), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()
	_, _ = fmt.Fprintf(stdout, "fakellm listening on http://%s\n", ln.Addr())
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		_, _ = fmt.Fprintln(stderr, "fakellm:", err)
		return 1
	}
	return 0
}
