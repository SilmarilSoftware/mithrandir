package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
)

type ctxKey int

const requestIDKey ctxKey = iota

type hostKey struct{}

// withHost puts the request's Host in the context, where handlers pick the
// address and cookies it matches.
func withHost(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), hostKey{}, r.Host)))
	})
}

// requestHost returns the Host withHost put in the context, or "".
func requestHost(ctx context.Context) string {
	h, _ := ctx.Value(hostKey{}).(string)
	return h
}

// RequestID returns the request ID set by the middleware, or "".
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey).(string)
	return id
}

// requestID gives every request an ID from the injected generator, in the
// context and the X-Request-Id response header.
func requestID(newID func() string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := newID()
			w.Header().Set("X-Request-Id", id)
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey, id)))
		})
	}
}

// recoverer turns a panic in a handler into a logged 500.
func recoverer(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				v := recover()
				if v == nil {
					return
				}
				if err, ok := v.(error); ok && errors.Is(err, http.ErrAbortHandler) {
					panic(v)
				}
				logger.ErrorContext(r.Context(), "panic in handler",
					"panic", v, "method", r.Method, "path", redactPath(r.URL.Path), "request_id", RequestID(r.Context()))
				http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// hstsValue keeps browsers on HTTPS for a year once they have seen it.
const hstsValue = "max-age=31536000"

// securityHeaders sets the browser hardening headers on every response: no
// sniffing, no referrer to other sites, no framing, and HSTS when the
// address the request's Host matches is HTTPS. The referrer policy is same-origin, not no-referrer: under
// no-referrer browsers send "Origin: null" on the app's own POSTs, which the
// exact-origin check refuses.
// The CSP header carries only frame-ancestors, which browsers ignore in the
// app shell's meta policy; a handler may replace it with a stricter one that
// keeps frame-ancestors.
func securityHeaders(hsts func(host string) bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("Referrer-Policy", "same-origin")
			h.Set("X-Frame-Options", "DENY")
			h.Set("Content-Security-Policy", "frame-ancestors 'none'")
			if hsts(r.Host) {
				h.Set("Strict-Transport-Security", hstsValue)
			}
			next.ServeHTTP(w, r)
		})
	}
}
