// Package web serves the embedded SvelteKit build: static files, plus the
// app shell (index.html) for every client-side route.
package web

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// dist holds the output of `make web` (web/ builds into internal/web/dist).
// Only a placeholder is committed, so Go builds and tests work without Node.
//
//go:embed all:dist
var dist embed.FS

// Dist returns the embedded build.
func Dist() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // the embed pattern guarantees dist exists
	}
	return sub
}

// Handler serves fsys. Existing files are served as they are; immutable,
// fingerprinted assets under /_app/immutable/ are cached for a year. Paths
// under /api/ and missing files that look like assets (/_app/, or a file
// extension) are 404s. Every other path gets index.html, so client routes
// survive a reload.
func Handler(fsys fs.FS) http.Handler {
	files := http.FileServerFS(fsys)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := path.Clean(r.URL.Path)
		if strings.HasPrefix(p, "/api/") {
			http.NotFound(w, r)
			return
		}
		name := strings.TrimPrefix(p, "/")
		if name != "" {
			if info, err := fs.Stat(fsys, name); err == nil && !info.IsDir() {
				if strings.HasPrefix(p, "/_app/immutable/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					w.Header().Set("Cache-Control", "no-cache")
				}
				// Go's built-in types lack fonts, and the image has no
				// mime.types to fill the gap.
				if path.Ext(p) == ".woff2" {
					w.Header().Set("Content-Type", "font/woff2")
				}
				files.ServeHTTP(w, r)
				return
			}
			if strings.HasPrefix(p, "/_app/") || path.Ext(p) != "" {
				http.NotFound(w, r)
				return
			}
		}
		index, err := fs.ReadFile(fsys, "index.html")
		if err != nil {
			http.Error(w, "The web UI is not built into this binary. Run `make web`, then rebuild.", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(index)
	})
}
