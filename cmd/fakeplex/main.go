// Command fakeplex serves the owned fake of plex.tv and a Plex Media Server
// from a JSON fixture, for end-to-end tests and local development.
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

	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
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
	flags := flag.NewFlagSet("fakeplex", flag.ContinueOnError)
	flags.SetOutput(stderr)
	addr := flags.String("addr", "127.0.0.1:32400", "listen address")
	fixture := flags.String("fixture", "testdata/fakeplex/small.json", "fixture file")
	autoAuthorize := flags.Bool("auto-authorize", false, "sign in every PIN on its first poll")
	if err := flags.Parse(args); err != nil {
		return 2
	}

	fx, err := fakeplex.LoadFile(*fixture)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "fakeplex:", err)
		return 1
	}
	ln, err := new(net.ListenConfig).Listen(ctx, "tcp", *addr)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "fakeplex:", err)
		return 1
	}
	srv := &http.Server{Handler: fakeplex.New(fx, fakeplex.Options{AutoAuthorize: *autoAuthorize}), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()
	_, _ = fmt.Fprintf(stdout, "fakeplex listening on http://%s\n", ln.Addr())
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		_, _ = fmt.Fprintln(stderr, "fakeplex:", err)
		return 1
	}
	return 0
}
