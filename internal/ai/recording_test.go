package ai_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
)

// A recording is the HTTP exchanges of one provider contract test, kept
// under testdata/providers/<provider>/<test>.json. Only paths, bodies and the
// content type are stored: never headers that carry keys.
type recording struct {
	Interactions []interaction `json:"interactions"`
}

type interaction struct {
	Request  recordedRequest  `json:"request"`
	Response recordedResponse `json:"response"`
}

type recordedRequest struct {
	Method string          `json:"method"`
	Path   string          `json:"path"`
	Body   json.RawMessage `json:"body,omitempty"`
}

// recordedResponse holds a JSON body in Body, or a server-sent event stream
// in Events, one decoded `data:` payload per event.
type recordedResponse struct {
	Status int               `json:"status"`
	Body   json.RawMessage   `json:"body,omitempty"`
	Events []json.RawMessage `json:"events,omitempty"`
}

// replayer is an http.RoundTripper that answers requests, in order, from a
// recording, and fails the test on a request the recording does not expect.
type replayer struct {
	t       *testing.T
	authHdr string // a header every request must carry

	mu   sync.Mutex
	rec  recording
	next int
	sent []map[string]any // request bodies, for assertions
	raw  [][]byte         // the same bodies as sent
}

func newReplayer(t *testing.T, path, authHdr string) *replayer {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read recording: %v", err)
	}
	r := &replayer{t: t, authHdr: authHdr}
	if err := json.Unmarshal(b, &r.rec); err != nil {
		t.Fatalf("decode recording %s: %v", path, err)
	}
	t.Cleanup(func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.next != len(r.rec.Interactions) {
			t.Errorf("recording %s: %d of %d interactions used", path, r.next, len(r.rec.Interactions))
		}
	})
	return r
}

func (r *replayer) RoundTrip(req *http.Request) (*http.Response, error) {
	body, err := readBody(req)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.next >= len(r.rec.Interactions) {
		return nil, fmt.Errorf("replay: unexpected request %s %s", req.Method, req.URL.Path)
	}
	in := r.rec.Interactions[r.next]
	r.next++
	if req.Method != in.Request.Method || req.URL.Path != in.Request.Path {
		return nil, fmt.Errorf("replay: got %s %s, recording expects %s %s", req.Method, req.URL.Path, in.Request.Method, in.Request.Path)
	}
	if r.authHdr != "" && req.Header.Get(r.authHdr) == "" {
		return nil, fmt.Errorf("replay: request has no %s header", r.authHdr)
	}
	var m map[string]any
	if len(body) > 0 {
		if err := json.Unmarshal(body, &m); err != nil {
			return nil, fmt.Errorf("replay: request body: %w", err)
		}
	}
	r.sent = append(r.sent, m)
	r.raw = append(r.raw, body)
	return in.Response.httpResponse(req), nil
}

func (r *replayer) requests() []map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]map[string]any(nil), r.sent...)
}

// rawRequests returns the request bodies as they were sent.
func (r *replayer) rawRequests() [][]byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([][]byte(nil), r.raw...)
}

func (rr recordedResponse) httpResponse(req *http.Request) *http.Response {
	h := http.Header{}
	var body []byte
	if rr.Events != nil {
		h.Set("Content-Type", "text/event-stream")
		var buf bytes.Buffer
		for _, ev := range rr.Events {
			var typed struct {
				Type string `json:"type"`
			}
			_ = json.Unmarshal(ev, &typed)
			// Anthropic names each event; Gemini sends data alone.
			if typed.Type != "" {
				fmt.Fprintf(&buf, "event: %s\n", typed.Type)
			}
			fmt.Fprintf(&buf, "data: %s\n\n", compact(ev))
		}
		body = buf.Bytes()
	} else {
		h.Set("Content-Type", "application/json")
		body = rr.Body
	}
	return &http.Response{
		StatusCode:    rr.Status,
		Status:        fmt.Sprintf("%d %s", rr.Status, http.StatusText(rr.Status)),
		Header:        h,
		Body:          io.NopCloser(bytes.NewReader(body)),
		ContentLength: int64(len(body)),
		Request:       req,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
	}
}

// liveRecorder sends requests to the live API and writes the exchanges to path
// when the test ends, for refreshing a recording.
type liveRecorder struct {
	t    *testing.T
	base http.RoundTripper

	mu  sync.Mutex
	rec recording
}

func newLiveRecorder(t *testing.T, path string) *liveRecorder {
	t.Helper()
	r := &liveRecorder{t: t, base: http.DefaultTransport}
	t.Cleanup(func() {
		if t.Failed() {
			return
		}
		b, err := json.MarshalIndent(r.rec, "", "  ")
		if err != nil {
			t.Errorf("encode recording: %v", err)
			return
		}
		if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
			t.Errorf("write recording: %v", err)
		}
	})
	return r
}

func (r *liveRecorder) RoundTrip(req *http.Request) (*http.Response, error) {
	body, err := readBody(req)
	if err != nil {
		return nil, err
	}
	resp, err := r.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	in := interaction{
		Request:  recordedRequest{Method: req.Method, Path: req.URL.Path, Body: compact(body)},
		Response: recordedResponse{Status: resp.StatusCode},
	}
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		in.Response.Events = sseData(respBody)
	} else {
		in.Response.Body = compact(respBody)
	}
	r.mu.Lock()
	r.rec.Interactions = append(r.rec.Interactions, in)
	r.mu.Unlock()
	return in.Response.httpResponse(req), nil
}

func readBody(req *http.Request) ([]byte, error) {
	if req.Body == nil {
		return nil, nil
	}
	b, err := io.ReadAll(req.Body)
	_ = req.Body.Close()
	req.Body = io.NopCloser(bytes.NewReader(b))
	return b, err
}

// sseData returns the data payload of each event in a server-sent stream.
func sseData(b []byte) []json.RawMessage {
	var out []json.RawMessage
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		if data, ok := strings.CutPrefix(sc.Text(), "data:"); ok {
			out = append(out, json.RawMessage(strings.TrimSpace(data)))
		}
	}
	return out
}

func compact(b []byte) json.RawMessage {
	if len(b) == 0 {
		return nil
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, b); err != nil {
		return json.RawMessage(b)
	}
	return buf.Bytes()
}
