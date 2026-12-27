// Package middleware provides the HTTP middleware extension point
// (Middleware and Chain) for the HTTP server.
package middleware

import "net/http"

// Middleware defines the prototype for HTTP middlewares.
// A Middleware wraps an http.Handler and returns a new http.Handler.
type Middleware func(next http.Handler) http.Handler

// Chain applies multiple middlewares to an http.Handler in order.
// Middlewares are applied from first to last (outermost to innermost).
func Chain(h http.Handler, mws ...Middleware) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}
