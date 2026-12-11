package loadtest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// app is the Mithrandir binary under test, run as its own process so its
// memory and CPU are its own.
type app struct {
	url, dbPath string
	cmd         *exec.Cmd
	log         *bytes.Buffer
	// exited closes once the process is gone; exitErr is then its exit.
	exited  chan struct{}
	exitErr error
}

// startApp starts the binary with what it needs to run outside demo mode against the
// local fakes: test mode, the fake plex.tv, and loopback Plex allowed.
func startApp(ctx context.Context, binary, dir, plexURL, modelDir string, logTo io.Writer) (*app, error) {
	port, err := freePort(ctx)
	if err != nil {
		return nil, err
	}
	a := &app{url: "http://127.0.0.1:" + strconv.Itoa(port), dbPath: filepath.Join(dir, "mithrandir.db"), log: &bytes.Buffer{}, exited: make(chan struct{})}
	a.cmd = exec.CommandContext(ctx, binary)
	// When ctx ends, the app gets a signal and shuts down as it would in use.
	a.cmd.Cancel = func() error { return a.cmd.Process.Signal(os.Interrupt) }
	a.cmd.Env = append(os.Environ(),
		"MITHRANDIR_SERVER_ADDRESS=127.0.0.1:"+strconv.Itoa(port),
		"MITHRANDIR_DATABASE_PATH="+a.dbPath,
		"MITHRANDIR_TEST_MODE=1",
		"MITHRANDIR_TESTING_PLEX_TV_URL="+plexURL,
		"MITHRANDIR_TESTING_ALLOW_LOOPBACK_PLEX=1",
		"MITHRANDIR_MODELS_BUILTIN_DIR="+modelDir,
	)
	var w io.Writer = a.log
	if logTo != nil {
		w = io.MultiWriter(a.log, logTo)
	}
	a.cmd.Stdout = &lockedWriter{w: w}
	a.cmd.Stderr = a.cmd.Stdout
	if err := a.cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", binary, err)
	}
	go func() { a.exitErr = a.cmd.Wait(); close(a.exited) }()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-a.exited:
			return nil, fmt.Errorf("app exited at start: %w\n%s", a.exitErr, a.log)
		default:
		}
		resp, err := ready(ctx, a.url)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return a, nil
			}
		}
		select {
		case <-ctx.Done():
			a.stop()
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	a.stop()
	return nil, fmt.Errorf("app not ready after 30s\n%s", a.log)
}

// stop asks the app to shut down and waits for it.
func (a *app) stop() {
	if a.cmd.Process == nil {
		return
	}
	_ = a.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-a.exited:
	case <-time.After(30 * time.Second):
		_ = a.cmd.Process.Kill()
		<-a.exited
	}
}

func freePort(ctx context.Context) (int, error) {
	ln, err := new(net.ListenConfig).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// procStats is a process's resident memory and CPU time so far, from
// /proc. It is Linux only; elsewhere it reads zeros.
type procStats struct {
	rssMB, peakMB float64
	cpu           time.Duration
}

func readProc(pid int) (procStats, error) {
	var st procStats
	status, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return st, err
	}
	for _, line := range strings.Split(string(status), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		kb, _ := strconv.ParseFloat(f[1], 64)
		switch f[0] {
		case "VmRSS:":
			st.rssMB = kb / 1024
		case "VmHWM:":
			st.peakMB = kb / 1024
		}
	}
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return st, err
	}
	// Fields after the command name, which is in parentheses and may hold
	// spaces: utime and stime are the 12th and 13th, in clock ticks.
	rest := string(stat)
	if i := strings.LastIndexByte(rest, ')'); i >= 0 {
		rest = rest[i+1:]
	}
	f := strings.Fields(rest)
	if len(f) < 13 {
		return st, errors.New("short /proc stat")
	}
	ut, _ := strconv.ParseInt(f[11], 10, 64)
	stt, _ := strconv.ParseInt(f[12], 10, 64)
	st.cpu = time.Duration(ut+stt) * 10 * time.Millisecond // USER_HZ is 100 on Linux
	return st, nil
}

// fileMB is the size of a file in megabytes, or zero if it is missing.
func fileMB(path string) float64 {
	fi, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return float64(fi.Size()) / (1 << 20)
}

// ready asks the app at url whether it is ready.
func ready(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/readyz", nil)
	if err != nil {
		return nil, err
	}
	return http.DefaultClient.Do(req)
}
