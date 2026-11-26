package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestHandler(t *testing.T) {
	fsys := fstest.MapFS{
		"index.html":                        {Data: []byte("<html>app shell</html>")},
		"_app/immutable/entry/start.js":     {Data: []byte("console.log(1)")},
		"favicon.svg":                       {Data: []byte("<svg/>")},
		"_app/immutable/assets/inter.woff2": {Data: []byte("wOF2")},
	}
	h := Handler(fsys)

	tests := []struct {
		name        string
		path        string
		wantStatus  int
		wantBody    string
		wantCache   string
		wantNoIndex bool
	}{
		{"root serves the shell", "/", 200, "app shell", "no-cache", false},
		{"app route falls back to the shell", "/libraries/42/chat", 200, "app shell", "no-cache", false},
		{"immutable asset is cached for a year", "/_app/immutable/entry/start.js", 200, "console.log(1)", "public, max-age=31536000, immutable", false},
		{"other static file", "/favicon.svg", 200, "<svg/>", "no-cache", false},
		{"unknown API path is a 404, not the shell", "/api/v1/nope", 404, "", "", true},
		{"missing asset is a 404, not the shell", "/_app/immutable/missing.js", 404, "", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, nil))
			body, _ := io.ReadAll(rec.Body)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if !strings.Contains(string(body), tt.wantBody) {
				t.Errorf("body = %q, want it to contain %q", body, tt.wantBody)
			}
			if tt.wantNoIndex && strings.Contains(string(body), "app shell") {
				t.Errorf("served the app shell for %s", tt.path)
			}
			if tt.wantCache != "" && rec.Header().Get("Cache-Control") != tt.wantCache {
				t.Errorf("Cache-Control = %q, want %q", rec.Header().Get("Cache-Control"), tt.wantCache)
			}
		})
	}
}

// Bundled fonts carry a font type even where the OS has no mime.types (the
// container image), so browsers and nosniff treat them as fonts.
func TestHandlerFontType(t *testing.T) {
	h := Handler(fstest.MapFS{"_app/immutable/assets/inter.woff2": {Data: []byte("wOF2")}})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/_app/immutable/assets/inter.woff2", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "font/woff2" {
		t.Errorf("font: %d %q, want 200 font/woff2", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestHandlerWithoutABuild(t *testing.T) {
	rec := httptest.NewRecorder()
	Handler(fstest.MapFS{".gitkeep": {}}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "make web") {
		t.Errorf("without a build: %d %q, want 503 explaining how to build", rec.Code, rec.Body.String())
	}
}
