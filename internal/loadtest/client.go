package loadtest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"
)

// client calls Mithrandir's API as a browser on its own origin would: it
// keeps the session cookie, sends Origin, and the CSRF token once signed in.
type client struct {
	base string
	hc   *http.Client
	csrf string
}

func newClient(base string) *client {
	jar, _ := cookiejar.New(nil)
	return &client{base: base, hc: &http.Client{Jar: jar, Timeout: 2 * time.Minute}}
}

// statusError is an answer other than 2xx.
type statusError struct {
	method, path string
	code         int
	body         string
}

func (e *statusError) Error() string {
	return fmt.Sprintf("%s %s: status %d: %s", e.method, e.path, e.code, e.body)
}

// do sends body as JSON, when not nil, and decodes a 2xx answer into out,
// when not nil.
func (c *client) do(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Origin", c.base)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.csrf != "" {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		return &statusError{method: method, path: path, code: resp.StatusCode, body: string(bytes.TrimSpace(data[:min(len(data), 300)]))}
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

// signIn signs in with a Plex PIN, which the fake Plex approves on the
// first poll, and keeps the session's CSRF token.
func (c *client) signIn(ctx context.Context) error {
	if err := c.do(ctx, http.MethodPost, "/api/v1/auth/plex/start", map[string]string{"kind": "login"}, nil); err != nil {
		return err
	}
	return c.pollSignIn(ctx)
}

// pollSignIn polls a started sign-in until its PIN is approved.
func (c *client) pollSignIn(ctx context.Context) error {
	for range 50 {
		var poll struct{ Status string }
		if err := c.do(ctx, http.MethodPost, "/api/v1/auth/plex/poll", nil, &poll); err != nil {
			return err
		}
		if poll.Status == "signedIn" {
			var sess struct{ CSRFToken string }
			if err := c.do(ctx, http.MethodGet, "/api/v1/auth/session", nil, &sess); err != nil {
				return err
			}
			c.csrf = sess.CSRFToken
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("sign-in stayed pending")
}

// signInAs claims an invitation as the Plex account accountUUID: it starts
// the sign-in, approves its PIN as that account on the fake plex.tv at
// plexURL, as the person would in their browser, and polls.
func (c *client) signInAs(ctx context.Context, plexURL, accountUUID, capability string) error {
	var start struct{ AuthURL string }
	body := map[string]string{"kind": "member", "capability": capability}
	if err := c.do(ctx, http.MethodPost, "/api/v1/auth/plex/start", body, &start); err != nil {
		return err
	}
	_, fragment, _ := strings.Cut(start.AuthURL, "#?")
	q, err := url.ParseQuery(fragment)
	if err != nil || q.Get("code") == "" {
		return fmt.Errorf("no PIN code in the sign-in link %q", start.AuthURL)
	}
	form := url.Values{"code": {q.Get("code")}, "account": {accountUUID}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, plexURL+"/auth", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("approve the PIN: status %d", resp.StatusCode)
	}
	return c.pollSignIn(ctx)
}

// job is the API's job shape.
type job struct {
	ID            string
	Type          string
	Status        string
	Error         string
	ProgressDone  int64
	ProgressTotal int64
}

func (j job) finished() bool { return j.Status == "succeeded" || j.Status == "failed" }

// waitJob polls a job until it finishes, calling tick with each state.
func (c *client) waitJob(ctx context.Context, id string, every time.Duration, tick func(job)) (job, error) {
	for {
		var out struct{ Job job }
		if err := c.do(ctx, http.MethodGet, "/api/v1/jobs/"+id, nil, &out); err != nil {
			return job{}, err
		}
		if tick != nil {
			tick(out.Job)
		}
		if out.Job.finished() {
			if out.Job.Status == "failed" {
				return out.Job, fmt.Errorf("job %s (%s) failed: %s", id, out.Job.Type, out.Job.Error)
			}
			return out.Job, nil
		}
		select {
		case <-ctx.Done():
			return job{}, ctx.Err()
		case <-time.After(every):
		}
	}
}
