package httpapi

import (
	"bytes"
	"context"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/catalog"
	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
)

// rawAnswer is the status and headers of a non-JSON answer.
type rawAnswer struct {
	StatusCode int
	Header     http.Header
}

// getRaw sends a GET with the session cookie and returns the raw answer.
func (e *authEnv) getRaw(t *testing.T, path, token string) (rawAnswer, []byte) {
	t.Helper()
	r, err := http.NewRequest(http.MethodGet, e.srv.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.AddCookie(&http.Cookie{Name: e.cookies.SessionName(), Value: token})
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return rawAnswer{StatusCode: resp.StatusCode, Header: resp.Header}, body
}

func TestItemPoster(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	s := e.signInWithPlex(t, "plex-a")
	if status, body := e.connect(t, s, ownedServer); status != http.StatusOK {
		t.Fatalf("connect = %d %v", status, body)
	}
	runner := jobs.New(e.st, jobs.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Events: e.events})
	runner.Register(catalog.SyncJobType, e.catalog.Sync)
	if _, err := runner.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	_, body := e.do(t, req{method: "GET", path: "/api/v1/libraries", token: s.Token})
	libs, _ := body["libraries"].([]any)
	if len(libs) != 1 {
		t.Fatalf("libraries = %v", body)
	}
	libID, _ := libs[0].(map[string]any)["id"].(string)
	itemID := func(q string) string {
		_, body := e.do(t, req{method: "GET", path: "/api/v1/libraries/" + libID + "/items?q=" + q, token: s.Token})
		items, _ := body["items"].([]any)
		if len(items) != 1 {
			t.Fatalf("search %q = %v", q, body)
		}
		id, _ := items[0].(map[string]any)["id"].(string)
		return id
	}
	nosferatu, plan9 := itemID("nosferatu"), itemID("plan+9")
	poster := "/api/v1/items/" + nosferatu + "/poster"

	// Nothing that reaches the browser carries a Plex token or address.
	noSecrets := func(name string, resp rawAnswer, body []byte) {
		t.Helper()
		var all bytes.Buffer
		all.Write(body)
		for k, vs := range resp.Header {
			all.WriteString(k + ": " + strings.Join(vs, ",") + "\n")
		}
		for _, secret := range []string{"fake-server-token", "fake-account-token", e.plexURL, "X-Plex-Token", "/photo/"} {
			if bytes.Contains(all.Bytes(), []byte(secret)) {
				t.Errorf("%s: answer contains %q", name, secret)
			}
		}
	}

	resp, img := e.getRaw(t, poster+"?w=160", s.Token)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("GET poster = %d %s %q", resp.StatusCode, resp.Header.Get("Content-Type"), img)
	}
	if cc := resp.Header.Get("Cache-Control"); !strings.HasPrefix(cc, "private, max-age=") {
		t.Errorf("Cache-Control = %q, want private with a max-age", cc)
	}
	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := resp.Header.Get("Content-Security-Policy"); got != "default-src 'none'; frame-ancestors 'none'" {
		t.Errorf("Content-Security-Policy = %q, want the poster's own policy, still refusing framing", got)
	}
	decoded, err := png.Decode(bytes.NewReader(img))
	if err != nil {
		t.Fatalf("decode poster: %v", err)
	}
	if b := decoded.Bounds(); b.Dx() != 160 || b.Dy() != 240 {
		t.Errorf("poster is %dx%d, want 160x240", b.Dx(), b.Dy())
	}
	noSecrets("poster", resp, img)

	// The same poster again comes from the cache; another width asks Plex.
	served := e.plex.Photos()
	if resp, again := e.getRaw(t, poster+"?w=160", s.Token); resp.StatusCode != http.StatusOK || !bytes.Equal(again, img) {
		t.Errorf("second GET poster = %d, want the same image", resp.StatusCode)
	}
	if got := e.plex.Photos(); got != served {
		t.Errorf("Plex served %d posters after a cached GET, want %d", got, served)
	}
	if resp, _ := e.getRaw(t, poster, s.Token); resp.StatusCode != http.StatusOK || e.plex.Photos() != served+1 {
		t.Errorf("GET poster at the default width = %d, Plex served %d, want 200 and %d", resp.StatusCode, e.plex.Photos(), served+1)
	}
	if resp, _ := e.getRaw(t, poster+"?w=200", s.Token); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("GET poster at width 200 = %d, want 422", resp.StatusCode)
	}

	// An item Plex has no poster for gets the placeholder.
	resp, svg := e.getRaw(t, "/api/v1/items/"+plan9+"/poster", s.Token)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/svg+xml" || !bytes.HasPrefix(svg, []byte("<svg")) {
		t.Errorf("GET poster without a thumb = %d %s %q, want the placeholder", resp.StatusCode, resp.Header.Get("Content-Type"), svg)
	}
	noSecrets("placeholder", resp, svg)

	// Plex failing is a 502 that names no Plex detail.
	e.plex.Fail("GET /photo/:/transcode", fakeplex.Unavailable)
	resp, failed := e.getRaw(t, poster+"?w=480", s.Token)
	if resp.StatusCode != http.StatusBadGateway {
		t.Errorf("GET poster while Plex fails = %d, want 502", resp.StatusCode)
	}
	noSecrets("502", resp, failed)

	// Unknown and foreign items are 404, and so is no session at all.
	if resp, _ := e.getRaw(t, "/api/v1/items/no-such-item/poster", s.Token); resp.StatusCode != http.StatusNotFound {
		t.Errorf("GET unknown poster = %d, want 404", resp.StatusCode)
	}
	other := e.signInWithPlex(t, "plex-b")
	if resp, _ := e.getRaw(t, poster+"?w=160", other.Token); resp.StatusCode != http.StatusNotFound {
		t.Errorf("another user GET poster = %d, want 404", resp.StatusCode)
	}
	if resp, _ := e.getRaw(t, poster+"?w=160", ""); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("signed-out GET poster = %d, want 401", resp.StatusCode)
	}
}
